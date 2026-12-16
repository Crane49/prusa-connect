package deviceapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// MethodCommandUntilEnd sends one verb to one device, as MethodCommand does,
// and answers when the device reports that the command ended rather than when
// it accepted it.
//
// A G-code command is the case it is for. A printer accepts one at once and
// reports its end once every line has run, so MethodCommand answers before a
// move has finished, and a failure the printer reports after it accepted the
// command reaches no caller. This method waits for that end, for at most
// CommandUntilEndParams.WaitMS:
//
//   - an end the device reports as a success is a Result with OK true
//   - an end it reports as a failure is ErrCommandFailed
//   - a refusal is a Result with OK false, as MethodCommand answers it
//   - a wait that runs out, or a device that drops its connection while the
//     command runs, is a Result with OK true and Running true. The device may
//     still be carrying the command out, so a module does not send it again
//
// A command the device answers once, at its end, is answered as MethodCommand
// answers it. A device whose driver cannot say when a command ends is
// ErrEndNotReported, and nothing is sent.
//
// A host older than this method does not serve it. The call is then
// ErrNotServed and nothing is sent, which is how a module finds out whether
// the host it runs on waits for a command's end. A module that cannot work
// without it names core-device.command_until_end under require in its
// manifest instead.
const MethodCommandUntilEnd wirerpc.Method = "device.command_until_end"

// The codes of the two refusals only MethodCommandUntilEnd answers, in the
// block wire.go numbers the rest from.
const (
	// CodeCommandFailed is ErrCommandFailed.
	CodeCommandFailed = 3013
	// CodeEndNotReported is ErrEndNotReported.
	CodeEndNotReported = 3014
)

var (
	// ErrCommandFailed reports a command the device took and could not carry
	// out. It is not a refusal: the device may have changed something, so
	// sending the command again is a second attempt rather than a first. Read
	// the device's state first. The message carries the device's own reason
	// where it gave one.
	ErrCommandFailed = errors.New("deviceapi: the device took the command and could not carry it out")
	// ErrEndNotReported reports a call to MethodCommandUntilEnd for a device
	// whose driver cannot say when a command ends. Nothing was sent, so the
	// module may send the command with MethodCommand and read the device's
	// state to learn when it is done.
	ErrEndNotReported = errors.New("deviceapi: the device's driver cannot say when a command ends")
	// ErrNotServed reports a host that does not serve the method a call named:
	// a host older than the method. Nothing was sent. The client raises it, and
	// no host sends it, so it carries no code of its own.
	ErrNotServed = errors.New("deviceapi: the host does not serve this method")
)

// MaxWaitMS is the longest CommandUntilEndParams.WaitMS a host accepts, in
// milliseconds. A driver stops watching for a command's end at its own
// command deadline, which is 60 seconds for the xBuddy printers.
const MaxWaitMS = 60_000

// CommandUntilEndParams is what MethodCommandUntilEnd carries: a command, and
// how long to wait for its end.
type CommandUntilEndParams struct {
	CommandParams

	// WaitMS is how long to wait for the end once the device accepted the
	// command, in milliseconds, from 1 to MaxWaitMS. The host also cuts it to
	// what the call's own deadline leaves, and answers Running when it does.
	WaitMS int `json:"wait_ms"`
}

// Validate holds one command and its wait to the bounds this contract
// publishes.
func (p CommandUntilEndParams) Validate() error {
	if err := p.CommandParams.Validate(); err != nil {
		return err
	}

	if p.WaitMS < 1 || p.WaitMS > MaxWaitMS {
		return fmt.Errorf("%w: wait_ms is %d, and it is from 1 to %d", ErrArgument, p.WaitMS, MaxWaitMS)
	}

	return nil
}

// CommandEnder is the half of a host's Fleet that answers
// MethodCommandUntilEnd. Handlers serves the method only for a fleet that
// implements it.
//
// It is apart from Fleet so that a fleet written before the method, such as a
// test's fake, still is one.
type CommandEnder interface {
	CommandUntilEnd(ctx context.Context, params CommandUntilEndParams) (Result, error)
}

// CommandUntilEnd sends one verb and answers when the device reports that the
// command ended. See MethodCommandUntilEnd.
//
// A host that does not serve the method answers ErrNotServed, and nothing was
// sent. The context bounds the whole call, so a module gives it at least the
// wait plus the time the command may spend in the device's queue.
func (c *Client) CommandUntilEnd(ctx context.Context, params CommandUntilEndParams) (Result, error) {
	if err := params.Validate(); err != nil {
		return Result{}, fmt.Errorf("deviceapi: %s: %w", MethodCommandUntilEnd, err)
	}

	var result Result

	err := c.call(ctx, MethodCommandUntilEnd, params, &result)
	if coded, ok := errors.AsType[*wirerpc.Error](err); ok && coded.Code == wirerpc.CodeMethodNotFound {
		return Result{}, fmt.Errorf("deviceapi: %s: %w", MethodCommandUntilEnd, ErrNotServed)
	}

	if err != nil {
		return Result{}, err
	}

	return result, nil
}

// withCommandEnd adds MethodCommandUntilEnd to a host's method set when its
// fleet can wait for a command's end. One whose fleet cannot leaves the method
// out, so a module reads CodeMethodNotFound, which the client raises as
// ErrNotServed.
func withCommandEnd(fleet Fleet, methods wirerpc.Methods) wirerpc.Methods {
	if ender, ends := fleet.(CommandEnder); ends {
		methods[MethodCommandUntilEnd] = commandUntilEndHandler(ender)
	}

	return methods
}

func commandUntilEndHandler(fleet CommandEnder) wirerpc.Handler {
	return func(ctx context.Context, call wirerpc.Call) (any, error) {
		var params CommandUntilEndParams

		if len(call.Params) == 0 {
			return nil, badParams(MethodCommandUntilEnd)
		}

		if err := json.Unmarshal(call.Params, &params); err != nil {
			return nil, badParams(MethodCommandUntilEnd)
		}

		if err := params.Validate(); err != nil {
			return nil, refusal(err)
		}

		result, err := fleet.CommandUntilEnd(ctx, params)
		if err != nil {
			return nil, refusal(err)
		}

		return result, nil
	}
}
