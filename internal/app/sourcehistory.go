package app

// The prints a device from a source ran before it arrived here
// (ADR-20261219-5m2 rules 21 and 22). The server that holds the printer keeps
// its history. This server records the prints it sees from the state, as it
// does for a printer connected here, and reads the older ones once.

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/prusa3d/prusa-connect/internal/platform/devicestore"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// maxHistoryPages bounds how many pages one read of a source's history takes,
// so a source that answers a Next forever cannot hold the read.
const maxHistoryPages = 100

// needsHistory reports whether this server holds no print of a device yet,
// which is when the history of its source is read. A failed read says no, so
// a store that is down does not cause a second copy later.
func (d *devices) needsHistory(ctx context.Context, id string) bool {
	held, err := d.records.DeviceJobs(ctx, id, 1)
	if err != nil {
		d.log.WarnContext(ctx, "the prints of a printer could not be read, so its history is not read from its server",
			"printer", id, "error", err.Error())

		return false
	}

	return len(held) == 0
}

// readSourceHistory reads the history of a device's session and keeps every
// print that ended before arrived. A print that ended later is one this
// server recorded from the state itself. A session with no history reads
// nothing. It returns how many prints it kept.
func (d *devices) readSourceHistory(
	ctx context.Context, log *slog.Logger, id string, session connectorapi.Session, arrived time.Time,
) int {
	source, ok := capability.As[connectorapi.HistorySource](session)
	if !ok {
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

		rows := sourcedJobRows(id, page.Jobs, arrived)
		if err = d.records.SaveDeviceJobs(ctx, rows...); err != nil {
			log.WarnContext(ctx, "the history of a printer from its server could not be stored",
				"printer", id, "error", err.Error())

			break
		}

		kept += len(rows)

		if page.Next == "" || page.Next == after {
			break
		}

		after = page.Next
	}

	return kept
}

// sourcedJobRows are the rows of the prints of one page that ended before
// arrived.
func sourcedJobRows(id string, jobs []connectorapi.EndedJob, arrived time.Time) []devicestore.PrinterJob {
	rows := make([]devicestore.PrinterJob, 0, len(jobs))

	for _, job := range jobs {
		if job.Ended.IsZero() || !job.Ended.Before(arrived) {
			continue
		}

		started := job.Started
		if started.IsZero() || started.After(job.Ended) {
			started = job.Ended
		}

		rows = append(rows, devicestore.PrinterJob{
			JobID:       sourcedJobID(id, job.ID, started),
			DeviceID:    id,
			DeviceJobID: job.DeviceJobID,
			Path:        job.Path,
			DisplayName: job.DisplayName,
			Size:        max(job.Size, 0),
			State:       job.State,
			Progress:    job.Progress,
			Started:     started,
			Ended:       job.Ended,
			Outcome:     jobOutcomeOf(job.Outcome),
		})
	}

	return rows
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

// backfillSourced reads the history of a device from a source once, when
// this server holds no print of it. It runs after the device arrived, so the
// print rows have a device to belong to.
func (d *devices) backfillSourced(
	ctx context.Context, log *slog.Logger, id string, session connectorapi.Session, needed bool, arrived time.Time,
) {
	if !needed {
		return
	}

	if kept := d.readSourceHistory(ctx, log, id, session, arrived); kept > 0 {
		log.InfoContext(ctx, "the history of a printer was read from its server", "printer", id, "prints", kept)
	}
}
