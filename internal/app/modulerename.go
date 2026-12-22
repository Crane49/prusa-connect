package app

import (
	"context"
	"fmt"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

var _ deviceapi.Renamer = moduleFleet{}

// Rename gives one device the name a server above wrote, on behalf of the
// module that links the two servers (deviceapi.MethodRename).
//
// A rename from above, made for the server above or as the module itself,
// takes operate, as a command from above does (ADR-20261219-3jt rule 10). A
// rename the module makes for a person is that person's SetName and takes
// administer, as the HTTP route does.
func (f moduleFleet) Rename(ctx context.Context, params deviceapi.RenameParams) error {
	if _, err := validDeviceName(params.Name); err != nil {
		return fmt.Errorf("%w: %w", deviceapi.ErrArgument, err)
	}

	who, err := f.as(params.Principal, authz.ActionOperate)
	if err != nil {
		return err
	}

	if params.Principal != "" && !namesANode(params.Principal) {
		_, err = f.fleet.SetName(ctx, who, params.ID, params.Name)
	} else {
		_, err = f.fleet.RenameFromAbove(ctx, who, params.ID, params.Name)
	}

	if err != nil {
		return moduleRefusal(err)
	}

	return nil
}
