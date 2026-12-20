package driverwire

import (
	"context"
	"strings"
	"sync"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// Source is the host's side of a link module that announces devices
// (ADR-20261219-5m2). SourceHandlers checks every call against the limits of
// this contract before Source sees it.
type Source interface {
	// Announce takes one device the module has. It answers before the host
	// opens the device's session, because the module answers that
	// driver.connect and is waiting for this answer. A key announced again is
	// the same device.
	Announce(ctx context.Context, announced AnnounceParams) error
	// Withdraw takes one device the module no longer has.
	Withdraw(ctx context.Context, withdrawn WithdrawParams) error
}

// SourceMethods are the names SourceHandlers answers, for a manifest's
// require block.
func SourceMethods() []wirerpc.Method {
	return []wirerpc.Method{MethodAnnounce, MethodWithdraw}
}

// SourceHandlers answer a link module's announce and withdraw calls with
// source. A host builds one set for each process of the module, because the
// count MaxAnnounced bounds is the count of one process.
func SourceHandlers(source Source) wirerpc.Methods {
	held := &announced{source: source, keys: map[string]struct{}{}}

	return wirerpc.Methods{
		MethodAnnounce: held.announce,
		MethodWithdraw: held.withdraw,
	}
}

// announced is the keys one module process has announced and not withdrawn.
type announced struct {
	source Source

	mu   sync.Mutex
	keys map[string]struct{}
}

func (a *announced) announce(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[AnnounceParams](call)
	if err != nil {
		return nil, err
	}

	if reason := refuseAnnounce(params); reason != "" {
		return nil, &wirerpc.Error{Code: wirerpc.CodeInvalidParams, Message: reason}
	}

	a.mu.Lock()
	_, again := a.keys[params.Key]

	if !again && len(a.keys) >= MaxAnnounced {
		a.mu.Unlock()

		return nil, wireError(ErrTooMany)
	}

	a.keys[params.Key] = struct{}{}
	a.mu.Unlock()

	if err = a.source.Announce(ctx, params); err != nil {
		if !again {
			a.forget(params.Key)
		}

		return nil, wireError(err)
	}

	return struct{}{}, nil
}

// withdraw passes on a key this process never announced too. A module that
// restarted withdraws a device it announced before, and that device is still
// on the host's list.
func (a *announced) withdraw(ctx context.Context, call wirerpc.Call) (any, error) {
	params, err := decode[WithdrawParams](call)
	if err != nil {
		return nil, err
	}

	switch {
	case params.Key == "" || len(params.Key) > MaxPathBytes || len(params.Here) > MaxPathBytes:
		return nil, &wirerpc.Error{Code: wirerpc.CodeInvalidParams, Message: "the key is empty or over the limit"}
	case params.Reason != WithdrawLost && params.Reason != WithdrawGone:
		return nil, &wirerpc.Error{Code: wirerpc.CodeInvalidParams, Message: "the reason is not lost or gone"}
	case params.Here != "" && !strings.HasPrefix(params.Key, params.Here+"/"):
		return nil, &wirerpc.Error{Code: wirerpc.CodeInvalidParams, Message: "the key is not below here"}
	}

	if err = a.source.Withdraw(ctx, params); err != nil {
		return nil, wireError(err)
	}

	a.forget(params.Key)

	return struct{}{}, nil
}

func (a *announced) forget(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	delete(a.keys, key)
}

// refuseAnnounce says what is wrong with an announce, and is empty for one
// the host takes. The key and here are paths of segments joined by a slash,
// and the key is at least two segments below here: the host shows the
// segments between them as the server that holds the device, and a key with
// none would read as a printer connected to the host itself.
func refuseAnnounce(params AnnounceParams) string {
	switch {
	case len(params.Key) > MaxPathBytes || len(params.Here) > MaxPathBytes:
		return "the key or here is over the limit"
	case !isPath(params.Key):
		return "the key is not a path of segments"
	case params.Here != "" && !isPath(params.Here):
		return "here is not a path of segments"
	case params.Here != "" && !strings.HasPrefix(params.Key, params.Here+"/"):
		return "the key is not below here"
	case !strings.Contains(strings.TrimPrefix(params.Key, params.Here+"/"), "/"):
		return "the key names no server between here and the device"
	}

	return ""
}

// isPath reports a non-empty path whose segments are not empty and hold no
// control character, so each one can be shown as a name.
func isPath(path string) bool {
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "" || strings.ContainsFunc(segment, isControl) {
			return false
		}
	}

	return true
}

func isControl(r rune) bool { return r < ' ' || r == 0x7f }

// Announce tells the host the module has a device. The host answers, and then
// opens the device's session with driver.connect, naming the key as the
// endpoint address. The module's driver must connect that address from then
// on.
func (m *Module) Announce(ctx context.Context, announced AnnounceParams) error {
	if _, err := m.host.Call(ctx, MethodAnnounce, announced); err != nil {
		return localError(MethodAnnounce, err)
	}

	return nil
}

// Withdraw tells the host the module no longer has a device. The host closes
// the device's session itself, so the module does not end it first.
func (m *Module) Withdraw(ctx context.Context, withdrawn WithdrawParams) error {
	if _, err := m.host.Call(ctx, MethodWithdraw, withdrawn); err != nil {
		return localError(MethodWithdraw, err)
	}

	return nil
}
