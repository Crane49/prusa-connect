package driverwire_test

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// zabovreskyPrinter is the key hq's link module gives a printer of zabovresky.
const zabovreskyPrinter = "hq/brno/zabovresky/7d1c"

// heard is a host's Source that keeps what it was told.
type heard struct {
	mu        sync.Mutex
	announced []driverwire.AnnounceParams
	withdrawn []driverwire.WithdrawParams
	refuse    error
}

func (h *heard) Announce(_ context.Context, announced driverwire.AnnounceParams) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.refuse != nil {
		return h.refuse
	}

	h.announced = append(h.announced, announced)

	return nil
}

func (h *heard) Withdraw(_ context.Context, withdrawn driverwire.WithdrawParams) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.withdrawn = append(h.withdrawn, withdrawn)

	return nil
}

// source is a link module at one end of a pipe and the host at the other.
type source struct {
	module *driverwire.Module
	host   *wirerpc.Conn
	client *driverwire.Client
	heard  *heard
}

func overTheWireSource(t *testing.T, driver connectorapi.Driver) *source {
	t.Helper()

	hostEnd, childEnd := duplex(t)
	hostMethods, childMethods := wirerpc.Methods{}, wirerpc.Methods{}

	host, err := wirerpc.NewConn(hostEnd, wirerpc.Options{Role: wirerpc.RoleHost, Methods: hostMethods})
	if err != nil {
		t.Fatal(err)
	}

	child, err := wirerpc.NewConn(childEnd, wirerpc.Options{Role: wirerpc.RoleChild, Methods: childMethods})
	if err != nil {
		t.Fatal(err)
	}

	s := &source{
		module: driverwire.NewModule(child, nil), host: host, client: driverwire.NewClient(), heard: &heard{},
	}

	if err = s.module.Use(driver); err != nil {
		t.Fatal(err)
	}

	maps.Copy(hostMethods, s.client.Handlers())
	maps.Copy(hostMethods, driverwire.SourceHandlers(s.heard))
	maps.Copy(childMethods, s.module.Handlers())

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		s.module.Close()
		cancel()
	})

	go func() { _ = host.Serve(ctx) }()
	go func() { _ = child.Serve(ctx) }()

	return s
}

// ADR-20261219-5m2 rules 2, 3, 10 and 18: a device is announced, the host
// opens its session at the key, a rename reaches the module's session, and
// the withdraw reaches the host.
func TestAnAnnouncedDeviceCrossesTheWire(t *testing.T) {
	t.Parallel()

	driver := &namingDriver{renamed: make(chan string, 1)}
	s := overTheWireSource(t, driver)

	if err := s.module.Announce(
		t.Context(),
		driverwire.AnnounceParams{Key: zabovreskyPrinter, Here: "hq"},
	); err != nil {
		t.Fatal(err)
	}

	if got := s.heard.announced; len(got) != 1 || got[0].Key != zabovreskyPrinter || got[0].Here != "hq" {
		t.Fatalf("the host heard %+v", got)
	}

	session, err := s.client.Connect(t.Context(), s.host, s.host.Done(),
		connectorapi.Endpoint{Address: zabovreskyPrinter}, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = session.Close() })

	if driver.address() != zabovreskyPrinter {
		t.Fatalf("the module connected %q", driver.address())
	}

	renamer, ok := connectorapi.Renames(session)
	if !ok {
		t.Fatal("the session lost its renamer part on the wire")
	}

	if _, files := session.(connectorapi.Transfers); !files {
		t.Fatal("the renamer part hid the transfers part")
	}

	if err = renamer.Rename(t.Context(), "Workshop MK4"); err != nil {
		t.Fatal(err)
	}

	if got := <-driver.renamed; got != "Workshop MK4" {
		t.Fatalf("the module was renamed to %q", got)
	}

	err = s.module.Withdraw(
		t.Context(),
		driverwire.WithdrawParams{Key: zabovreskyPrinter, Reason: driverwire.WithdrawGone},
	)
	if err != nil {
		t.Fatal(err)
	}

	if got := s.heard.withdrawn; len(got) != 1 || got[0].Reason != driverwire.WithdrawGone {
		t.Fatalf("the host heard %+v", got)
	}
}

