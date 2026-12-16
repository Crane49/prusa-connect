package deviceapi_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// A body that names half a source is refused on the client's side, before a
// round trip: a source inside no storage and a storage with no path in it both
// name no file, and neither can be answered by guessing what the caller meant.
func TestAPrintNamingHalfASourceIsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]deviceapi.PrintParams{
		"a storage with no path inside it": {ID: "p1", Storage: "bench", Path: "usb/part.bgcode"},
		"a path inside no storage":         {ID: "p1", Source: "part.bgcode", Path: "usb/part.bgcode"},
		"no file on the printer":           {ID: "p1", Storage: "bench", Source: "part.bgcode"},
		"keep_both with no storage":        {ID: "p1", Path: "usb/part.bgcode", KeepBoth: true},
		"delete_source outside the module's folder": {
			ID: "p1", Storage: "bench", Source: "part.bgcode", Path: "usb/part.bgcode", DeleteSource: true,
		},
	}

	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := params.Validate(); !errors.Is(err, deviceapi.ErrInvalidQuery) {
				t.Fatalf("the params were held to be %v, want %v", err, deviceapi.ErrInvalidQuery)
			}
		})
	}
}

// A request naming a storage and a file inside it, and one naming a file the
// printer already holds, are both whole requests.
func TestAWholePrintRequestPasses(t *testing.T) {
	t.Parallel()

	cases := map[string]deviceapi.PrintParams{
		"a file from a storage": {
			ID: "p1", Storage: "bench", Source: "part.bgcode", Path: "usb/part.bgcode",
		},
		"a file the printer already holds": {ID: "p1", Path: "usb/part.bgcode"},
		"a file of the module's folder it gives away": {
			ID: "p1", Storage: deviceapi.ModuleDataStorage, Source: "part.bgcode",
			Path: "usb/part.bgcode", DeleteSource: true,
		},
		"start arguments": {
			ID: "p1", Path: "usb/part.bgcode", StartArgs: map[string]string{"tool_mapping": `{"1":[2,5]}`},
		},
	}

	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := params.Validate(); err != nil {
				t.Fatalf("a whole request was refused: %v", err)
			}
		})
	}
}

// Every field carries a bound, and a value over it is refused rather than cut.
func TestAPrintOverTheBoundsIsRefused(t *testing.T) {
	t.Parallel()

	long := func(n int) string {
		out := make([]byte, n)
		for index := range out {
			out[index] = 'a'
		}

		return string(out)
	}

	cases := map[string]deviceapi.PrintParams{
		"the path":      {ID: "p1", Path: long(deviceapi.MaxPathBytes + 1)},
		"the storage":   {ID: "p1", Path: "usb/p.bgcode", Storage: long(deviceapi.MaxStorageBytes + 1), Source: "p"},
		"the source":    {ID: "p1", Path: "usb/p.bgcode", Storage: "bench", Source: long(deviceapi.MaxSourceBytes + 1)},
		"no device":     {Path: "usb/p.bgcode"},
		"the device id": {ID: long(deviceapi.MaxIDBytes + 1), Path: "usb/p.bgcode"},
	}

	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := params.Validate(); err == nil {
				t.Fatal("a request outside the published bounds was accepted")
			}
		})
	}
}

// The host reads the params as the module wrote them, and the two ids come
// back on the answer.
func TestTheHostReadsAPrintAsItWasWritten(t *testing.T) {
	t.Parallel()

	fleet := &fakeFleet{started: deviceapi.Started{TransferID: "01TRANSFER"}}

	params := deviceapi.PrintParams{
		Principal: "user:alpha", ID: "p1",
		Storage: "bench", Source: "models/part.bgcode", Path: "usb/part.bgcode",
		StartArgs:      map[string]string{"tool_mapping": `{"1":[3,4],"2":[1]}`},
		AcceptWithinMS: 55000,
	}

	answered, err := call(t, deviceapi.Handlers(fleet), deviceapi.MethodPrintWithStartArgs, params)
	if err != nil {
		t.Fatalf("print: %v", err)
	}

	if !reflect.DeepEqual(fleet.sawPrint, params) {
		t.Fatalf("the host was asked for %+v, want %+v", fleet.sawPrint, params)
	}

	started, ok := answered.(deviceapi.Started)
	if !ok || started.TransferID != "01TRANSFER" {
		t.Fatalf("the answer is %+v, want the transfer the host opened", answered)
	}
}

// The time a module will wait for the printer to accept the file needs a
// storage to wait on, cannot be negative and is held to the longest wait the
// contract names.
func TestTheTimeAModuleWaitsIsHeldToItsBounds(t *testing.T) {
	t.Parallel()

	from := func(within int64, storage string) deviceapi.PrintParams {
		params := deviceapi.PrintParams{ID: "p1", Path: "usb/p.bgcode", AcceptWithinMS: within}
		if storage != "" {
			params.Storage, params.Source = storage, "p.bgcode"
		}

		return params
	}

	refused := map[string]deviceapi.PrintParams{
		"no storage":    from(1000, ""),
		"below zero":    from(-1, "bench"),
		"above the max": from(deviceapi.MaxAcceptWithin.Milliseconds()+1, "bench"),
	}

	for name, params := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := params.Validate(); !errors.Is(err, deviceapi.ErrInvalidQuery) {
				t.Fatalf("Validate = %v, want ErrInvalidQuery", err)
			}
		})
	}

	for _, within := range []int64{0, 1, deviceapi.MaxAcceptWithin.Milliseconds()} {
		if err := from(within, "bench").Validate(); err != nil {
			t.Fatalf("a wait of %d ms was refused: %v", within, err)
		}
	}
}

