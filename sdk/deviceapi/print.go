package deviceapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// MethodPrintWithStartArgs is MethodPrint for a print that carries
// PrintParams.StartArgs, and MethodPrint refuses them.
//
// The arguments have a method of their own because a host older than them
// reads a print with a lenient decoder: it would drop start_args, start the
// file without them and answer as for any print. Such a host does not serve
// this method, so the call is ErrNotServed and nothing is sent. Print picks
// the method itself. A module that cannot work without start arguments names
// core-device.print_with_start_args under require in its manifest instead.
const MethodPrintWithStartArgs wirerpc.Method = "device.print_with_start_args"

// The limits of one print request, the same as on the HTTP print route.
const (
	// MaxStorageBytes is the longest name of a storage.
	MaxStorageBytes = 128

	// MaxSourceBytes is the longest path of a file inside that storage.
	MaxSourceBytes = 1024
)

// MaxAcceptWithin is the longest a call may wait for the printer to accept a
// file, which is the largest AcceptWithinMS.
const MaxAcceptWithin = 2 * time.Minute

// ModuleDataStorage is the storage name of the calling module's own print
// folder: print/ in the data directory the operator granted it. Source is
// then relative to print/. A module with no data directory is refused with
// ErrDenied.
const ModuleDataStorage = "module:data"

// PrintParams is the parameters of MethodPrint. Storage and Source name a
// file in one of the server's storages, and Path is where it goes on the
// printer. With neither, Path names a file already on the printer. Storage
// and Source must be set together.
type PrintParams struct {
	// Principal is who the call is made for, and empty for the module's own
	// work.
	Principal string `json:"principal,omitempty"`

	ID string `json:"id"`

	Storage string `json:"storage,omitempty"`
	Source  string `json:"source,omitempty"`
	Path    string `json:"path"`

	// KeepBoth sends the file under a free name when the printer holds
	// another file at Path, such as usb/part[1].bgcode, and keeps the
	// printer's file. Started.Path names the file that is printed. It needs a
	// storage. The start command's requested frame names Path, as it is
	// written before the free name is chosen, and its settled frame names the
	// free name under substituted.
	KeepBoth bool `json:"keep_both,omitempty"`

	// AcceptWithinMS, above zero, makes the call wait for the printer to
	// accept the file, for at most that many milliseconds. The call then
	// answers when the printer has accepted the transfer, with the path the
	// file landed at, or when it has refused it: ErrNameTaken for a name it
	// holds when KeepBoth is not set, and ErrPrintRefused for any other
	// refusal of the file, such as no room. At the bound the host stops the
	// transfer and answers ErrBusy, and nothing prints, so a module may ask
	// again. A file of ModuleDataStorage that DeleteSource names is deleted
	// after such a stop, as after any stop. A printer that accepted the file
	// first wins over the bound.
	//
	// The bound runs from the call and covers the steps before the transfer
	// opens. A call made for a person also ends when that person's last open
	// request to the module ends, and the host then stops a transfer the
	// printer has not accepted. A file the printer already holds from this
	// server opens no transfer: the call then waits for the start command,
	// which cannot be taken back, and it may outlast the bound.
	//
	// Without it, the call answers when the transfer has opened, before the
	// printer has said anything, and a refusal comes later on
	// device.transfer.settled. A host that does not know the field ignores
	// it and answers that way. It needs a storage, and is at most MaxAcceptWithin.
	AcceptWithinMS int64 `json:"accept_within_ms,omitempty"`

	// DeleteSource has the host delete Source from the module's print folder
	// once the print leaves nothing to send again: the file landed, the
	// printer already held it, or a person stopped the transfer. A send that
	// failed keeps the file, so the module can print it again. It needs
	// ModuleDataStorage. A second call naming the same file before this print
	// settles may find it gone.
	DeleteSource bool `json:"delete_source,omitempty"`

	// StartArgs are further arguments of the printer's start command, beside
	// the path the host names itself. They are written as CommandParams.Args
	// are, and the device's capabilities say which it takes: an argument
	// named x is declared as core.command.start_print#x. The host checks them
	// against the device before any file is sent, and refuses one the device
	// does not declare with ErrArgument. What a value means is the driver's,
	// and a value the driver refuses, such as a tool_mapping out of shape on a
	// Prusa printer, is refused with ErrArgument before the file is sent too.
	// A print that carries them is sent as MethodPrintWithStartArgs.
	StartArgs map[string]string `json:"start_args,omitempty"`
}

