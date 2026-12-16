package deviceapi

import (
	"errors"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// codedRefusals pairs each code this contract numbers with its sentinel. The
// host reads it to send a refusal and the module reads it to raise one, so
// the two sides cannot disagree about a code.
var codedRefusals = []struct {
	code     int
	sentinel error
}{
	{CodeNoDevice, ErrNoDevice},
	{CodeNoFile, ErrNoFile},
	{CodeNoRegistration, ErrNoRegistration},
	{CodeDenied, ErrDenied},
	{CodeInvalidQuery, ErrInvalidQuery},
	{CodeVerbUnknown, ErrVerbUnknown},
	{CodeArgument, ErrArgument},
	{CodeNotReady, ErrNotReady},
	{CodeBusy, ErrBusy},
	{CodeNameTaken, ErrNameTaken},
	{CodePrintRefused, ErrPrintRefused},
	{CodePrintFailed, ErrPrintFailed},
	{CodeListingUnfinished, ErrListingUnfinished},
	{CodeCommandFailed, ErrCommandFailed},
	{CodeEndNotReported, ErrEndNotReported},
	{CodeNoTransfer, ErrNoTransfer},
}

// remote carries the host's own message under this contract's sentinel, so a
// module reads both what was refused and why.
type remote struct {
	sentinel error
	message  string
}

func (r *remote) Error() string { return r.message }
func (r *remote) Unwrap() error { return r.sentinel }

func sentinelFor(code int) error {
	for _, known := range codedRefusals {
		if known.code == code {
			return known.sentinel
		}
	}

	return nil
}

// HostFailed is what a module is told when a call failed for a reason of the
// host's own. It is a fixed sentence rather than the failure's text, which
// names this host's internals, and the host has the detail in its own log.
const HostFailed = "deviceapi: the host could not answer"

// refusal renders a host-side error as the code this contract numbers, so the
// child maps it back to the same sentinel the host raised.
//
// A coded refusal crosses whole, because each one names something an author
// acts on. Anything else is the host's own failure and does not cross at all.
func refusal(err error) error {
	for _, known := range codedRefusals {
		if errors.Is(err, known.sentinel) {
			return &wirerpc.Error{Code: known.code, Message: err.Error()}
		}
	}

	return &wirerpc.Error{Code: wirerpc.CodeInternal, Message: HostFailed}
}
