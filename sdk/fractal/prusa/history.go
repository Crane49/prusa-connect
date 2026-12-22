package prusa

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// MaxHistoryJobs is how many prints one page of PrintHistory1.List carries at
// most.
const MaxHistoryJobs = 100

// ErrBadHistoryPage reports a page of PrintHistory1.List that is not one.
var ErrBadHistoryPage = errors.New("prusa: the text is no page of PrintHistory1.List")

// HistoryPage is the text PrintHistory1.List returns, as JSON: the prints
// that have ended, newest first. Next is the after of the next page, and null
// on the last page.
type HistoryPage struct {
	Jobs []HistoryJob `json:"jobs"`
	Next *string      `json:"next"`
}

// HistoryJob is one print of a HistoryPage. A value that is not known is
// null. Started and Ended are Unix milliseconds.
type HistoryJob struct {
	// ID names the print on the server that holds the printer. It stays the
	// same at every List.
	ID string `json:"id"`
	// JobNumber is the number the printer gave the print.
	JobNumber *string `json:"jobNumber"`
	// Path is the file on the printer's own storage, and DisplayName is what
	// the printer shows for it.
	Path        *string `json:"path"`
	DisplayName *string `json:"displayName"`
	// Size is the file's length in bytes.
	Size *int64 `json:"size"`
	// State is Printer1.state when the print ended, a value of PrinterState.
	State *string `json:"state"`
	// Progress is whole percent when the print ended.
	Progress *float64 `json:"progress"`
	Started  *int64   `json:"started"`
	Ended    int64    `json:"ended"`
	// Outcome is a value of HistoryOutcome: FINISHED, FAILED or CANCELLED.
	Outcome *string `json:"outcome"`
}

// The values of HistoryOutcome, the enumeration of HistoryJob.Outcome.
const (
	OutcomeFinished  = "FINISHED"
	OutcomeFailed    = "FAILED"
	OutcomeCancelled = "CANCELLED"
)

// HistoryOutcomes are the values of HistoryOutcome, and PrinterStates the
// values of PrinterState, as enums.json lists them.
//
//nolint:gochecknoglobals // fixed sets, read-only.
var (
	HistoryOutcomes = []string{OutcomeFinished, OutcomeFailed, OutcomeCancelled}
	PrinterStates   = []string{"READY", "BUSY", "PRINTING", "PAUSED", "ERROR", "BLOCKED"}
)

// Encode returns the page as the text List returns.
func (p HistoryPage) Encode() (string, error) {
	if p.Jobs == nil {
		p.Jobs = []HistoryJob{}
	}

	if err := p.check(); err != nil {
		return "", err
	}

	data, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode a history page: %w", err)
	}

	return string(data), nil
}

// DecodeHistoryPage reads the text List returned. It refuses a page with more
// than MaxHistoryJobs prints, a print with no id or no end, and a state or an
// outcome its enumeration does not list.
func DecodeHistoryPage(text string) (HistoryPage, error) {
	var page HistoryPage
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		return HistoryPage{}, fmt.Errorf("%w: %w", ErrBadHistoryPage, err)
	}

	if err := page.check(); err != nil {
		return HistoryPage{}, err
	}

	return page, nil
}

func (p HistoryPage) check() error {
	if len(p.Jobs) > MaxHistoryJobs {
		return fmt.Errorf(
			"%w: %d prints, and a page carries at most %d",
			ErrBadHistoryPage,
			len(p.Jobs),
			MaxHistoryJobs,
		)
	}

	for _, job := range p.Jobs {
		if job.ID == "" || job.Ended <= 0 {
			return fmt.Errorf("%w: a print has no id or no end", ErrBadHistoryPage)
		}

		if job.State != nil && !slices.Contains(PrinterStates, *job.State) {
			return fmt.Errorf("%w: the state %q is no PrinterState", ErrBadHistoryPage, *job.State)
		}

		if job.Outcome != nil && !slices.Contains(HistoryOutcomes, *job.Outcome) {
			return fmt.Errorf("%w: the outcome %q is no HistoryOutcome", ErrBadHistoryPage, *job.Outcome)
		}
	}

	return nil
}
