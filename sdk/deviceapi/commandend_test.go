package deviceapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// endingFleet is a fleet that can also wait for a command's end.
type endingFleet struct {
	fakeFleet

	sawUntilEnd deviceapi.CommandUntilEndParams
}

func (f *endingFleet) CommandUntilEnd(
	_ context.Context, params deviceapi.CommandUntilEndParams,
) (deviceapi.Result, error) {
	f.sawUntilEnd = params

	return f.result, f.err
}

// methodSession answers a call through a method set, as a session would.
type methodSession struct {
	methods wirerpc.Methods
}

func (s methodSession) Call(ctx context.Context, method wirerpc.Method, params any) (json.RawMessage, error) {
	handler, served := s.methods[method]
	if !served {
		return nil, &wirerpc.Error{Code: wirerpc.CodeMethodNotFound, Message: "no such method"}
	}

	encoded, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	answer, err := handler(ctx, wirerpc.Call{Method: method, Params: encoded})
	if err != nil {
		return nil, err
	}

	return json.Marshal(answer)
}

// A host whose fleet waits for a command's end serves the method, and the
// command, the wait and the answer cross whole.
func TestACommandUntilItsEndCrossesWhole(t *testing.T) {
	t.Parallel()

	fleet := &endingFleet{result: deviceapi.Result{OK: true, Running: true}}
	client := deviceapi.NewClient(methodSession{methods: deviceapi.Handlers(fleet)})

	params := deviceapi.CommandUntilEndParams{
		ID: "printer-1", Verb: "core.command.send_gcode", Args: map[string]string{"gcode": "G28"},
		WaitMS: 30_000,
	}

	result, err := client.CommandUntilEnd(t.Context(), params)
	if err != nil {
		t.Fatalf("command until end: %v", err)
	}

	if !result.OK || !result.Running {
		t.Errorf("the answer is %+v, want the host's accepted answer that is still running", result)
	}

	saw := fleet.sawUntilEnd
	if saw.ID != "printer-1" || saw.Verb != "core.command.send_gcode" || saw.Args["gcode"] != "G28" ||
		saw.WaitMS != 30_000 {
		t.Errorf("the host saw %+v, want the module's command and wait", saw)
	}
}

// A host that does not wait for a command's end serves no such method, and a
// module reads ErrNotServed, with nothing sent. It is how a module finds out.
func TestAHostThatDoesNotWaitAnswersNotServed(t *testing.T) {
	t.Parallel()

	fleet := &fakeFleet{}
	methods := deviceapi.Handlers(fleet)

	if _, served := methods[deviceapi.MethodCommandUntilEnd]; served {
		t.Fatal("a fleet that cannot wait for a command's end serves the method")
	}

	client := deviceapi.NewClient(methodSession{methods: methods})

	_, err := client.CommandUntilEnd(t.Context(), deviceapi.CommandUntilEndParams{
		ID: "printer-1", Verb: "core.command.home",
		WaitMS: 1000,
	})
	if !errors.Is(err, deviceapi.ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}

	if fleet.sawVerb != "" {
		t.Errorf("the host was sent %q", fleet.sawVerb)
	}
}

// A wait outside the published bounds is refused on both sides.
func TestAWaitOutsideTheBoundsIsRefused(t *testing.T) {
	t.Parallel()

	for _, wait := range []int{0, -1, deviceapi.MaxWaitMS + 1} {
		params := deviceapi.CommandUntilEndParams{
			ID: "printer-1", Verb: "core.command.home",
			WaitMS: wait,
		}

		if err := params.Validate(); !errors.Is(err, deviceapi.ErrArgument) {
			t.Errorf("a wait of %d validated as %v, want ErrArgument", wait, err)
		}

		fleet := &endingFleet{}

		_, err := call(t, deviceapi.Handlers(fleet), deviceapi.MethodCommandUntilEnd, params)
		if err == nil {
			t.Errorf("the host took a wait of %d", wait)
		}

		if fleet.sawUntilEnd.ID != "" {
			t.Errorf("the host's fleet was reached with a wait of %d", wait)
		}
	}
}

// A failure the device reported and a driver that cannot say when a command
// ends reach the module as their own sentinels.
func TestTheCommandEndRefusalsCrossTheWire(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		code int
		want error
	}{
		{code: deviceapi.CodeCommandFailed, want: deviceapi.ErrCommandFailed},
		{code: deviceapi.CodeEndNotReported, want: deviceapi.ErrEndNotReported},
	} {
		client := deviceapi.NewClient(refusing{code: tc.code, message: "the host said so"})

		_, err := client.CommandUntilEnd(t.Context(), deviceapi.CommandUntilEndParams{
			ID: "printer-1", Verb: "core.command.home",
			WaitMS: 1000,
		})
		if !errors.Is(err, tc.want) {
			t.Errorf("code %d arrived as %v, want %v", tc.code, err, tc.want)
		}
	}

	fleet := &endingFleet{err: deviceapi.ErrCommandFailed}

	_, err := call(t, deviceapi.Handlers(fleet), deviceapi.MethodCommandUntilEnd, deviceapi.CommandUntilEndParams{
		ID: "printer-1", Verb: "core.command.home",
		WaitMS: 1000,
	})

	var coded *wirerpc.Error
	if !errors.As(err, &coded) || coded.Code != deviceapi.CodeCommandFailed {
		t.Errorf("the host sent %v, want code %d", err, deviceapi.CodeCommandFailed)
	}
}
