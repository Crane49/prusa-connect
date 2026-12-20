package app

// The prints a device from a source ran before it arrived here
// (ADR-20261219-5m2 rules 21 and 22). The server that holds the printer keeps
// its history. This server records the prints it sees from the state, as it
// does for a printer connected here, and reads the ones it has not seen.

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/prusa3d/prusa-connect/internal/platform/devicestore"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// The bounds on the prints read from a source (ADR-20261219-5m2 rule 23).
const (
	// maxBackfilledPrints is how many prints one read of a device's history
	// keeps.
	maxBackfilledPrints = 1000
	// maxBackfilledPerInstance is how many prints the reads of one link
	// instance keep while this process runs.
	maxBackfilledPerInstance = 100_000
	// maxHistoryPages bounds how many pages one read takes, so a source that
	// answers a Next forever cannot hold the read.
	maxHistoryPages = maxBackfilledPrints / connectorapi.MaxHistoryPage
)

// history is what one read of a source's history keeps: the prints that
// started after cutoff, which is the newest print this server holds, and
// ended before arrived, at most budget of them.
type history struct {
	cutoff  time.Time
	arrived time.Time
	budget  int
}

// newestHeldPrint is where the history of a device's source is read up to:
// the end of the newest print this server holds of it, or its start while it
// runs, and the zero time for a device with none. A failed read says no, so
// a store that is down does not cause a second copy later.
func (d *devices) newestHeldPrint(ctx context.Context, id string) (time.Time, bool) {
	held, err := d.records.DeviceJobs(ctx, id, 1)
	if err != nil {
		d.log.WarnContext(ctx, "the prints of a printer could not be read, so its history is not read from its server",
			"printer", id, "error", err.Error())

		return time.Time{}, false
	}

	if len(held) == 0 {
		return time.Time{}, true
	}

	if held[0].Ended.IsZero() {
		return held[0].Started, true
	}

	return held[0].Ended, true
}

// readSourceHistory reads the history of a device's session, newest first,
// until it meets a print this server already holds, and keeps what read
// allows. A print that ended after the arrival is one this server records
// from the state itself. A session with no history reads nothing. It returns
// how many prints it kept.
func (d *devices) readSourceHistory(
	ctx context.Context, log *slog.Logger, id string, session connectorapi.Session, read history,
) int {
	source, ok := capability.As[connectorapi.HistorySource](session)
	if !ok || read.budget <= 0 {
		return 0
	}

	kept := 0
	after := ""

	for range maxHistoryPages {
		page, err := source.History(ctx, after)
		if err != nil {
			log.WarnContext(ctx, "the history of a printer could not be read from its server",
				"printer", id, "error", err.Error())

			break
		}

		rows, older := sourcedJobRows(id, page.Jobs, read)
		rows = rows[:min(len(rows), read.budget-kept)]

		if err = d.records.SaveDeviceJobs(ctx, rows...); err != nil {
			log.WarnContext(ctx, "the history of a printer from its server could not be stored",
				"printer", id, "error", err.Error())

			break
		}

		kept += len(rows)

		if older || kept >= read.budget || page.Next == "" || page.Next == after {
			break
		}

		after = page.Next
	}

	return kept
}

// sourcedJobRows are the rows of the prints of one page that the read keeps,
// and whether the page reached a print that ended by the cutoff, past which
// every print is one this server holds.
func sourcedJobRows(id string, jobs []connectorapi.EndedJob, read history) ([]devicestore.PrinterJob, bool) {
	rows := make([]devicestore.PrinterJob, 0, len(jobs))
	older := false

	for _, job := range jobs {
		if job.Ended.IsZero() || !job.Ended.Before(read.arrived) {
			continue
		}

		if !read.cutoff.IsZero() && !job.Ended.After(read.cutoff) {
			older = true

			continue
		}

		started := job.Started
		if started.IsZero() || started.After(job.Ended) {
			started = job.Ended
		}

		// A print that started before the newest one held is that one, or
		// one older, as the source tells it.
		if !read.cutoff.IsZero() && !started.After(read.cutoff) {
			continue
		}

		rows = append(rows, devicestore.PrinterJob{
			JobID:       sourcedJobID(id, job.ID, started),
			DeviceID:    id,
			DeviceJobID: job.DeviceJobID,
			Path:        job.Path,
			DisplayName: job.DisplayName,
			Size:        max(job.Size, 0),
			State:       job.State,
			Progress:    percent(job.Progress),
			Started:     started,
			Ended:       job.Ended,
			Outcome:     jobOutcomeOf(job.Outcome),
		})
	}

	return rows, older
}

// fullPercent is the progress of a finished print.
const fullPercent = 100

// percent is a progress another server reported, held to 0 to fullPercent.
func percent(progress float64) float64 {
	if math.IsNaN(progress) {
		return 0
	}

	return min(max(progress, 0), fullPercent)
}

// sourcedJobID is the id this server gives a print it read from a source: a
// version 7 UUID with the start of the print as its time, and the rest taken
// from the device and the print's id at the source. A second read gives the
// same id, so it writes the same row, and a source cannot name a print of
// another device.
func sourcedJobID(device, job string, started time.Time) string {
	sum := sha256.Sum256([]byte(device + "\x00" + job))

	var id uuid.UUID

	var ms [8]byte
	binary.BigEndian.PutUint64(ms[:], uint64(max(started.UnixMilli(), 0)))
	copy(id[:6], ms[2:])
	copy(id[6:], sum[:10])

	id[6] = id[6]&lowNibble | uuidVersion7
	id[8] = id[8]&variantBits | uuidVariant

	return id.String()
}

// backfillSourced reads the history of a device from a source on its
// arrival, from the newest print this server holds on. It runs after the
// device arrived, so the print rows have a device to belong to. It returns
// how many prints it kept.
func (d *devices) backfillSourced(
	ctx context.Context, log *slog.Logger, id string, session connectorapi.Session, read history,
) int {
	kept := d.readSourceHistory(ctx, log, id, session, read)
	if kept > 0 {
		log.InfoContext(ctx, "the history of a printer was read from its server", "printer", id, "prints", kept)
	}

	return kept
}
