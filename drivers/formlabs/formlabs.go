// Package formlabs is a printer driver for Formlabs resin printers, written
// against a Form Studio 1.
//
// Formlabs printers speak no protocol a third party may use directly. The
// driver reaches them through two services Formlabs publishes:
//
//   - PreFormServer, the Formlabs Local API, which runs on a computer on the
//     printer's network and is the endpoint address. It reports the printer's
//     status, the time left on a print, the tank and the cartridges, with no
//     account and no cloud.
//   - the Formlabs Dashboard Web API, optional, reached with an API client an
//     operator creates in the Dashboard. It names the print and reports its
//     layers, which the Local API does not.
//   - the Formlabs website's own API, optional and off unless an operator
//     switches it on with a website login. It names a Form Studio 1's
//     running print, which the Web API leaves out until the print is over.
//
// The driver monitors and commands nothing. Neither API offers this driver a
// way to start, pause or cancel a print on a Form Studio 1.
package formlabs

import (
	"cmp"
	"context"
	_ "embed"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/extension"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// Type is the value of a connector's `type` that selects this driver.
const Type connectorapi.TypeName = "formlabs"

// VerbSendStateInfo reads the printer's state and moves nothing. It is the
// one verb this driver has.
const VerbSendStateInfo = connectorapi.Capability("core.command.send_state_info")

// The endpoint options this driver reads.
const (
	// OptionPrinter is the printer's serial name as PreFormServer lists it,
	// such as FormStudio1-ExampleDevice, or its IP address. Empty takes the
	// only real printer PreFormServer lists.
	OptionPrinter = "printer"
	// OptionDashboardSerial is the printer's serial on the Dashboard, when it
	// differs from its serial name.
	OptionDashboardSerial = "dashboard_serial"
)

// The defaults of the settings Doc declares. Each is the number the code
// uses when the key is not written, and a test holds the two together.
const (
	DefaultTimeout           = 10 * time.Second
	DefaultPollInterval      = 10 * time.Second
	DefaultDashboardInterval = time.Minute
	DefaultEventsInterval    = time.Minute
	DefaultDashboardURL      = "https://api.formlabs.com"

	// minPollInterval keeps PreFormServer from being asked faster than a
	// print can change.
	minPollInterval = 2 * time.Second
	// minDashboardInterval keeps every printer of an account inside the Web
	// API's limit of 1500 requests an hour: one a minute is 60 for each.
	minDashboardInterval = 30 * time.Second
	// minEventsInterval is the same bound for the events read, which is a
	// second request for each printer.
	minEventsInterval = 30 * time.Second
	// gracePeriod is how long a printer may go unanswered before its session
	// ends and the host shows it offline.
	gracePeriod = time.Minute
	// discoverEvery bounds how often a lost printer is searched for.
	discoverEvery = time.Minute
)

// Model is the model the Form Studio 1 reports.
const Model = "Form Studio 1"

// Vendor is who makes the printers of this dialect.
const Vendor = "Formlabs"

//nolint:gochecknoinits // registration has to happen before main; the host reaches it through the build configuration.
func init() { connectorapi.Register(Type, Doc(), New, dialect()) }

// artwork is a drawing of a resin printer: a box with a hood. It is this
// module's own and copies no vendor's artwork.
//
//go:embed artwork.svg
var artwork []byte

// profiles is the capability profile file of this driver, in the host's own
// format. The host reads it with the checks its own profile file passes, so a
// Form Studio 1 is a covered device and not one the host warns about.
//
//go:embed profiles.json
var profiles []byte

// dialect describes the machines of this driver to the page that adds one.
func dialect() connectorapi.Dialect {
	return connectorapi.Dialect{
		Brands: []string{Vendor},
		Needs:  connectorapi.NeedsAddress,
		Models: []connectorapi.DeviceModel{{
			Model:       Model,
			DisplayName: Model,
			Vendor:      Vendor,
			Artwork:     connectorapi.Artwork{MediaType: connectorapi.ArtworkSVG, Bytes: artwork},
		}},
		States: states(),
	}
}

// Doc is what the published extension reference says about this driver, and
// the settings table an operator reads.
func Doc() extension.Doc {
	return extension.Doc{
		Summary: "A Formlabs resin printer, read through PreFormServer and, optionally, the Formlabs Dashboard.",
		Description: "The endpoint address is a PreFormServer, such as http://127.0.0.1:44388, and the " +
			"endpoint option printer names the printer when it lists more than one. The driver reads " +
			"the printer's status, time left, tank and cartridges every poll interval. With a Dashboard " +
			"API client configured it also reads the print's name, id and layers, the printer's " +
			"temperature, build platform and recent events. It sends the printer " +
			"no command.",
		Version:   "0.1.0",
		Contract:  connectorapi.Contract,
		Stability: extension.StabilityExperimental,
		Options: []extension.Option{
			{
				Key: "timeout", Type: extension.OptionDuration, Default: DefaultTimeout.String(),
				Summary: "How long one request to PreFormServer or the Dashboard may take.",
			},
			{
				Key: "poll_interval", Type: extension.OptionDuration, Default: DefaultPollInterval.String(),
				Summary: "How often PreFormServer is asked about the printer. At least 2s.",
			},
			{
				Key: "dashboard_client_id", Type: extension.OptionString,
				Summary: "The client id of a Formlabs Dashboard API client. Empty reads no Dashboard.",
			},
			{
				Key: "dashboard_client_secret", Type: extension.OptionSecret,
				Summary: "The client secret of that API client.",
			},
			{
				Key: "dashboard_interval", Type: extension.OptionDuration,
				Default: DefaultDashboardInterval.String(),
				Summary: "How often the Dashboard is asked about each printer. At least 30s.",
			},
			{
				Key: "dashboard_events_interval", Type: extension.OptionDuration,
				Default: DefaultEventsInterval.String(),
				Summary: "How often the Dashboard's events for each printer are read. At least 30s.",
			},
			{
				Key: "dashboard_url", Type: extension.OptionURL, Default: DefaultDashboardURL,
				Summary: "The Formlabs Web API. Change it only to test against another server.",
			},
			{
				Key: "website_api", Type: extension.OptionBool, Default: "false",
				Summary: "Pre-release: also read the running print from the Formlabs website's undocumented API.",
			},
			{
				Key: "website_email", Type: extension.OptionString,
				Summary: "The email of the Formlabs website login that website_api signs in with.",
			},
			{
				Key: "website_password", Type: extension.OptionSecret,
				Summary: "The password of that login.",
			},
		},
	}
}

// Config is what an operator writes under a connector's `config` block.
type Config struct {
	Timeout               string `json:"timeout,omitempty"`
	PollInterval          string `json:"poll_interval,omitempty"`
	DashboardClientID     string `json:"dashboard_client_id,omitempty"`
	DashboardClientSecret string `json:"dashboard_client_secret,omitempty"`
	DashboardInterval     string `json:"dashboard_interval,omitempty"`
	EventsInterval        string `json:"dashboard_events_interval,omitempty"`
	DashboardURL          string `json:"dashboard_url,omitempty"`
	WebsiteAPI            bool   `json:"website_api,omitempty"`
	WebsiteEmail          string `json:"website_email,omitempty"`
	WebsitePassword       string `json:"website_password,omitempty"`
}

// Options is a driver's settings, decoded. The zero value is the defaults
// with no Dashboard.
type Options struct {
	Timeout           time.Duration
	PollInterval      time.Duration
	DashboardInterval time.Duration
	EventsInterval    time.Duration
	DashboardURL      string
	ClientID          string
	ClientSecret      string
	// WebsiteEmail and WebsitePassword are a Formlabs website login. With
	// both set and a Dashboard API client, the website's own API is read too.
	WebsiteEmail    string
	WebsitePassword string
	// WebsiteURL is the Dashboard page whose scripts name the website's
	// client. Empty is DefaultWebsiteURL.
	WebsiteURL string
	Logger     *slog.Logger
}

// Driver is the connectorapi.Outbound this package registers. The only state
// it shares between sessions is the Dashboard's token and the website login,
// which belong to the account.
type Driver struct {
	opts   Options
	client *http.Client
	dash   *dashboard
	web    *website
	log    *slog.Logger
}

// New builds a Driver from its spec. It is the connectorapi.Factory for Type.
func New(spec connectorapi.Spec) (connectorapi.Driver, error) {
	var cfg Config
	if err := spec.DecodeConfig(&cfg); err != nil {
		return nil, InvalidConfig.New("the config block is not readable").Wrap(err)
	}

	opts := Options{Logger: spec.Logger, ClientID: cfg.DashboardClientID, ClientSecret: cfg.DashboardClientSecret}

	var err error
	if opts.Timeout, err = duration(cfg.Timeout, "timeout", DefaultTimeout, time.Millisecond); err != nil {
		return nil, err
	}

	if opts.PollInterval, err = duration(cfg.PollInterval, "poll_interval", DefaultPollInterval,
		minPollInterval); err != nil {
		return nil, err
	}

	if opts.DashboardInterval, err = duration(cfg.DashboardInterval, "dashboard_interval",
		DefaultDashboardInterval, minDashboardInterval); err != nil {
		return nil, err
	}

	if opts.EventsInterval, err = duration(cfg.EventsInterval, "dashboard_events_interval",
		DefaultEventsInterval, minEventsInterval); err != nil {
		return nil, err
	}

	if (opts.ClientID == "") != (opts.ClientSecret == "") {
		return nil, InvalidConfig.New("write both dashboard_client_id and dashboard_client_secret, or neither").
			With(fault.StringParam("key", "dashboard_client_secret"))
	}

	opts.DashboardURL = DefaultDashboardURL
	if cfg.DashboardURL != "" {
		if err = checkDashboardURL(cfg.DashboardURL); err != nil {
			return nil, err
		}

		opts.DashboardURL = cfg.DashboardURL
	}

	if err = websiteOptions(cfg, &opts); err != nil {
		return nil, err
	}

	return NewDriver(opts), nil
}

// websiteOptions reads the website keys. A login written while website_api is
// off is kept out of the driver, so switching the key off is enough to stop
// every sign-in.
func websiteOptions(cfg Config, opts *Options) error {
	if !cfg.WebsiteAPI {
		return nil
	}

	if opts.ClientID == "" {
		return InvalidConfig.New("website_api needs dashboard_client_id and dashboard_client_secret too").
			With(fault.StringParam("key", "website_api"))
	}

	email := strings.TrimSpace(cfg.WebsiteEmail)
	if email == "" || cfg.WebsitePassword == "" {
		return InvalidConfig.New("website_api needs website_email and website_password").
			With(fault.StringParam("key", "website_email"))
	}

	opts.WebsiteEmail, opts.WebsitePassword = email, cfg.WebsitePassword

	return nil
}

// NewDriver returns a driver with its options given directly, for tests and a
// host that wires its own. A zero duration takes its default.
func NewDriver(opts Options) *Driver {
	opts.Timeout = cmpOr(opts.Timeout, DefaultTimeout)
	opts.PollInterval = cmpOr(opts.PollInterval, DefaultPollInterval)
	opts.DashboardInterval = cmpOr(opts.DashboardInterval, DefaultDashboardInterval)
	opts.EventsInterval = cmpOr(opts.EventsInterval, DefaultEventsInterval)

	if opts.DashboardURL == "" {
		opts.DashboardURL = DefaultDashboardURL
	}

	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	client := &http.Client{}

	d := &Driver{opts: opts, client: client, log: log}

	if opts.ClientID != "" && opts.ClientSecret != "" {
		d.dash = &dashboard{
			client:       client,
			base:         strings.TrimSuffix(opts.DashboardURL, "/"),
			clientID:     opts.ClientID,
			clientSecret: opts.ClientSecret,
			timeout:      opts.Timeout,
		}

		if opts.WebsiteEmail != "" && opts.WebsitePassword != "" {
			d.web = &website{
				api:      &dashboard{client: client, base: d.dash.base, timeout: opts.Timeout, scheme: "Bearer"},
				site:     strings.TrimSuffix(cmp.Or(opts.WebsiteURL, DefaultWebsiteURL), "/"),
				email:    opts.WebsiteEmail,
				password: opts.WebsitePassword,
			}
		}
	}

	return d
}

// ProfileFile is this driver's capability profiles, for the host to load.
func (d *Driver) ProfileFile() []byte { return profiles }

// Baseline is what this driver can do, for any printer: read its state, and
// list the Dashboard storage, which only a session with a Dashboard has.
func (d *Driver) Baseline() connectorapi.Set {
	return connectorapi.Set{
		VerbSendStateInfo:             {Flag: true},
		connectorapi.VerbSendInfo:     {Flag: true},
		connectorapi.VerbSendFileInfo: {Flag: true},
	}
}

// Connect finds the printer the endpoint names on its PreFormServer and
// starts reading it.
func (d *Driver) Connect(
	ctx context.Context, endpoint connectorapi.Endpoint, profile connectorapi.Set,
) (connectorapi.Session, error) {
	base, err := preformBase(endpoint.Address)
	if err != nil {
		return nil, err
	}

	local := preform{client: d.client, base: base, timeout: d.opts.Timeout}
	want := strings.TrimSpace(endpoint.Options[OptionPrinter])

	device, err := find(ctx, local, want)
	if err != nil {
		return nil, err
	}

	identity := connectorapi.Identity{
		Vendor:   Vendor,
		Model:    device.ProductName,
		Firmware: connectorapi.NewFirmwareLabel(device.FirmwareVersion),
		Serial:   device.ID,
		UnitUID:  "formlabs:" + device.ID,
	}

	serial := strings.TrimSpace(endpoint.Options[OptionDashboardSerial])
	if serial == "" {
		serial = device.ID
	}

	set := settings{
		poll:          d.opts.PollInterval,
		dashPoll:      d.opts.DashboardInterval,
		eventsEvery:   d.opts.EventsInterval,
		grace:         gracePeriod,
		dashSerial:    serial,
		discoverEvery: discoverEvery,
	}

	caps := d.Baseline().Intersect(profile)
	if d.dash == nil {
		// The Dashboard storage is the only storage, so a driver with no
		// Dashboard offers no file reads and the page draws no Files tab.
		caps = caps.Clone()
		delete(caps, connectorapi.VerbSendInfo)
		delete(caps, connectorapi.VerbSendFileInfo)
	}

	return newSession(local, d.dash, d.web, device, identity, caps, set, d.log), nil
}

// find lists the printers and picks the one wanted, searching the network once
// when PreFormServer does not list it, which it does not after a restart.
func find(ctx context.Context, local preform, want string) (localDevice, error) {
	list, err := local.list(ctx)
	if err != nil {
		return localDevice{}, err
	}

	device, err := pick(list, want)
	if err == nil && device.IsConnected {
		return device, nil
	}

	if discoverErr := local.discover(ctx); discoverErr != nil {
		return localDevice{}, discoverErr
	}

	if list, err = local.list(ctx); err != nil {
		return localDevice{}, err
	}

	if device, err = pick(list, want); err != nil {
		return localDevice{}, err
	}

	if !device.IsConnected {
		return localDevice{}, PrinterNotFound.New("PreFormServer lists " + device.ID + " as not connected").
			With(fault.StringParam("printer", device.ID))
	}

	return device, nil
}

// preformBase reads an endpoint address. A bare host and port is taken as
// http, because PreFormServer serves no TLS unless it is given a certificate.
func preformBase(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", InvalidConfig.New("the endpoint names no address").With(fault.StringParam("key", "address"))
	}

	if !strings.Contains(address, "://") {
		address = "http://" + address
	}

	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", InvalidConfig.New("the endpoint address is not an http address of PreFormServer").
			With(fault.StringParam("key", "address"))
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

// checkDashboardURL refuses a Dashboard address that would carry the client
// secret in the clear. http is allowed only to this machine, for a test server.
func checkDashboardURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return InvalidConfig.New("dashboard_url is not an absolute URL").With(fault.StringParam("key", "dashboard_url"))
	}

	if parsed.Scheme == "https" {
		return nil
	}

	host := parsed.Hostname()
	ip := net.ParseIP(host)

	if parsed.Scheme == "http" && (host == "localhost" || (ip != nil && ip.IsLoopback())) {
		return nil
	}

	return InvalidConfig.New("dashboard_url must be https, because the client secret travels on it").
		With(fault.StringParam("key", "dashboard_url"))
}

// duration reads one duration key, refusing one below floor.
func duration(raw, key string, fallback, floor time.Duration) (time.Duration, error) {
	if raw == "" {
		return fallback, nil
	}

	parsed, err := time.ParseDuration(raw)
	if err != nil {
		return 0, InvalidConfig.New(key + " is not a duration").With(fault.StringParam("key", key)).Wrap(err)
	}

	if parsed < floor {
		return 0, InvalidConfig.New(key + " must be at least " + floor.String() + ", and it is " + parsed.String()).
			With(fault.StringParam("key", key))
	}

	return parsed, nil
}

func cmpOr(v, fallback time.Duration) time.Duration {
	if v <= 0 {
		return fallback
	}

	return v
}
