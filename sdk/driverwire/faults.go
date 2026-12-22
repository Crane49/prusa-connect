package driverwire

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// carried are the connectorapi errors a fault keeps across the wire, by the
// name it travels under. The host tells them apart with errors.Is, as it does
// for a builtin driver: a listing refused for a path that holds nothing is not
// any other refusal.
var carried = map[string]error{
	"listing_refused":     connectorapi.ErrListingRefused,
	"nothing_at_path":     connectorapi.ErrNothingAtPath,
	"file_change_refused": connectorapi.ErrFileChangeRefused,
}

// faultData is the data member of a CodeFaulted error: the fault, and the
// names of the carried errors it wraps.
type faultData struct {
	fault.Payload

	Holds []string `json:"holds,omitempty"`
}

// wireError is what one side's handler answers for err. A registered fault
// travels whole, so the host reports the code the driver chose. Any other
// error keeps its sentence, which the host logs.
func wireError(err error) error {
	if err == nil {
		return nil
	}

	if coded, ok := errors.AsType[*wirerpc.Error](err); ok {
		return coded
	}

	if raised, ok := errors.AsType[*fault.Fault](err); ok {
		data := faultData{Payload: raised.Payload()}
		for name, sentinel := range carried {
			if errors.Is(err, sentinel) {
				data.Holds = append(data.Holds, name)
			}
		}

		encoded, encodeErr := json.Marshal(data)
		if encodeErr == nil {
			return &wirerpc.Error{Code: CodeFaulted, Message: raised.Error(), Data: encoded}
		}
	}

	switch {
	case errors.Is(err, ErrNoSession):
		return &wirerpc.Error{Code: CodeNoSession, Message: err.Error()}
	case errors.Is(err, ErrNotSupported):
		return &wirerpc.Error{Code: CodeNotSupported, Message: err.Error()}
	}

	return &wirerpc.Error{Code: wirerpc.CodeInternal, Message: err.Error()}
}

// localError turns what the peer answered back into an error of this side: the
// fault it carried, one of this contract's variables, or the peer's sentence.
func localError(method wirerpc.Method, err error) error {
	coded, ok := errors.AsType[*wirerpc.Error](err)
	if !ok {
		return fmt.Errorf("driverwire: %s: %w", method, err)
	}

	switch coded.Code {
	case CodeFaulted:
		var data faultData
		if json.Unmarshal(coded.Data, &data) == nil && !data.Code.IsZero() {
			raised := fault.New(data.Code, data.Detail).With(data.Params...)

			var held []error
			for _, name := range data.Holds {
				if sentinel, known := carried[name]; known {
					held = append(held, sentinel)
				}
			}

			if len(held) > 0 {
				raised = raised.Wrap(errors.Join(held...))
			}

			return raised
		}
	case CodeNoSession:
		return fmt.Errorf("driverwire: %s: %w", method, ErrNoSession)
	case CodeNotSupported:
		return fmt.Errorf("driverwire: %s: %w", method, ErrNotSupported)
	}

	return fmt.Errorf("driverwire: %s: %s", method, coded.Message) //nolint:err113 // the peer's own sentence
}
