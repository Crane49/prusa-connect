package app

// What one link instance can make this server keep: how many devices, how many
// retired ones, how many new keys an hour, and how much print history it reads
// (ADR-20261219-5m2 rule 23).

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/prusa3d/prusa-connect/internal/platform/devicestore"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
)

// driverwire.MaxAnnounced bounds the devices one
// module process holds at once. These bound what a module that rotates its
// keys leaves behind.
const (
	// maxSourcedDevices is how many devices of one link instance this server
	// holds that are not retired, live or not. An announce of a new key over
	// it is refused.
	maxSourcedDevices = 2 * driverwire.MaxAnnounced
	// maxRetiredSourced is how many retired devices of one link instance this
	// server keeps. Past it the oldest retirements are removed with their
	// records, their prints and their grants.
	maxRetiredSourced = driverwire.MaxAnnounced
	// newSourcedPerWindow is how many new keys one link instance may announce
	// in newSourcedWindow. A new key mints a device id and a device record.
	newSourcedPerWindow = driverwire.MaxAnnounced
	newSourcedWindow    = time.Hour
)

// purgeRetiredSourced removes the oldest retired devices of one link instance
// past maxRetiredSourced. Removing the device row takes its record, its
// prints, its cameras and its grants with it.
func (d *devices) purgeRetiredSourced(ctx context.Context, instance string) error {
	stored, err := d.records.DeviceRecords(ctx)
	if err != nil {
		return fmt.Errorf("read the stored fleet to purge the retired printers of %s: %w", instance, err)
	}

	var retired []devicestore.DeviceRecord

	for _, record := range stored {
		if of, _, sourced := sourcedOf(record.UnitUID); sourced && of == instance && record.RetiredReason != "" {
			retired = append(retired, record)
		}
	}

	if len(retired) <= maxRetiredSourced {
		return nil
	}

	slices.SortFunc(retired, func(a, b devicestore.DeviceRecord) int { return a.RetiredAt.Compare(b.RetiredAt) })

	purged := retired[:len(retired)-maxRetiredSourced]

	for _, record := range purged {
		if err = d.graph.RemoveDevice(ctx, record.DeviceID); err != nil {
			return fmt.Errorf("remove the retired printer %s: %w", record.DeviceID, err)
		}

		d.mu.Lock()
		delete(d.departed, record.DeviceID)
		delete(d.pending, record.DeviceID)
		d.mu.Unlock()
	}

	d.log.InfoContext(ctx, "the oldest retired printers of a link module were removed, past the number kept",
		"resource", instance, "printers", len(purged), "kept", maxRetiredSourced)

	return nil
}

// admitNewLocked counts one new key of this instance against its bounds. The
// caller holds s.mu.
func (s *linkSource) admitNewLocked(fleet *devices, now time.Time) error {
	if held := len(fleet.identities.metUnder(s.instance.String() + ":")); held >= maxSourcedDevices {
		return fmt.Errorf("%w: the host holds %d printers of this module", driverwire.ErrTooMany, held)
	}

	if now.Sub(s.windowStart) >= newSourcedWindow {
		s.windowStart, s.windowNew = now, 0
	}

	if s.windowNew >= newSourcedPerWindow {
		return fmt.Errorf("%w: %d new printers in %s", driverwire.ErrTooMany, s.windowNew, newSourcedWindow)
	}

	s.windowNew++

	return nil
}

// takeHistory is how many prints the next history read of this instance may
// keep, which it holds until returnHistory gives back what it did not use.
func (s *linkSource) takeHistory() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	budget := max(min(maxBackfilledPrints, maxBackfilledPerInstance-s.backfilled), 0)
	s.backfilled += budget

	return budget
}

func (s *linkSource) returnHistory(unused int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.backfilled -= unused
}

// purge removes the oldest retired devices of this instance past the number
// kept. A purge asked for while one runs is one more pass of that one.
func (s *linkSource) purge(ctx context.Context, fleet *devices, log *slog.Logger) {
	s.mu.Lock()
	if s.purging {
		s.purgeAgain = true
		s.mu.Unlock()

		return
	}

	s.purging = true
	s.mu.Unlock()

	for {
		if err := fleet.purgeRetiredSourced(ctx, s.instance.String()); err != nil {
			log.ErrorContext(ctx, "the retired printers of a link module could not be purged",
				"resource", s.instance.String(), "error", err.Error())
		}

		s.mu.Lock()
		again := s.purgeAgain
		s.purging, s.purgeAgain = again, false
		s.mu.Unlock()

		if !again {
			return
		}
	}
}
