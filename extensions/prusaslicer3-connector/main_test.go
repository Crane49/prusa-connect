package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"

	"github.com/prusa3d/prusaslicer3-connector/internal/connect"
)

// The largest file is the limit the operator approved for the upload route,
// and the wire's bound when the route was not approved.
func TestTheLargestFileIsTheGrantedUploadLimit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		grants wirerpc.Grants
		want   int64
	}{
		{"approved as asked", wirerpc.Grants{Staged: []wirerpc.StagedGrant{
			{Method: uploadMethod, Path: uploadPath, MaxMiB: 1024},
		}}, 1024 << 20},
		{"changed by the operator", wirerpc.Grants{Staged: []wirerpc.StagedGrant{
			{Method: uploadMethod, Path: uploadPath, MaxMiB: 3000},
		}}, 3000 << 20},
		{"another route", wirerpc.Grants{Staged: []wirerpc.StagedGrant{
			{Method: "POST", Path: uploadPath, MaxMiB: 3000},
		}}, routesapi.MaxModuleBody},
		{"not approved", wirerpc.Grants{}, routesapi.MaxModuleBody},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := maxUploadBytes(tc.grants); got != tc.want {
				t.Errorf("maxUploadBytes = %d, want %d", got, tc.want)
			}
		})
	}
}

// recorder answers every call with body and keeps the params it was sent.
type recorder struct {
	body   json.RawMessage
	params []any
}

func (r *recorder) Call(_ context.Context, _ wirerpc.Method, params any) (json.RawMessage, error) {
	r.params = append(r.params, params)

	return r.body, nil
}

// A print waits for the printer for the time it is given, and the host stops
// the transfer at that bound.
func TestAPrintAsksTheHostToWaitForThePrinter(t *testing.T) {
	t.Parallel()

	conn := &recorder{body: json.RawMessage(`{"transfer_id":"t1","path":"/usb/a[1].gcode"}`)}

	printed, err := fleet{devices: deviceapi.NewClient(conn)}.
		Print(t.Context(), "user:alice", "mk4-01", "1-a.gcode", "/usb/a.gcode", 55*time.Second)
	if err != nil || printed != "/usb/a[1].gcode" {
		t.Fatalf("printed %q, err %v", printed, err)
	}

	sent, ok := conn.params[0].(deviceapi.PrintParams)
	if !ok || !sent.KeepBoth || !sent.DeleteSource || sent.AcceptWithinMS != 55000 {
		t.Fatalf("sent %#v", conn.params[0])
	}
}

// A printer that did not answer in time reaches the connect package as a busy
// printer, which the slicer is told in a text.
func TestAHostThatIsBusyBecomesTheBusyRefusal(t *testing.T) {
	t.Parallel()

	if err := deviceRefusal(deviceapi.ErrBusy); !errors.Is(err, connect.ErrBusy) {
		t.Fatalf("err = %v, want %v", err, connect.ErrBusy)
	}
}