// Validate checks one print request against the limits of this contract. The
// client and the host both call it.
func (p PrintParams) Validate() error {
	if err := validPrincipal(p.Principal); err != nil {
		return err
	}

	if err := validID(p.ID); err != nil {
		return err
	}

	switch {
	case p.Path == "":
		return fmt.Errorf("%w: the call names no file to print", ErrInvalidQuery)
	case len(p.Path) > MaxPathBytes:
		return fmt.Errorf("%w: the path is %d bytes and the limit is %d",
			ErrInvalidQuery, len(p.Path), MaxPathBytes)
	case len(p.Storage) > MaxStorageBytes:
		return fmt.Errorf("%w: the storage name is %d bytes and the limit is %d",
			ErrInvalidQuery, len(p.Storage), MaxStorageBytes)
	case len(p.Source) > MaxSourceBytes:
		return fmt.Errorf("%w: the source path is %d bytes and the limit is %d",
			ErrInvalidQuery, len(p.Source), MaxSourceBytes)
	case p.Storage != "" && p.Source == "":
		return fmt.Errorf("%w: the call names a storage and no path inside it", ErrInvalidQuery)
	case p.Storage == "" && p.Source != "":
		return fmt.Errorf("%w: the call names a path inside no storage", ErrInvalidQuery)
	case p.Storage == "" && p.KeepBoth:
		return fmt.Errorf("%w: keep_both sends a file from a storage and the call names none", ErrInvalidQuery)
	case p.AcceptWithinMS < 0:
		return fmt.Errorf("%w: accept_within_ms is %d and cannot be negative", ErrInvalidQuery, p.AcceptWithinMS)
	case p.AcceptWithinMS > MaxAcceptWithin.Milliseconds():
		return fmt.Errorf("%w: accept_within_ms is %d and the limit is %d",
			ErrInvalidQuery, p.AcceptWithinMS, MaxAcceptWithin.Milliseconds())
	case p.AcceptWithinMS > 0 && p.Storage == "":
		return fmt.Errorf("%w: accept_within_ms waits for a file to be accepted and the call names no storage",
			ErrInvalidQuery)
	case p.DeleteSource && p.Storage != ModuleDataStorage:
		return fmt.Errorf("%w: delete_source deletes a file of %s and the call names another storage",
			ErrInvalidQuery, ModuleDataStorage)
	}

	return validStartArgs(p.StartArgs)
}

// StartPathArg is the argument of the start command that the host fills with
// the path the file landed at. StartArgs may not name it.
const StartPathArg = "path"

// validStartArgs holds StartArgs to the bounds of a command's arguments. The
// path is the host's to name.
func validStartArgs(args map[string]string) error {
	if len(args) > MaxArgs-1 {
		return fmt.Errorf("%w: the print carries %d start arguments and the limit is %d",
			ErrInvalidQuery, len(args), MaxArgs-1)
	}

	for name, value := range args {
		switch {
		case name == "":
			return fmt.Errorf("%w: a start argument has no name", ErrInvalidQuery)
		case name == StartPathArg:
			return fmt.Errorf("%w: the host names the path of the start command, so start_args may not",
				ErrInvalidQuery)
		case len(value) > MaxArgBytes:
			return fmt.Errorf("%w: start argument %s is %d bytes and the limit is %d",
				ErrInvalidQuery, name, len(value), MaxArgBytes)
		}
	}

	return nil
}

