package app

import (
	"context"
	"time"

	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// awaitEndMargin is the part of a caller's deadline a wait for a command's end
// leaves free, so the answer that the command is still running reaches the
// caller before the deadline does.
const awaitEndMargin = time.Second

// dispatch sends one command to the driver: through Do, or through DoUntilEnd
// when the caller asked to wait for the command's end.
//
// The wait is cut to what the caller's deadline leaves, less awaitEndMargin.
// A wait the deadline would end is otherwise a timeout the caller reads as a
// failure, for a command the printer accepted and is still carrying out. ctx
// is detached from the caller, so the deadline is read from caller.
func dispatch(
	ctx, caller context.Context, session *capability.Session, cmd connectorapi.Command, awaitEndMS int,
) (connectorapi.Result, error) {
	if awaitEndMS <= 0 {
		return session.Do(ctx, cmd)
	}

	wait := min(time.Duration(awaitEndMS)*time.Millisecond, httpapi.MaxAwaitEnd)
	if deadline, bounded := caller.Deadline(); bounded {
		wait = max(min(wait, time.Until(deadline)-awaitEndMargin), 0)
	}

	return session.DoUntilEnd(ctx, cmd, wait)
}

// CommandUntilEnd sends one verb on behalf of the module and answers when the
// device reports that the command ended (deviceapi.MethodCommandUntilEnd).
//
// It is Command with the wait carried to the device plane, which holds the
// command to the same authorization, records and idempotency as any other.
func (f moduleFleet) CommandUntilEnd(
	ctx context.Context, params deviceapi.CommandUntilEndParams,
) (deviceapi.Result, error) {
	who, err := f.as(params.Principal, f.commandAction(ctx, params.CommandParams))
	if err != nil {
		return deviceapi.Result{}, err
	}

	result, err := f.fleet.Command(ctx, who, params.ID, httpapi.PrinterCommand{
		Verb:       params.Verb,
		Args:       params.Args,
		AwaitEndMS: params.WaitMS,
	})
	if err != nil {
		return deviceapi.Result{}, moduleRefusal(err)
	}

	return deviceapi.Result{
		OK:            result.OK,
		MachineReason: result.MachineReason,
		Ignored:       result.Ignored,
		Substituted:   result.Substituted,
		Running:       result.Running,
	}, nil
}