// A storage the caller may not read and a file that is not there are one
// refusal, and it reaches the module as this contract's own sentinel.
func TestAPrintRefusalCrossesAsItsSentinel(t *testing.T) {
	t.Parallel()

	cases := map[error]int{
		deviceapi.ErrNoFile:       deviceapi.CodeNoFile,
		deviceapi.ErrDenied:       deviceapi.CodeDenied,
		deviceapi.ErrInvalidQuery: deviceapi.CodeInvalidQuery,
		deviceapi.ErrNameTaken:    deviceapi.CodeNameTaken,
		deviceapi.ErrPrintRefused: deviceapi.CodePrintRefused,
		deviceapi.ErrPrintFailed:  deviceapi.CodePrintFailed,
	}

	for sentinel, code := range cases {
		t.Run(sentinel.Error(), func(t *testing.T) {
			t.Parallel()

			fleet := &fakeFleet{err: sentinel}

			_, err := call(t, deviceapi.Handlers(fleet), deviceapi.MethodPrint,
				deviceapi.PrintParams{ID: "p1", Path: "usb/part.bgcode"})

			var coded *wirerpc.Error
			if !errors.As(err, &coded) || coded.Code != code {
				t.Fatalf("the refusal crossed as %v, want code %d", err, code)
			}
		})
	}
}

// Start arguments are held to the bounds of a command's arguments, and the path
// is the host's to name.
func TestStartArgsOutOfShapeAreRefused(t *testing.T) {
	t.Parallel()

	many := map[string]string{}
	for at := range deviceapi.MaxArgs {
		many[strings.Repeat("a", at+1)] = "1"
	}

	cases := map[string]map[string]string{
		"the path":       {deviceapi.StartPathArg: "usb/other.bgcode"},
		"a nameless one": {"": "1"},
		"a long value":   {"tool_mapping": strings.Repeat("1", deviceapi.MaxArgBytes+1)},
		"too many":       many,
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			params := deviceapi.PrintParams{ID: "p1", Path: "usb/part.bgcode", StartArgs: args}
			if err := params.Validate(); !errors.Is(err, deviceapi.ErrInvalidQuery) {
				t.Fatalf("the params were held to be %v, want %v", err, deviceapi.ErrInvalidQuery)
			}
		})
	}
}

// A print with start arguments goes as its own method, so a host older than
// them answers ErrNotServed and starts nothing. Sent as device.print, such a
// host would drop the arguments and start the file without them.
func TestAPrintWithStartArgsOnAnOlderHostIsNotServed(t *testing.T) {
	t.Parallel()

	fleet := &fakeFleet{}

	methods := deviceapi.Handlers(fleet)
	delete(methods, deviceapi.MethodPrintWithStartArgs)

	client := deviceapi.NewClient(methodSession{methods: methods})

	_, err := client.Print(t.Context(), deviceapi.PrintParams{
		ID: "p1", Path: "usb/part.bgcode", StartArgs: map[string]string{"tool_mapping": `{"1":[2]}`},
	})
	if !errors.Is(err, deviceapi.ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}

	if fleet.sawPrint.ID != "" {
		t.Fatalf("the older host started %+v", fleet.sawPrint)
	}

	if _, err = client.Print(t.Context(), deviceapi.PrintParams{ID: "p1", Path: "usb/part.bgcode"}); err != nil {
		t.Fatalf("a print without start arguments on the older host: %v", err)
	}
}

// The client sends a print with start arguments as its own method, and the
// host takes each kind of print on its own method only.
func TestStartArgsTravelOnlyOnTheirOwnMethod(t *testing.T) {
	t.Parallel()

	withArgs := deviceapi.PrintParams{
		ID: "p1", Path: "usb/part.bgcode", StartArgs: map[string]string{"tool_mapping": `{"1":[2]}`},
	}
	without := deviceapi.PrintParams{ID: "p1", Path: "usb/part.bgcode"}

	fleet := &fakeFleet{}
	client := deviceapi.NewClient(methodSession{methods: deviceapi.Handlers(fleet)})

	if _, err := client.Print(t.Context(), withArgs); err != nil {
		t.Fatalf("print with start arguments: %v", err)
	}

	if !reflect.DeepEqual(fleet.sawPrint, withArgs) {
		t.Fatalf("the host was asked for %+v, want %+v", fleet.sawPrint, withArgs)
	}

	cases := map[wirerpc.Method]deviceapi.PrintParams{
		deviceapi.MethodPrint:              withArgs,
		deviceapi.MethodPrintWithStartArgs: without,
	}

	for method, params := range cases {
		refused := &fakeFleet{}

		_, err := call(t, deviceapi.Handlers(refused), method, params)

		var coded *wirerpc.Error
		if !errors.As(err, &coded) || coded.Code != deviceapi.CodeInvalidQuery {
			t.Errorf("%s with %d start arguments crossed as %v, want code %d",
				method, len(params.StartArgs), err, deviceapi.CodeInvalidQuery)
		}

		if refused.sawPrint.ID != "" {
			t.Errorf("%s with %d start arguments reached the fleet", method, len(params.StartArgs))
		}
	}
}