// A session whose device keeps no name of its own is not a renamer on the
// host.
func TestASessionWithNoRenamerIsNoRenamer(t *testing.T) {
	t.Parallel()

	session := connect(t, overTheWire(t, &memDriver{}))

	if _, ok := connectorapi.Renames(session); ok {
		t.Fatal("the host found a renamer the module does not have")
	}
}

// A refusal of the host's Source reaches the module, and the refused key is
// not counted.
func TestARefusedAnnounceReachesTheModule(t *testing.T) {
	t.Parallel()

	s := overTheWireSource(t, &memDriver{})
	s.heard.refuse = connectorapi.ErrDeviceRefused

	err := s.module.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovreskyPrinter, Here: "hq"})
	if err == nil {
		t.Fatal("the module did not learn the host refused the device")
	}
}

// ADR-20261219-5m2 rule 5: a call over the limits, or one that names no path,
// is refused before the host's Source sees it.
func TestAModuleCannotAnnounceOverTheLimits(t *testing.T) {
	t.Parallel()

	s := overTheWireSource(t, &memDriver{})
	long := "hq/" + strings.Repeat("a", driverwire.MaxPathBytes)

	for name, params := range map[string]driverwire.AnnounceParams{
		"an empty key":         {Key: "", Here: "hq"},
		"a key over the limit": {Key: long, Here: "hq"},
		"here over the limit":  {Key: "hq/" + long, Here: long},
		"a key not below here": {Key: "praha/printer", Here: "hq"},
		"a key that is here":   {Key: "hq", Here: "hq"},
		"an empty segment":     {Key: "hq//printer", Here: "hq"},
		"a trailing slash":     {Key: "hq/printer/", Here: "hq"},
		"a control character":  {Key: "hq/print\ner", Here: "hq"},
		"no server below here": {Key: "hq/printer", Here: "hq"},
		"one segment, no here": {Key: "printer"},
	} {
		if err := s.module.Announce(t.Context(), params); err == nil {
			t.Errorf("%s: the host took it", name)
		}
	}

	for name, params := range map[string]driverwire.WithdrawParams{
		"an empty key":         {Key: "", Reason: driverwire.WithdrawLost},
		"an unknown reason":    {Key: zabovreskyPrinter, Reason: "moved"},
		"a key not below here": {Key: zabovreskyPrinter, Reason: driverwire.WithdrawGone, Here: "praha"},
	} {
		if err := s.module.Withdraw(t.Context(), params); err == nil {
			t.Errorf("%s: the host took it", name)
		}
	}

	if len(s.heard.announced) != 0 || len(s.heard.withdrawn) != 0 {
		t.Fatalf("a refused call reached the host: %+v %+v", s.heard.announced, s.heard.withdrawn)
	}
}

// ADR-20261219-5m2 rule 5: a module holds at most MaxAnnounced devices. A key
// announced again is not counted twice, and a withdrawn key makes room.
func TestAModuleCannotAnnounceMoreThanItsLimit(t *testing.T) {
	t.Parallel()

	s := overTheWireSource(t, &memDriver{})
	key := func(n int) string { return "hq/brno/" + strconv.Itoa(n) }

	for n := range driverwire.MaxAnnounced {
		if err := s.module.Announce(t.Context(), driverwire.AnnounceParams{Key: key(n), Here: "hq"}); err != nil {
			t.Fatalf("announce %d: %v", n, err)
		}
	}

	if err := s.module.Announce(t.Context(), driverwire.AnnounceParams{Key: key(0), Here: "hq"}); err != nil {
		t.Fatalf("a key announced again was refused: %v", err)
	}

	over := driverwire.AnnounceParams{Key: "hq/brno/over", Here: "hq"}

	if err := s.module.Announce(t.Context(), over); err == nil {
		t.Fatal("an announce over the limit was taken")
	}

	if err := s.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: key(0), Reason: driverwire.WithdrawLost,
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.module.Announce(t.Context(), over); err != nil {
		t.Fatalf("a withdrawn key made no room: %v", err)
	}
}

// namingDriver is a memDriver whose sessions keep a name of their own, and
// which remembers the address it last connected.
type namingDriver struct {
	memDriver

	renamed chan string

	mu      sync.Mutex
	reached string
}

func (d *namingDriver) Connect(
	ctx context.Context, endpoint connectorapi.Endpoint, profile connectorapi.Set,
) (connectorapi.Session, error) {
	session, err := d.memDriver.Connect(ctx, endpoint, profile)
	if err != nil {
		return nil, err
	}

	d.mu.Lock()
	d.reached = endpoint.Address
	d.mu.Unlock()

	held, _ := session.(*memSession)

	return &namedSession{memSession: held, renamed: d.renamed}, nil
}

