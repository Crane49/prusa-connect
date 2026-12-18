package deviceapi_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// stoppingFleet is a fleet that can also stop a transfer by id.
type stoppingFleet struct {
	fakeFleet

	sawStop deviceapi.StopTransferParams
	stopErr error
}

func (f *stoppingFleet) StopTransfer(_ context.Context, params deviceapi.StopTransferParams) error {
	f.sawStop = params

	return f.stopErr
}

// A host whose fleet stops a transfer by id serves the method, and the
// principal, device and transfer cross whole.
func TestAStopOfATransferCrossesWhole(t *testing.T) {
	t.Parallel()

	fleet := &stoppingFleet{}
	client := deviceapi.NewClient(methodSession{methods: deviceapi.Handlers(fleet)})

	params := deviceapi.StopTransferParams{Principal: "user:1", ID: "printer-1", TransferID: "01TRANSFER"}

	if err := client.StopTransfer(t.Context(), params); err != nil {
		t.Fatalf("stop transfer: %v", err)
	}

	if fleet.sawStop != params {
		t.Errorf("the host saw %+v, want %+v", fleet.sawStop, params)
	}
}

// A transfer the host does not run reaches the module as ErrNoTransfer.
func TestAStopOfATransferNotRunningIsErrNoTransfer(t *testing.T) {
	t.Parallel()

	fleet := &stoppingFleet{stopErr: deviceapi.ErrNoTransfer}
	client := deviceapi.NewClient(methodSession{methods: deviceapi.Handlers(fleet)})

	err := client.StopTransfer(t.Context(), deviceapi.StopTransferParams{ID: "printer-1", TransferID: "01GONE"})
	if !errors.Is(err, deviceapi.ErrNoTransfer) {
		t.Fatalf("err = %v, want ErrNoTransfer", err)
	}
}

// A host whose fleet cannot stop a transfer by id serves no such method, and
// the module reads ErrNotServed.
func TestAHostThatCannotStopATransferAnswersNotServed(t *testing.T) {
	t.Parallel()

	methods := deviceapi.Handlers(&fakeFleet{})
	if _, served := methods[deviceapi.MethodStopTransfer]; served {
		t.Fatal("a fleet that cannot stop a transfer serves the method")
	}

	client := deviceapi.NewClient(methodSession{methods: methods})

	err := client.StopTransfer(t.Context(), deviceapi.StopTransferParams{ID: "printer-1", TransferID: "01X"})
	if !errors.Is(err, deviceapi.ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}
}

// A stop that names no transfer, or one past the bound, is refused before the
// host's fleet is reached.
func TestAStopOutsideTheBoundsIsRefused(t *testing.T) {
	t.Parallel()

	for _, transfer := range []string{"", strings.Repeat("x", deviceapi.MaxTransferIDBytes+1)} {
		params := deviceapi.StopTransferParams{ID: "printer-1", TransferID: transfer}

		if err := params.Validate(); !errors.Is(err, deviceapi.ErrInvalidQuery) {
			t.Errorf("a transfer id of %d bytes validated as %v, want ErrInvalidQuery", len(transfer), err)
		}

		fleet := &stoppingFleet{}

		if _, err := call(t, deviceapi.Handlers(fleet), deviceapi.MethodStopTransfer, params); err == nil {
			t.Errorf("the host took a transfer id of %d bytes", len(transfer))
		}

		if fleet.sawStop.ID != "" {
			t.Errorf("the host's fleet was reached with a transfer id of %d bytes", len(transfer))
		}
	}
}
