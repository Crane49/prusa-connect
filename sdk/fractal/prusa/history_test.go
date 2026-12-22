package prusa_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/prusa"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
)

func TestHistoryPage_roundTrip(t *testing.T) {
	t.Parallel()

	path, started, outcome, next := "/usb/box.bgcode", int64(1_000), prusa.OutcomeFinished, "box"
	page := prusa.HistoryPage{
		Jobs: []prusa.HistoryJob{{ID: "box", Path: &path, Started: &started, Ended: 2_000, Outcome: &outcome}},
		Next: &next,
	}

	text, err := page.Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	got, err := prusa.DecodeHistoryPage(text)
	if err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}

	if len(got.Jobs) != 1 || *got.Jobs[0].Path != path || got.Jobs[0].Ended != 2_000 || *got.Next != next ||
		got.Jobs[0].Size != nil {
		t.Errorf("the page came back as %s", text)
	}

	empty, err := prusa.HistoryPage{}.Encode()
	if err != nil || empty != `{"jobs":[],"next":null}` {
		t.Errorf("the last empty page is %s, %v", empty, err)
	}
}

func TestDecodeHistoryPage_refusals(t *testing.T) {
	t.Parallel()

	jobs := make([]string, 0, prusa.MaxHistoryJobs+1)
	for index := range prusa.MaxHistoryJobs + 1 {
		jobs = append(jobs, `{"id":"`+strconv.Itoa(index)+`","ended":1}`)
	}

	many := `{"jobs":[` + strings.Join(jobs, ",") + `],"next":null}`

	for name, text := range map[string]string{
		"not json":   `jobs`,
		"no id":      `{"jobs":[{"ended":1}],"next":null}`,
		"no end":     `{"jobs":[{"id":"a"}],"next":null}`,
		"a state":    `{"jobs":[{"id":"a","ended":1,"state":"FINISHED"}],"next":null}`,
		"an outcome": `{"jobs":[{"id":"a","ended":1,"outcome":"finished"}],"next":null}`,
		"too many":   many,
	} {
		if _, err := prusa.DecodeHistoryPage(text); !errors.Is(err, prusa.ErrBadHistoryPage) {
			t.Errorf("%s: the page was read, %v", name, err)
		}
	}
}

// TestTheEnumerationsOfAHistoryPageAreTheVocabulary: the values a page checks
// are the values enums.json lists.
func TestTheEnumerationsOfAHistoryPageAreTheVocabulary(t *testing.T) {
	t.Parallel()

	registry, err := schema.Load(prusa.Files)
	if err != nil {
		t.Fatalf("load the vocabulary: %v", err)
	}

	for name, want := range map[fractal.Identifier][]string{
		"HistoryOutcome": prusa.HistoryOutcomes, "PrinterState": prusa.PrinterStates,
	} {
		enum, ok := registry.Enum(name)
		if !ok {
			t.Fatalf("the vocabulary has no %s", name)
		}

		if values := slices.Collect(enum.Values()); !slices.Equal(values, want) {
			t.Errorf("%s lists %v, and a history page checks %v", name, values, want)
		}
	}
}
