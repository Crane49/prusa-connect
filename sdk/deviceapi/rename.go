package deviceapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// MethodRename gives one device a new name: the name a person calls it, which
// the device record carries in Device.Name.
//
// A server above this one writes the name of a printer this server holds, and
// the module that links the two servers carries it here (ADR-20261219-3jt rule
// 10). The host checks the principal as it checks a rename through its own
// API. An empty name takes the name off, and the device reads under its model
// and serial again.
//
// A host older than this method does not serve it, and the call is
// ErrNotServed with nothing changed.
const MethodRename wirerpc.Method = "device.rename"

// MaxNameBytes is the longest name a host accepts on the wire. The host holds
// a name to its own limit in characters as well.
const MaxNameBytes = 384

// RenameParams is what MethodRename carries.
type RenameParams struct {
	// Principal is who the call is made for, and empty for the module's own
	// work.
	Principal string `json:"principal,omitempty"`

	ID   string `json:"id"`
	Name string `json:"name"`
}

// Validate holds one rename to the bounds this contract publishes.
func (p RenameParams) Validate() error {
	if err := validPrincipal(p.Principal); err != nil {
		return err
	}

	if err := validID(p.ID); err != nil {
		return err
	}

	switch {
	case len(p.Name) > MaxNameBytes:
		return fmt.Errorf("%w: the name is %d bytes and the limit is %d",
			ErrArgument, len(p.Name), MaxNameBytes)
	case !utf8.ValidString(p.Name):
		return fmt.Errorf("%w: the name is not UTF-8", ErrArgument)
	}

	return nil
}

// Renamer is the half of a host's Fleet that answers MethodRename. Handlers
// serves the method only for a fleet that implements it, so a fleet written
// before the method still is one.
type Renamer interface {
	Rename(ctx context.Context, params RenameParams) error
}

// Rename gives one device a new name. See MethodRename.
func (c *Client) Rename(ctx context.Context, params RenameParams) error {
	if err := params.Validate(); err != nil {
		return fmt.Errorf("deviceapi: %s: %w", MethodRename, err)
	}

	var answer struct{}

	err := c.call(ctx, MethodRename, params, &answer)
	if coded, ok := errors.AsType[*wirerpc.Error](err); ok && coded.Code == wirerpc.CodeMethodNotFound {
		return fmt.Errorf("deviceapi: %s: %w", MethodRename, ErrNotServed)
	}

	return err
}

// withRename adds MethodRename to a host's method set when its fleet can
// rename a device.
func withRename(fleet Fleet, methods wirerpc.Methods) wirerpc.Methods {
	if renamer, renames := fleet.(Renamer); renames {
		methods[MethodRename] = renameHandler(renamer)
	}

	return methods
}

func renameHandler(fleet Renamer) wirerpc.Handler {
	return func(ctx context.Context, call wirerpc.Call) (any, error) {
		var params RenameParams

		if len(call.Params) == 0 {
			return nil, badParams(MethodRename)
		}

		if err := json.Unmarshal(call.Params, &params); err != nil {
			return nil, badParams(MethodRename)
		}

		if err := params.Validate(); err != nil {
			return nil, refusal(err)
		}

		if err := fleet.Rename(ctx, params); err != nil {
			return nil, refusal(err)
		}

		return struct{}{}, nil
	}
}
