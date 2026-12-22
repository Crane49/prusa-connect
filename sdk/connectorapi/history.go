package connectorapi

import (
	"context"
	"time"
)

// MaxHistoryPage is how many prints one HistoryPage carries at most. The host
// refuses a longer page.
const MaxHistoryPage = 100

// HistorySource is an optional interface of a Session whose device keeps its
// own history of prints, such as a printer that another server holds
// (ADR-20261219-5m2 rule 21). The host reads it on each arrival of the
// device, up to the newest print it already holds, and keeps the prints that
// ended before the arrival in its own history. A host reaches it with
// Histories.
type HistorySource interface {
	// History returns one page of the prints that have ended, newest first.
	// after is empty for the first page and the Next of the page before for
	// every later one.
	History(ctx context.Context, after string) (HistoryPage, error)
}

// HistoryPage is one page of the prints a device ran. A page with no Next is
// the last one.
type HistoryPage struct {
	Jobs []EndedJob `json:"jobs"`
	Next string     `json:"next,omitempty"`
}

// EndedJob is one print that has ended, as the device's own history holds it.
type EndedJob struct {
	// ID names the print in the device's history. It stays the same each
	// time the history is read.
	ID string `json:"id"`
	// DeviceJobID is the job number the machine issued, as text.
	DeviceJobID string `json:"device_job_id,omitempty"`
	// Path is the file on the machine's own storage, and DisplayName is what
	// the machine shows for it.
	Path        string `json:"path,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	// Size is the printed file's length in bytes, and zero when unknown.
	Size int64 `json:"size,omitempty"`
	// State is the machine's word for the print when it ended.
	State string `json:"state,omitempty"`
	// Progress is whole percent when the print ended.
	Progress float64 `json:"progress,omitempty"`
	// Started and Ended bound the print. Ended is never zero.
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
	// Outcome is how the print ended: finished, failed, cancelled or unknown.
	Outcome string `json:"outcome,omitempty"`
}

// Histories returns the HistorySource of a session. It reports false for a
// session whose device keeps no history of its own.
func Histories(s Session) (HistorySource, bool) {
	source, ok := s.(HistorySource)

	return source, ok
}
