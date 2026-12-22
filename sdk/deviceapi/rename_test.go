package deviceapi_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// renamingFleet is a fleet that can also rename a device.
type renamingFleet struct {
	fakeFleet

	saw deviceapi.RenameParams
}

func (f *renamingFleet) Rename(_ context.Context, params deviceapi.RenameParams) error {
	f.saw = params

	return nil
}

// A host whose fleet renames a device serves the method, and the principal,
// device and name cross whole.
func TestARenameCrossesWhole(t *testing.T) {
	t.Parallel()

	fleet := &renamingFleet{}
	client := deviceapi.NewClient(methodSession{methods: deviceapi.Handlers(fleet)})

	params := deviceapi.RenameParams{Principal: "node:hq", ID: "printer-1", Name: "Dílna MK4"}

	if err := client.Rename(t.Context(), params); err != nil {
		t.Fatalf("rename: %v", err)
	}

	if fleet.saw != params {
		t.Errorf("the host saw %+v, want %+v", fleet.saw, params)
	}
}

// A host whose fleet cannot rename serves no such method, and the module
// reads ErrNotServed.
func TestAHostThatCannotRenameAnswersNotServed(t *testing.T) {
	t.Parallel()

	methods := deviceapi.Handlers(&fakeFleet{})
	if _, served := methods[deviceapi.MethodRename]; served {
		t.Fatal("a fleet that cannot rename serves the method")
	}

	client := deviceapi.NewClient(methodSession{methods: methods})

	err := client.Rename(t.Context(), deviceapi.RenameParams{ID: "printer-1", Name: "x"})
	if !errors.Is(err, deviceapi.ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}
}

// A name past the bound is refused before the host's fleet is reached.
func TestARenamePastTheBoundIsRefused(t *testing.T) {
	t.Parallel()

	fleet := &renamingFleet{}
	client := deviceapi.NewClient(methodSession{methods: deviceapi.Handlers(fleet)})

	err := client.Rename(t.Context(), deviceapi.RenameParams{
		ID: "printer-1", Name: strings.Repeat("x", deviceapi.MaxNameBytes+1),
	})
	if !errors.Is(err, deviceapi.ErrArgument) {
		t.Fatalf("err = %v, want ErrArgument", err)
	}

	if fleet.saw.ID != "" {
		t.Error("the host's fleet was reached")
	}
}
