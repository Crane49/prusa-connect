package app

import (
	"context"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

var _ deviceapi.TransferStopper = moduleFleet{}

// StopTransfer ends one transfer of one device by its id on behalf of the
// module (deviceapi.MethodStopTransfer).
//
// It is the device plane's StopTransfer, the one the HTTP route calls, so the
// stop takes operate, reaches a transfer an earlier run left open, and tells
// the printer only when no other transfer of this process runs on it.
func (f moduleFleet) StopTransfer(ctx context.Context, params deviceapi.StopTransferParams) error {
	who, err := f.as(params.Principal, authz.ActionOperate)
	if err != nil {
		return err
	}

	if err = f.fleet.StopTransfer(ctx, who, params.ID, params.TransferID); err != nil {
		return moduleRefusal(err)
	}

	return nil
}