// Started is the answer of MethodPrint: the two ids a module follows the
// print by. TransferID is set when the server is sending the file to the
// printer, and empty for a file the printer already held. CommandID names the
// start command. For a print that is still being relayed the command is sent
// when the last byte has arrived, and CommandID is the id it will be sent
// under.
//
// Follow the rest on device.transfer.settled and device.command.settled. The
// start command is settled exactly once however the print ends. A file that
// never arrived settles it failed with the transfer's fault code, and a
// shutdown before it was sent settles it failed with
// core.printer/SESSION_ENDED; neither started anything, so the print may be
// asked for again. A server that stopped without a shutdown settles it as
// server_restarted with the outcome unknown when it starts again: read the
// printer's jobs before asking again. Nothing is started late after a restart.
type Started struct {
	TransferID string `json:"transfer_id,omitempty"`
	CommandID  string `json:"command_id,omitempty"`

	// Path is the file on the printer that is printed. With KeepBoth it may
	// be a numbered name and not the path asked for. A host older than
	// KeepBoth leaves it empty.
	Path string `json:"path,omitempty"`
}

// Print sends a file from one of the server's storages to a printer and
// starts it. It needs operate on the printer, and read_storage when a storage
// is named.
//
// It returns when the transfer has started, not when the print has begun, or
// when the printer has accepted the file when AcceptWithinMS is set. The host
// sends the start command when the file has arrived, under Started.CommandID,
// and its outcome comes on device.command.settled. For a file already on the
// printer, a refused start is ErrPrintRefused and a failed one is
// ErrPrintFailed.
//
// A path with a ".." segment is ErrInvalidQuery. An unknown storage and a
// missing file are both ErrNoFile. A path where the printer already has
// another file is ErrNameTaken.
//
// A print with StartArgs is sent as MethodPrintWithStartArgs. A host older
// than start arguments answers it with ErrNotServed, and nothing is sent.
func (c *Client) Print(ctx context.Context, params PrintParams) (Started, error) {
	method := printMethod(params)

	if err := params.Validate(); err != nil {
		return Started{}, fmt.Errorf("deviceapi: %s: %w", method, err)
	}

	var started Started

	err := c.call(ctx, method, params, &started)
	if coded, ok := errors.AsType[*wirerpc.Error](err); ok && coded.Code == wirerpc.CodeMethodNotFound &&
		method == MethodPrintWithStartArgs {
		return Started{}, fmt.Errorf("deviceapi: %s: %w", method, ErrNotServed)
	}

	if err != nil {
		return Started{}, err
	}

	return started, nil
}

// printMethod is the method a print is sent as: MethodPrintWithStartArgs when
// it carries start arguments, and MethodPrint otherwise.
func printMethod(params PrintParams) wirerpc.Method {
	if len(params.StartArgs) > 0 {
		return MethodPrintWithStartArgs
	}

	return MethodPrint
}

// printHandler serves MethodPrint and MethodPrintWithStartArgs. Each refuses
// a print sent as the other, so start arguments only ever travel on the
// method a host older than them does not serve.
func printHandler(fleet Fleet, method wirerpc.Method) wirerpc.Handler {
	return func(ctx context.Context, call wirerpc.Call) (any, error) {
		var params PrintParams

		if len(call.Params) == 0 {
			return nil, badParams(method)
		}

		if err := json.Unmarshal(call.Params, &params); err != nil {
			return nil, badParams(method)
		}

		if err := params.Validate(); err != nil {
			return nil, refusal(err)
		}

		if printMethod(params) != method {
			return nil, refusal(fmt.Errorf("%w: a print with start_args is sent as %s, and one without as %s",
				ErrInvalidQuery, MethodPrintWithStartArgs, MethodPrint))
		}

		started, err := fleet.Print(ctx, params)
		if err != nil {
			return nil, refusal(err)
		}

		return started, nil
	}
}