func (d *namingDriver) address() string {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.reached
}

type namedSession struct {
	*memSession

	renamed chan string
}

func (s *namedSession) Rename(_ context.Context, name string) error {
	s.renamed <- name

	return nil
}

// historyDriver is a memDriver whose sessions keep a history of their own.
type historyDriver struct {
	memDriver

	pages map[string]connectorapi.HistoryPage
}

func (d *historyDriver) Connect(
	ctx context.Context, endpoint connectorapi.Endpoint, profile connectorapi.Set,
) (connectorapi.Session, error) {
	session, err := d.memDriver.Connect(ctx, endpoint, profile)
	if err != nil {
		return nil, err
	}

	held, _ := session.(*memSession)

	return &historySession{memSession: held, pages: d.pages}, nil
}

type historySession struct {
	*memSession

	pages map[string]connectorapi.HistoryPage
}

func (s *historySession) History(_ context.Context, after string) (connectorapi.HistoryPage, error) {
	return s.pages[after], nil
}

// ADR-20261219-5m2 rule 22: the history of a session crosses the wire page by
// page, and keeps the other parts of the session where the host finds them.
func TestTheHistoryOfASessionCrossesTheWire(t *testing.T) {
	t.Parallel()

	ended := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	first := connectorapi.HistoryPage{
		Jobs: []connectorapi.EndedJob{{ID: "a", Path: "usb/box.bgcode", Started: ended.Add(-time.Hour), Ended: ended}},
		Next: "a",
	}
	second := connectorapi.HistoryPage{Jobs: []connectorapi.EndedJob{{ID: "b", Ended: ended.Add(-2 * time.Hour)}}}

	s := overTheWireSource(t, &historyDriver{pages: map[string]connectorapi.HistoryPage{"": first, "a": second}})

	session, err := s.client.Connect(
		t.Context(),
		s.host,
		s.host.Done(),
		connectorapi.Endpoint{Address: zabovreskyPrinter},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = session.Close() })

	source, ok := connectorapi.Histories(session)
	if !ok {
		t.Fatal("the session lost its history part on the wire")
	}

	unwrapped, ok := session.(interface{ Unwrap() connectorapi.Session })
	if !ok {
		t.Fatal("the history part does not unwrap to the other parts")
	}

	if _, files := unwrapped.Unwrap().(connectorapi.Transfers); !files {
		t.Fatal("the history part hid the transfers part")
	}

	page, err := source.History(t.Context(), "")
	if err != nil || len(page.Jobs) != 1 || page.Jobs[0].Path != "usb/box.bgcode" || page.Next != "a" ||
		!page.Jobs[0].Ended.Equal(ended) {
		t.Fatalf("the first page is %+v, %v", page, err)
	}

	page, err = source.History(t.Context(), page.Next)
	if err != nil || len(page.Jobs) != 1 || page.Jobs[0].ID != "b" || page.Next != "" {
		t.Fatalf("the second page is %+v, %v", page, err)
	}
}

// A page over the limits of the contract does not reach the host.
func TestAHistoryPageOverTheLimitsIsRefused(t *testing.T) {
	t.Parallel()

	jobs := make([]connectorapi.EndedJob, connectorapi.MaxHistoryPage+1)
	for index := range jobs {
		jobs[index] = connectorapi.EndedJob{ID: strconv.Itoa(index), Ended: time.Now()}
	}

	for name, page := range map[string]connectorapi.HistoryPage{
		"too many jobs": {Jobs: jobs},
		"no end":        {Jobs: []connectorapi.EndedJob{{ID: "a"}}},
		"no id":         {Jobs: []connectorapi.EndedJob{{Ended: time.Now()}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := overTheWireSource(t, &historyDriver{pages: map[string]connectorapi.HistoryPage{"": page}})

			session, err := s.client.Connect(t.Context(), s.host, s.host.Done(),
				connectorapi.Endpoint{Address: zabovreskyPrinter}, nil)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = session.Close() })

			source, _ := connectorapi.Histories(session)
			if _, err = source.History(t.Context(), ""); err == nil {
				t.Fatal("the host took a page over the limits")
			}
		})
	}
}
