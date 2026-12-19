package formlabs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The PreFormServer routes this driver reads. They are the Formlabs Local API,
// v1.0.0-alpha.2, which PreFormServer 3.66 serves.
const (
	listPath     = "/v1/device/list/"
	discoverPath = "/v1/device/discover/"

	// virtualConnection marks the sample printers PreFormServer always lists
	// beside real ones. None of them is a machine.
	virtualConnection = "VIRTUAL"

	// maxReplyBytes bounds one reply, so nothing here allocates in proportion
	// to what a server sends. A list of fifteen printers is about 15 KB.
	maxReplyBytes = 4 << 20

	// discoverSeconds is how long PreFormServer may search the network for a
	// printer it does not list. It searches before it answers, so the request
	// waits this long on top of the usual timeout.
	discoverSeconds = 5
)

// localDevice is one printer as PreFormServer lists it. Every field the
// driver reads is optional on the wire: the Form 4 and Form Studio 1 rows
// carry all of them, a Form Cell or a generic device only some.
type localDevice struct {
	ID              string `json:"id"`
	ProductName     string `json:"product_name"`
	Status          string `json:"status"`
	IsConnected     bool   `json:"is_connected"`
	ConnectionType  string `json:"connection_type"`
	FirmwareVersion string `json:"firmware_version"`
	IPAddress       string `json:"ip_address"`

	ReadyToPrintNow    *bool `json:"ready_to_print_now"`
	RemotePrintEnabled *bool `json:"is_remote_print_enabled"`
	// RemainingMS is a decimal on the wire (5268885.04 on a Form Studio 1),
	// zero with no print, and -1 on some virtual printers.
	RemainingMS *float64 `json:"estimated_print_time_remaining_ms"`

	TankID       string                    `json:"tank_id"`
	TankMaterial string                    `json:"tank_material_code"`
	Cartridges   map[string]localCartridge `json:"cartridge_data"`
}

// localCartridge is one resin cartridge. The keys are Formlabs' own camelCase.
type localCartridge struct {
	MaterialCode string  `json:"cartridgeMaterialCode"`
	DispensedML  float64 `json:"cartridgeEstimatedVolumeDispensed_mL"`
	OriginalML   float64 `json:"cartridgeOriginalVolume_mL"`
}

// remaining is the time left on the print, zero when there is none or the
// printer reports a negative.
func (d localDevice) remaining() time.Duration {
	if d.RemainingMS == nil || *d.RemainingMS <= 0 {
		return 0
	}

	return time.Duration(*d.RemainingMS * float64(time.Millisecond))
}

// deviceList is the body of a list reply.
type deviceList struct {
	Count   int           `json:"count"`
	Devices []localDevice `json:"devices"`
}

// real is every listed printer that is a machine.
func (l deviceList) real() []localDevice {
	out := make([]localDevice, 0, len(l.Devices))

	for _, device := range l.Devices {
		if device.ConnectionType == virtualConnection || device.ID == "" {
			continue
		}

		out = append(out, device)
	}

	return out
}

// preform is one PreFormServer, reached over its HTTP API.
type preform struct {
	client  *http.Client
	base    string
	timeout time.Duration
}

// list asks PreFormServer for every printer it knows.
func (p preform) list(ctx context.Context) (deviceList, error) {
	callCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, p.base+listPath, nil)
	if err != nil {
		return deviceList{}, fmt.Errorf("formlabs: build the list request: %w", err)
	}

	var out deviceList
	if err = p.do(req, &out); err != nil {
		return deviceList{}, err
	}

	return out, nil
}

// discover asks PreFormServer to search the network and waits for the search
// to end. A PreFormServer that has just started lists no real printer until
// something asks it to search.
//
// It names no printer. PreFormServer 3.66 answers a search that names one by
// its IP address with 400, seen on a Form Studio 1 on 2026-12-19, and a search
// of the whole network finds the printer as well.
func (p preform) discover(ctx context.Context) error {
	callCtx, cancel := context.WithTimeout(ctx, p.timeout+discoverSeconds*time.Second)
	defer cancel()

	body, err := json.Marshal(map[string]any{"timeout_seconds": discoverSeconds})
	if err != nil {
		return fmt.Errorf("formlabs: encode the discover request: %w", err)
	}

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, p.base+discoverPath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("formlabs: build the discover request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	return p.do(req, nil)
}

// do sends one request and decodes the reply into into, when into is not nil.
func (p preform) do(req *http.Request, into any) error {
	resp, err := p.client.Do(req)
	if err != nil {
		return p.unreachable("PreFormServer did not answer " + req.URL.Path).Wrap(err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		// The body is drained so the connection can be reused. A read error
		// here changes nothing about the answer, which is already a refusal.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxReplyBytes))

		return p.unreachable(req.URL.Path + " answered " + resp.Status)
	}

	if into == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxReplyBytes))

		return nil
	}

	if err = json.NewDecoder(io.LimitReader(resp.Body, maxReplyBytes)).Decode(into); err != nil {
		return p.unreachable("the reply to " + req.URL.Path + " is not readable").Wrap(err)
	}

	return nil
}

func (p preform) unreachable(message string) *fault.Fault {
	return PreFormServerUnreachable.New(message).With(fault.StringParam("address", p.base))
}

// pick finds the printer an endpoint names. An endpoint that names none takes
// the only real printer PreFormServer lists, which is the common case of one
// Formlabs printer on the network.
func pick(list deviceList, want string) (localDevice, error) {
	machines := list.real()

	if want != "" {
		for _, device := range machines {
			if strings.EqualFold(device.ID, want) || (device.IPAddress != "" && device.IPAddress == want) {
				return device, nil
			}
		}

		return localDevice{}, PrinterNotFound.New("PreFormServer does not list " + want).
			With(fault.StringParam("printer", want))
	}

	switch len(machines) {
	case 1:
		return machines[0], nil
	case 0:
		return localDevice{}, PrinterNotFound.New("PreFormServer lists no real printer").
			With(fault.StringParam("printer", ""))
	}

	ids := make([]string, 0, len(machines))
	for _, device := range machines {
		ids = append(ids, device.ID)
	}

	return localDevice{}, PrinterNotFound.New("PreFormServer lists " + strings.Join(ids, ", ") +
		". Name one in the endpoint option printer").With(fault.StringParam("printer", ""))
}
