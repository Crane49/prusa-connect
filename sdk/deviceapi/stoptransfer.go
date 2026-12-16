package deviceapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// MethodStopTransfer ends one transfer of one device by its id: the
// TransferID a call to MethodPrint or MethodSend answered.
//
// It is what POST /api/v1/devices/{device_id}/transfers/{transfer_id}/stop
// does, and it takes operate on the device as that route does. The host tells
// the device to abandon the transfer and closes its record as cancelled, and
// answers once the transfer has been told to stop. The settled frame follows
// on device.transfer.settled.
//
// The id keeps it safe. A printer's own stop names no transfer and
// ends whatever the printer is fetching, so a module that sent it could end
// another caller's upload. The host holds the id of each transfer it runs,
// including one an earlier run of the host left open, and stops only that.
//
// A transfer that has already ended, or that no record names, is
// ErrNoTransfer: there is nothing left to stop. A host older than this method
// does not serve it, and the call is ErrNotServed with nothing sent.
const MethodStopTransfer wirerpc.Method = "device.stop_transfer"

// CodeNoTransfer is ErrNoTransfer, in the block wire.go numbers the rest from.
const CodeNoTransfer = 3015

// ErrNoTransfer reports a transfer id the host is not running and no open
// record names: it ended, or it never was. Nothing was sent.
var ErrNoTransfer = errors.New("deviceapi: no transfer of that id is running")

// MaxTransferIDBytes is the longest transfer id a host accepts.
const MaxTransferIDBytes = 128

// StopTransferParams is what MethodStopTransfer carries.
type StopTransferParams struct {
	// Principal is who the call is made for, and empty for the module's own
	// work.
	Principal string `json:"principal,omitempty"`

	ID         string `json:"id"`
	TransferID string `json:"transfer_id"`
}

// Validate holds one stop to the bounds this contract publishes.
func (p StopTransferParams) Validate() error {
	if err := validPrincipal(p.Principal); err != nil {
		return err
	}

	if err := validID(p.ID); err != nil {
		return err
	}

	switch {
	case p.TransferID == "":
		return fmt.Errorf("%w: the call names no transfer", ErrInvalidQuery)
	case len(p.TransferID) > MaxTransferIDBytes:
		return fmt.Errorf("%w: the transfer id is %d bytes and the limit is %d",
			ErrInvalidQuery, len(p.TransferID), MaxTransferIDBytes)
	}

	return nil
}

// TransferStopper is the half of a host's Fleet that answers
// MethodStopTransfer. Handlers serves the method only for a fleet that
// implements it, so a fleet written before the method still is one.
type TransferStopper interface {
	StopTransfer(ctx context.Context, params StopTransferParams) error
}

// StopTransfer ends one transfer of one device by its id. See
// MethodStopTransfer.
func (c *Client) StopTransfer(ctx context.Context, params StopTransferParams) error {
	if err := params.Validate(); err != nil {
		return fmt.Errorf("deviceapi: %s: %w", MethodStopTransfer, err)
	}

	var answer struct{}

	err := c.call(ctx, MethodStopTransfer, params, &answer)
	if coded, ok := errors.AsType[*wirerpc.Error](err); ok && coded.Code == wirerpc.CodeMethodNotFound {
		return fmt.Errorf("deviceapi: %s: %w", MethodStopTransfer, ErrNotServed)
	}

	return err
}

// withTransferStop adds MethodStopTransfer to a host's method set when its
// fleet can stop a transfer by id.
func withTransferStop(fleet Fleet, methods wirerpc.Methods) wirerpc.Methods {
	if stopper, stops := fleet.(TransferStopper); stops {
		methods[MethodStopTransfer] = stopTransferHandler(stopper)
	}

	return methods
}

func stopTransferHandler(fleet TransferStopper) wirerpc.Handler {
	return func(ctx context.Context, call wirerpc.Call) (any, error) {
		var params StopTransferParams

		if len(call.Params) == 0 {
			return nil, badParams(MethodStopTransfer)
		}

		if err := json.Unmarshal(call.Params, &params); err != nil {
			return nil, badParams(MethodStopTransfer)
		}

		if err := params.Validate(); err != nil {
			return nil, refusal(err)
		}

		if err := fleet.StopTransfer(ctx, params); err != nil {
			return nil, refusal(err)
		}

		return struct{}{}, nil
	}
}
