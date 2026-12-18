package xbuddy

import (
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// A mapping in the firmware's shape passes, with tools counted from 1 on both
// sides.
func TestAToolMappingInShapePasses(t *testing.T) {
	t.Parallel()

	for name, raw := range map[string]string{
		"one tool onto the second":    `{"1":[2]}`,
		"a fallback and a second one": `{"1":[2,5],"3":[1]}`,
		"the last tool on both sides": `{"16":[16]}`,
		"an empty mapping":            `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := checkToolMapping(raw); err != nil {
				t.Fatalf("checkToolMapping(%s): %v", raw, err)
			}
		})
	}
}

// A mapping out of shape never reaches the printer.
func TestAToolMappingOutOfShapeIsRefused(t *testing.T) {
	t.Parallel()

	for name, raw := range map[string]string{
		"not an object":                 `[1]`,
		"null":                          `null`,
		"a file tool that is no number": `{"a":[1]}`,
		"file tool 0":                   `{"0":[1]}`,
		"a file tool past the bound":    `{"17":[1]}`,
		"no printer tool":               `{"1":[]}`,
		"printer tool 0":                `{"1":[0]}`,
		"a printer tool past the bound": `{"1":[17]}`,
		"a negative printer tool":       `{"1":[-1]}`,
		"a printer tool named twice":    `{"1":[2,3,2]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := checkToolMapping(raw); err == nil {
				t.Fatalf("checkToolMapping(%s) passed", raw)
			}
		})
	}
}

// START_PRINT's J frame carries the mapping as it was written, and the path as
// it was given.
func TestAStartPrintFrameCarriesTheToolMappingAsWritten(t *testing.T) {
	t.Parallel()

	args := arguments{
		verb:     VerbStartPrint,
		declared: wireTable[VerbStartPrint].args,
		values:   map[string]string{"path": "usb/part.bgcode", argToolMapping: `{"1":[2]}`},
	}

	kwargs, err := args.kwargs()
	if err != nil {
		t.Fatalf("kwargs: %v", err)
	}

	if got := string(kwargs[argToolMapping]); got != `{"1":[2]}` {
		t.Fatalf("the frame carries tool_mapping %s, want {\"1\":[2]}", got)
	}

	if got := string(kwargs["path"]); got != `"usb/part.bgcode"` {
		t.Fatalf("the frame carries path %s", got)
	}

	args.values[argToolMapping] = `{"0":[1]}`

	if _, err = args.kwargs(); !errors.Is(err, ErrArgumentUnusable) {
		t.Fatalf("a mapping counted from 0 built a frame: %v", err)
	}
}

// A mapping out of shape is refused with a registered code naming the
// argument, so an HTTP caller reads a 400 and a module reads ErrArgument, and
// the session says so before anything is sent.
func TestAToolMappingOutOfShapeIsAnArgumentRefusal(t *testing.T) {
	t.Parallel()

	cmd := connectorapi.Command{
		Verb: VerbStartPrint,
		Args: map[string]string{"path": "usb/part.bgcode", argToolMapping: `{"1":[0]}`},
	}

	err := (&Session{}).CheckArguments(cmd)

	var refusal *fault.Fault
	if !errors.As(err, &refusal) || refusal.Code() != connectorapi.ArgumentMalformed.Code() {
		t.Fatalf("CheckArguments = %v, want %s", err, connectorapi.ArgumentMalformed.Code())
	}

	if refusal.Status() != http.StatusBadRequest {
		t.Fatalf("the refusal is HTTP %d, want 400", refusal.Status())
	}

	if !errors.Is(err, ErrArgumentUnusable) {
		t.Fatalf("the refusal %v does not keep ErrArgumentUnusable as its cause", err)
	}

	want := fault.Params{
		fault.StringParam("verb", VerbStartPrint.String()),
		fault.StringParam("argument", argToolMapping),
		fault.StringParam("kind", connectorapi.KindOpaque.String()),
	}
	if got := refusal.Params(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the refusal carries %v, want %v", got, want)
	}

	cmd.Args[argToolMapping] = `{"1":[2]}`
	if err = (&Session{}).CheckArguments(cmd); err != nil {
		t.Fatalf("CheckArguments refused a mapping in shape: %v", err)
	}
}
