package app

// The devices a link module announces (ADR-20261219-5m2). Each case runs a
// link module at one end of a pipe, with a driver that serves printers from
// memory, and the host's fleet at the other.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/kernel/admission"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/platform/devicestore"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/internal/transport/stream"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

const (
	// zabovresky is a printer of zabovresky below brno, as hq's link names it.
	zabovresky = "hq/brno/zabovresky/7d1c0a2e"
	// vinohrady is a printer of vinohrady below praha.
	vinohrady = "hq/praha/vinohrady/91fb33c0"
	// pauseVerb is the one verb the link's devices may accept.
	pauseVerb = connectorapi.Capability("core.command.pause_print")
)

// TestAnAnnouncedPrinterArrivesWithNoOwnerInTheOrg is ADR-20261219-5m2 rules
// 7, 9 and 14: the printer is admitted with no approval and no owner, placed
// in the org, bound to the unit id of its source, and its record names the
// server that holds it.
func TestAnAnnouncedPrinterArrivesWithNoOwnerInTheOrg(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	plane.openOwner = func() string { return manager }
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")

	owners, err := graph.DeviceOwners(t.Context(), id)
	require.NoError(t, err)
	require.Empty(t, owners, "a printer of a server below took an owner here")

	tuples, err := graph.Tuples(t.Context())
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(tuples, func(held authz.Tuple) bool {
		return held == tuple(t, authz.TypeDevice, id, authz.RelOrg, "org:"+bootstrapOrg)
	}), "the printer is not placed in the org")

	viewing(t, graph, id)

	device, err := plane.Get(t.Context(), operator, id)
	require.NoError(t, err)
	require.Equal(t, &httpapi.DeviceSource{Module: "link:fractal", Path: []string{"brno", "zabovresky"}}, device.Source)
	require.Equal(t, "link:fractal:brno/zabovresky/7d1c0a2e", device.UnitUID)
	require.Equal(t, "MK4 …0001", device.Name)
	require.Equal(t, "link:fractal", device.Driver)
	require.True(t, device.Connected)
	require.Empty(t, device.Issues, "a printer of a server below reads as uncovered by a capability profile")
}

// ADR-20261219-5m2 rule 7: a printer connected here cannot take the unit id of
// a printer from a source, and a printer from a source whose key reads like a
// local unit id is a different device.
func TestAPrinterFromASourceHasAUnitIDNoLocalPrinterTakes(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	local := arriveThrough(t, plane, "xbuddy",
		connectorapi.Identity{Vendor: "Prusa", Model: "MK4", UnitUID: "brno/zabovresky/7d1c0a2e"})
	sourced := link.announce(t, zabovresky, "hq")
	require.NotEqual(t, local, sourced)

	host := plane.Arrivals("xbuddy", nil, nil, "")

	for _, identity := range []connectorapi.Identity{
		{Model: "MK4", UnitUID: "link:fractal:brno/zabovresky/7d1c0a2e"},
		{Model: "MK4", UnitUID: "FP-1", UnitUIDAlias: " link:fractal:brno/zabovresky/7d1c0a2e"},
	} {
		_, err := host.Admit(t.Context(), identity)
		require.ErrorIs(t, err, connectorapi.ErrDeviceRefused, "a local printer took the unit id %q", identity.UnitUID)
	}
}

// ADR-20261219-5m2 rule 7: the unit id holds the key below this server, so a
// server moved under another one keeps the ids of the printers below it.
func TestAServerMovedUnderAnotherKeepsItsRemotePrinters(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	before := link.announce(t, zabovresky, "hq")

	link.exit(t, before)

	link = link.restart(t)
	after := link.announce(t, "root/"+zabovresky, "root/hq")

	require.Equal(t, before, after, "moving this server gave its remote printers new ids")
}

// ADR-20261219-5m2 rule 12: a module process that exits leaves its printers
// departed, and an announce after it brings them back under the same id.
func TestAModuleExitLeavesItsPrintersDeparted(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")

	link.exit(t, id)

	_, _, retired := plane.entryOf(t, id).retirement()
	require.False(t, retired, "a module exit retired the printer")

	link = link.restart(t)
	require.Equal(t, id, link.announce(t, zabovresky, "hq"))
}

// A module that starts again announces its printers again at once, and the
// fleet may still hold the session of the ended process. The printer arrives
// again once that session is let go, and the announce is not lost.
func TestARestartedModuleBringsItsPrinterBackBeforeTheOldSessionEnds(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")

	link.stop()

	again := link.restart(t)
	require.Equal(t, id, again.announce(t, zabovresky, "hq"))
}

// ADR-20261219-5m2 rule 10: lost ends the session and the printer departs. It
// is not retired.
func TestALostPrinterDeparts(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")

	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawLost,
	}))

	require.Eventually(t, func() bool { return plane.entryOf(t, id).departure() != nil },
		5*time.Second, 10*time.Millisecond, "the printer did not depart")

	_, _, retired := plane.entryOf(t, id).retirement()
	require.False(t, retired, "a lost printer was retired")
}

// ADR-20261219-5m2 rule 11: gone retires the printer, removes every grant on
// it and releases its binding, and the record stays.
func TestAGonePrinterIsRetiredAndItsGrantsRemoved(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	viewing(t, graph, id)
	managing(t, graph, id)

	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawGone,
	}))

	requireRetiredAtSource(t, plane, graph, id)
}

// A retirement the record store refuses once is tried again, as the module
// sends no second gone.
func TestAGonePrinterIsRetiredAfterTheStoreRefusedItOnce(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)

	hub, err := stream.New(stream.Options{Site: "local", Authorizer: visibility{graph: graph}, Logger: discard()})
	require.NoError(t, err)
	t.Cleanup(hub.Close)

	store := &refusingOnce{records: recordsOf(t, graph)}
	plane := newDevices(graph, store, hub, discard(), bootstrapOrg, staging{}, fleetMeters{}, 0)
	t.Cleanup(plane.Close)

	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	viewing(t, graph, id)

	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawGone,
	}))

	requireRetiredAtSource(t, plane, graph, id)
	require.True(t, store.refused.Load(), "the store refused no retirement")
}

// A printer whose session could not be opened is dialled again while the
// module process runs, as that process holds it as announced and does not
// announce it again.
func TestAPrinterWhoseDialFailedIsDialledAgain(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)
	link.driver.refuse.Store(2)

	require.NoError(t, link.module.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovresky, Here: "hq"}))

	link.arrived(t, zabovresky, "hq")
	require.Equal(t, int32(0), link.driver.refuse.Load())
}

// ADR-20261219-5m2 rule 11: a printer withdrawn as gone by a module that
// restarted, and so holds no session for it, is retired too.
func TestAGonePrinterOfARestartedModuleIsRetired(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	link.exit(t, id)

	link = link.restart(t)
	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawGone,
	}))

	requireRetiredAtSource(t, plane, graph, id)
}

// ADR-20261219-5m2 rule 13: a link that is uninstalled retires every printer it
// announced, and a link still declared keeps its own.
func TestAnUninstalledLinkRetiresItsPrinters(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	managing(t, graph, id)

	link.sources.SyncDeviceSources(t.Context(), []ref.Ref{link.instance})

	_, _, retired := plane.entryOf(t, id).retirement()
	require.False(t, retired, "a link that is still declared lost its printer")

	link.sources.SyncDeviceSources(t.Context(), nil)

	requireRetiredAtSource(t, plane, graph, id)
}

// An announce from a link that is being uninstalled waits for neither side,
// and the link takes no printer once its sessions were stopped.
func TestAnAnnounceDuringAnUninstallTakesNoPrinter(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	finished := make(chan struct{})

	go func() {
		defer close(finished)

		for range 200 {
			source := link.source()

			var both sync.WaitGroup

			both.Go(func() {
				_ = source.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovresky, Here: "hq"})
			})
			both.Go(func() { link.sources.SyncDeviceSources(t.Context(), nil) })
			both.Wait()
		}
	}()

	select {
	case <-finished:
	case <-time.After(30 * time.Second):
		t.Fatal("an announce and an uninstall of one link deadlocked")
	}

	source := link.source()
	link.sources.SyncDeviceSources(t.Context(), nil)

	err := source.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovresky, Here: "hq"})
	require.ErrorIs(t, err, errSourceNotReady, "an uninstalled link took a printer")
}

// ADR-20261219-5m2 rule 16: a person cannot retire a printer another server
// holds while it reports.
func TestAPrinterFromASourceIsNotRetiredByAPerson(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	managing(t, graph, id)

	requireFaultCode(t, plane.Retire(t.Context(), manager, id), httpfault.CodeDeviceSourced())

	_, _, retired := plane.entryOf(t, id).retirement()
	require.False(t, retired)
}

// ADR-20261219-5m2 rule 16: a printer from a source that does not report is
// retired by a person here only, and announced again it arrives as a new
// device.
func TestAPrinterFromASourceThatDoesNotReportIsRetiredByAPerson(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	before := link.announce(t, zabovresky, "hq")
	managing(t, graph, before)

	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawLost, Here: "hq",
	}))
	require.Eventually(t, func() bool { return plane.entryOf(t, before).departure() != nil },
		5*time.Second, 10*time.Millisecond, "the printer did not depart")

	require.NoError(t, plane.Retire(t.Context(), manager, before))

	reason, _, retired := plane.entryOf(t, before).retirement()
	require.True(t, retired)
	require.Equal(t, retirementRemovedByOperator, reason)

	after := link.announce(t, zabovresky, "hq")
	require.NotEqual(t, before, after, "the printer announced again took the retired id")
}

// ADR-20261219-5m2 rules 17 and 19: a rename goes to the module, and the name
// the printer then reports is the one shown. A printer with no serial that
// reports no name is shown under the end of its key.
func TestARenameOfAPrinterFromASourceGoesToItsServer(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	managing(t, graph, id)

	named, err := plane.SetName(t.Context(), manager, id, "Workshop MK4")
	require.NoError(t, err)
	require.Equal(t, "Workshop MK4", named)
	require.Equal(t, "Workshop MK4", <-link.driver.renamed)

	require.Eventually(t, func() bool {
		device, getErr := plane.Get(t.Context(), manager, id)

		return getErr == nil && device.Name == "Workshop MK4"
	}, 5*time.Second, 10*time.Millisecond, "the name the printer reported is not shown")

	link.driver.noSerial = true
	other := link.announce(t, vinohrady, "hq")
	managing(t, graph, other)

	device, err := plane.Get(t.Context(), manager, other)
	require.NoError(t, err)
	require.Equal(t, "MK4 …33c0", device.Name)
}

// ADR-20261219-5m2 rules 21 and 22: an arrival of a printer from a source
// reads the prints that ended before it and that this server does not hold.
// A print that ended after the arrival is not taken, and a later arrival
// reads only up to the newest print it holds, so no print is kept twice.
func TestAPrinterFromASourceBringsTheHistoryItDoesNotHold(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	ended := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	later := connectorapi.EndedJob{
		ID: "later", DeviceJobID: "18", Path: "usb/late.bgcode", Started: time.Now(),
		Ended: time.Now().Add(time.Hour), Outcome: "finished",
	}
	box := connectorapi.EndedJob{
		ID: "box", DeviceJobID: "17", Path: "usb/box.bgcode", DisplayName: "box.bgcode", State: "FINISHED",
		Progress: 100, Started: ended.Add(-time.Hour), Ended: ended, Outcome: "finished",
	}
	cat := connectorapi.EndedJob{
		ID: "cat", DeviceJobID: "16", Path: "usb/cat.bgcode", Started: ended.Add(-3 * time.Hour),
		Ended: ended.Add(-2 * time.Hour), Outcome: "cancelled",
	}
	link.driver.history = []connectorapi.EndedJob{later, box, cat}

	id := link.announce(t, zabovresky, "hq")
	viewing(t, graph, id)

	held := func(want int) httpapi.DeviceJobPage {
		var page httpapi.DeviceJobPage

		require.Eventually(t, func() bool {
			var err error
			page, err = plane.JobHistory(t.Context(), operator, id, httpapi.DeviceJobQuery{})

			return err == nil && len(page.Items) == want
		}, 5*time.Second, 10*time.Millisecond, "the history of the printer was not read from its server")

		return page
	}

	page := held(2)
	require.Equal(t, "usb/box.bgcode", page.Items[0].Path)
	require.Equal(t, "17", page.Items[0].DeviceJobID)
	require.Equal(t, "usb/cat.bgcode", page.Items[1].Path)
	require.Equal(t, int32(3), link.driver.reads.Load())

	link.exit(t, id)

	// A print that ran below while the printer was away from here.
	away := connectorapi.EndedJob{
		ID: "away", DeviceJobID: "19", Path: "usb/away.bgcode", Started: ended.Add(10 * time.Minute),
		Ended: ended.Add(20 * time.Minute), Outcome: "finished",
	}

	again := link.restart(t)
	again.driver.history = []connectorapi.EndedJob{later, away, box, cat}
	require.Equal(t, id, again.announce(t, zabovresky, "hq"))

	page = held(3)
	require.Equal(t, "usb/away.bgcode", page.Items[0].Path)
	require.Equal(t, int32(3), again.driver.reads.Load(), "the read went past the newest print held here")
}

// ADR-20261219-5m2 rule 23: the history reads of one link instance keep at
// most maxBackfilledPerInstance prints while this process runs.
func TestTheHistoryReadsOfALinkAreBounded(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	ended := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	for n := range 5 {
		link.driver.history = append(link.driver.history, connectorapi.EndedJob{
			ID: strconv.Itoa(n), Started: ended.Add(-time.Duration(n+1) * time.Hour),
			Ended: ended.Add(-time.Duration(n) * time.Hour), Outcome: "finished",
		})
	}

	source := link.source()
	source.mu.Lock()
	source.backfilled = maxBackfilledPerInstance - 2
	source.mu.Unlock()

	id := link.announce(t, zabovresky, "hq")
	viewing(t, graph, id)

	require.Eventually(t, func() bool {
		page, err := plane.JobHistory(t.Context(), operator, id, httpapi.DeviceJobQuery{})

		return err == nil && len(page.Items) == 2
	}, 5*time.Second, 10*time.Millisecond, "the read did not keep the prints left in the budget")

	jobs := sourcedJobRowsOf(t, plane, id)
	require.Len(t, jobs, 2, "the read kept more than the budget of the link")
}

// sourcedJobRowsOf is every print the store holds of one device.
func sourcedJobRowsOf(t *testing.T, plane *devices, id string) []devicestore.PrinterJob {
	t.Helper()

	jobs, err := plane.records.DeviceJobs(t.Context(), id, 100)
	require.NoError(t, err)

	return jobs
}

// A progress another server reported is held to 0 to 100, as a progress
// reported here is.
func TestAProgressReadFromASourceIsClamped(t *testing.T) {
	t.Parallel()

	ended := time.Now().Add(-time.Hour)
	read := history{arrived: time.Now()}

	for _, tc := range []struct {
		name     string
		reported float64
		want     float64
	}{
		{"over a hundred", 250, 100},
		{"below zero", -4, 0},
		{"not a number", math.NaN(), 0},
		{"in range", 42.5, 42.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			jobs := []connectorapi.EndedJob{{ID: "j", Ended: ended, Progress: tc.reported}}
			rows, _ := sourcedJobRows("d", jobs, read)
			require.Len(t, rows, 1)
			require.InDelta(t, tc.want, rows[0].Progress, 0)
		})
	}
}

// ADR-20261219-5m2 rule 15: the source filter selects the printers connected
// here or a subtree of the servers below, and the order puts the printers
// connected here first. A caller who sees part of the fleet is counted only
// the part they see.
func TestTheListingFiltersAndOrdersBySource(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	local := arriveThrough(t, plane, "xbuddy", connectorapi.Identity{Vendor: "Prusa", Model: "XL", UnitUID: "FP-XL"})
	brno := link.announce(t, zabovresky, "hq")
	praha := link.announce(t, vinohrady, "hq")

	for _, id := range []string{local, brno, praha} {
		managing(t, graph, id)
	}

	viewing(t, graph, local)
	viewing(t, graph, praha)

	listed := func(principal string, query httpapi.DeviceQuery) ([]string, map[string]int) {
		page, err := plane.List(t.Context(), principal, query)
		require.NoError(t, err)

		ids := make([]string, 0, len(page.Items))
		for _, item := range page.Items {
			ids = append(ids, item.ID)
		}

		counts := map[string]int{}

		for _, filter := range page.Filters {
			if filter.Param == filterSource {
				for _, value := range filter.Values {
					counts[value.Value] = value.Count
				}
			}
		}

		return ids, counts
	}

	ids, _ := listed(manager, httpapi.DeviceQuery{Sources: []string{"local"}})
	require.Equal(t, []string{local}, ids)

	ids, _ = listed(manager, httpapi.DeviceQuery{Sources: []string{"BRNO"}})
	require.Equal(t, []string{brno}, ids)

	ids, _ = listed(manager, httpapi.DeviceQuery{Sources: []string{"brno/zabovresky", "praha"}, Sort: sortByID})
	require.ElementsMatch(t, []string{brno, praha}, ids)

	ids, _ = listed(manager, httpapi.DeviceQuery{Sources: []string{"brno/zab"}})
	require.Empty(t, ids, "a path matched a server whose name it only starts")

	ids, _ = listed(manager, httpapi.DeviceQuery{Search: "zabov"})
	require.Equal(
		t,
		[]string{brno},
		ids,
		"the search did not find a printer by the server that holds it, which its unit id names",
	)

	ids, counts := listed(manager, httpapi.DeviceQuery{Sort: sortBySource})
	require.Equal(t, []string{local, brno, praha}, ids)
	require.Equal(t, map[string]int{
		"local": 1, "brno": 1, "brno/zabovresky": 1, "praha": 1, "praha/vinohrady": 1,
	}, counts)

	ids, counts = listed(operator, httpapi.DeviceQuery{Sources: []string{"brno"}})
	require.Empty(t, ids)
	require.Equal(t, map[string]int{"local": 1, "brno": 0, "praha": 1, "praha/vinohrady": 1}, counts,
		"the counts tell a caller about a printer they may not see")

	_, err := plane.List(t.Context(), manager, httpapi.DeviceQuery{Sort: "path"})
	require.Error(t, err)
}

// A gone followed at once by an announce of the same key does not retire the
// new session: the announce waits for the retirement and arrives as a new
// device (ADR-20261219-5m2 rule 11).
func TestAPrinterAnnouncedAgainRightAfterAGoneArrivesAsANewDevice(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	before := link.announce(t, zabovresky, "hq")

	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawGone, Here: "hq",
	}))

	after := link.announce(t, zabovresky, "hq")
	require.NotEqual(t, before, after, "the printer announced again took the retired id")

	requireRetiredAtSourceOnly(t, plane, before)

	plane.sourcing.Wait()

	entry, live := plane.entry(after)
	require.True(t, live, "the retirement of the old id closed the new session")
	require.Nil(t, entry.departure())

	_, _, retired := entry.retirement()
	require.False(t, retired, "the printer announced again was retired")
}

// Close waits for a retirement a gone started, so it is written before the
// store closes.
func TestClosingTheFleetWaitsForARetirementAtSource(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")

	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zabovresky, Reason: driverwire.WithdrawGone, Here: "hq",
	}))
	plane.Close()

	stored, err := plane.records.DeviceRecords(t.Context())
	require.NoError(t, err)

	index := slices.IndexFunc(stored, func(record devicestore.DeviceRecord) bool { return record.DeviceID == id })
	require.NotEqual(t, -1, index, "the printer has no stored record")
	require.Equal(t, retirementSourceGone, stored[index].RetiredReason, "Close returned before the retirement")
}

// A departure the flush has not written yet when the printer is retired is
// older than the retirement, so the flush that follows does not write it over
// the retirement, whether the plane still holds the entry or not.
func TestARetirementIsNotWrittenOverByAQueuedDeparture(t *testing.T) {
	t.Parallel()

	for name, dropped := range map[string]bool{"held": false, "dropped": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			plane := planeOn(t, newGraph(t))
			link := linkOn(t, plane)

			id := link.announce(t, zabovresky, "hq")
			link.exit(t, id)
			plane.flush()

			departure := plane.entryOf(t, id).forceRecord()

			plane.mu.Lock()
			plane.pending[id] = departure

			if dropped {
				delete(plane.departed, id)
			}
			plane.mu.Unlock()

			require.NoError(t, plane.retireSourced(t.Context(), id))
			plane.flush()

			stored, err := plane.records.DeviceRecords(t.Context())
			require.NoError(t, err)

			index := slices.IndexFunc(stored, func(record devicestore.DeviceRecord) bool {
				return record.DeviceID == id
			})
			require.NotEqual(t, -1, index, "the printer has no stored record")
			require.Equal(t, retirementSourceGone, stored[index].RetiredReason,
				"the departure was written over the retirement")
			require.NotEmpty(t, stored[index].Departure, "the retirement was written over the departure")
		})
	}
}

// An announce that comes while the session of the key is still being dialled
// may come from a module process that started after the one dialled. The
// session is dialled once more, so the announce is not lost.
func TestAnAnnounceDuringTheDialOfAnEndedProcessIsNotLost(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	entered, gate := make(chan struct{}), make(chan struct{})
	first := link.sources.reach

	link.sources.mu.Lock()
	link.sources.reach = func(ctx context.Context, instance ref.Ref) (driverwire.Peer, <-chan struct{}, error) {
		close(entered)
		<-gate

		return first(ctx, instance)
	}
	link.sources.mu.Unlock()

	require.NoError(t, link.module.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovresky, Here: "hq"}))
	<-entered
	link.stop()

	again := link.restart(t)
	require.NoError(t, again.module.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovresky, Here: "hq"}))
	close(gate)

	again.arrived(t, zabovresky, "hq")
}

// ADR-20261219-5m2 rule 13: an uninstall retires a printer whose entry the
// plane no longer holds, as happens to a departed printer past
// departedLimit, because it reads the identity bindings.
func TestAnUninstallRetiresAPrinterWhoseEntryWasDropped(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")
	managing(t, graph, id)
	link.exit(t, id)

	plane.mu.Lock()
	delete(plane.departed, id)
	plane.mu.Unlock()

	link.sources.SyncDeviceSources(t.Context(), nil)
	plane.sourcing.Wait()

	require.Empty(t, plane.identities.metDevice("link:fractal:brno/zabovresky/7d1c0a2e"),
		"the binding of a printer with no entry was kept")
	requireNoGrantsOn(t, graph, id)
}

// ADR-20261219-5m2 rule 11: a gone that carries here retires only the device
// bound under that exact key, and never another server's printer whose key
// ends the same.
func TestAGoneWithHereRetiresOnlyThatKey(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	link := linkOn(t, plane)

	id := link.announce(t, "hq/brno/7d1c0a2e", "hq")

	zlinPrinter := "hq/zlin/brno/7d1c0a2e"
	require.NoError(t, link.module.Withdraw(t.Context(), driverwire.WithdrawParams{
		Key: zlinPrinter, Reason: driverwire.WithdrawGone, Here: "hq",
	}))
	plane.sourcing.Wait()

	_, _, retired := plane.entryOf(t, id).retirement()
	require.False(t, retired, "a gone for another server's key retired this printer")
}

// A link module cannot announce a printer of a server below called local,
// which the source filter reads as the printers connected here.
func TestAServerBelowCalledLocalIsRefused(t *testing.T) {
	t.Parallel()

	link := linkOn(t, planeOn(t, newGraph(t)))

	require.Error(t, link.module.Announce(t.Context(), driverwire.AnnounceParams{Key: "hq/Local/7d1c0a2e", Here: "hq"}))
	deeper := driverwire.AnnounceParams{Key: "hq/brno/local/7d1c0a2e", Here: "hq"}
	require.NoError(t, link.module.Announce(t.Context(), deeper))
}

// ADR-20261219-5m2 rule 23: a link instance that announces new keys past its
// bounds is refused, and a key it already holds is not counted again.
func TestALinkCannotAnnounceNewPrintersPastItsBounds(t *testing.T) {
	t.Parallel()

	t.Run("new keys in one window", func(t *testing.T) {
		t.Parallel()

		plane := planeOn(t, newGraph(t))
		link := linkOn(t, plane)

		held := link.announce(t, zabovresky, "hq")
		link.exit(t, held)
		link = link.restart(t)

		source := link.source()
		source.mu.Lock()
		source.windowStart, source.windowNew = time.Now(), newSourcedPerWindow
		source.mu.Unlock()

		require.Error(t, link.module.Announce(t.Context(), driverwire.AnnounceParams{Key: vinohrady, Here: "hq"}))
		require.Equal(t, held, link.announce(t, zabovresky, "hq"), "a key already held was refused")
	})

	t.Run("devices held", func(t *testing.T) {
		t.Parallel()

		plane := planeOn(t, newGraph(t))
		link := linkOn(t, plane)

		for n := range maxSourcedDevices {
			id := mintDeviceID()
			plane.identities.bind(id, "link:fractal:brno/"+strconv.Itoa(n))
			plane.identities.meet(id)
		}

		require.Error(t, link.module.Announce(t.Context(), driverwire.AnnounceParams{Key: zabovresky, Here: "hq"}))
	})
}

// ADR-20261219-5m2 rule 23: past maxRetiredSourced retired printers of one
// link, the oldest retirement is removed with its record and its grants.
func TestTheOldestRetiredPrintersOfALinkArePurged(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)

	retiredAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	rows := make([]authz.DeviceRow, 0, maxRetiredSourced+1)
	records := make([]devicestore.DeviceRecord, 0, maxRetiredSourced+1)

	for n := range maxRetiredSourced + 1 {
		id := mintDeviceID()
		rows = append(rows, authz.DeviceRow{ID: id, Name: id})
		records = append(records, devicestore.DeviceRecord{
			DeviceID: id, Driver: "link:fractal", UnitUID: "link:fractal:brno/" + strconv.Itoa(n),
			RetiredReason: retirementSourceGone, RetiredAt: retiredAt.Add(time.Duration(n) * time.Second),
		})
	}

	require.NoError(t, graph.UpsertDevices(t.Context(), rows...))
	require.NoError(t, plane.records.SaveDeviceRecords(t.Context(), records...))
	viewing(t, graph, records[0].DeviceID)

	require.NoError(t, plane.purgeRetiredSourced(t.Context(), "link:fractal"))

	stored, err := plane.records.DeviceRecords(t.Context())
	require.NoError(t, err)
	require.Len(t, stored, maxRetiredSourced)
	require.False(t, slices.ContainsFunc(stored, func(record devicestore.DeviceRecord) bool {
		return record.DeviceID == records[0].DeviceID
	}), "the oldest retirement was kept")
	requireNoGrantsOn(t, graph, records[0].DeviceID)
}

// A name another server reports is held to the bounds of a name typed here.
func TestTheNameOfAPrinterFromASourceIsBounded(t *testing.T) {
	t.Parallel()

	require.Equal(t, "Workshop MK4", shownName(" Work\nshop\x00 MK4 "))
	require.Equal(t, maxDeviceNameRunes, utf8.RuneCountInString(shownName(strings.Repeat("ž", 500))))
}

// A rename the link module did not take is a fault a client can act on, and
// never an internal error.
func TestARefusedRenameOfAPrinterFromASourceIsAFault(t *testing.T) {
	t.Parallel()

	plane := planeOn(t, newGraph(t))
	entry := &device{id: "d", identity: connectorapi.Identity{UnitUID: "link:fractal:brno/7d1c0a2e"}}

	for _, tc := range []struct {
		name string
		err  error
		want fault.Code
	}{
		{"the session ended", fmt.Errorf("rename: %w", driverwire.ErrNoSession), fault.PrinterSessionEnded.Code()},
		{"no rename part", fmt.Errorf("rename: %w", driverwire.ErrNotSupported), connectorapi.CapabilityNotSupported.Code()},
		{"a fault from below", fault.PrinterCommandRejected.New("no"), fault.PrinterCommandRejected.Code()},
		{"anything else", errors.New("the wire timed out"), httpfault.CodeLinkNotAnswering()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			requireFaultCode(t, plane.renameRefused(t.Context(), entry, tc.err), tc.want)
		})
	}
}

// A registration whose fingerprint is the unit id of a printer from a source
// binds nothing, so approving it never makes the approver its owner.
func TestARegistrationCannotClaimAPrinterFromASource(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, zabovresky, "hq")

	require.NoError(t, plane.registrationApproved(t.Context(),
		admission.Registration{Fingerprint: "link:fractal:brno/zabovresky/7d1c0a2e"}, manager))

	owners, err := graph.DeviceOwners(t.Context(), id)
	require.NoError(t, err)
	require.Empty(t, owners, "an approval made a person the owner of a printer another server holds")
	require.Equal(t, id, plane.identities.metDevice("link:fractal:brno/zabovresky/7d1c0a2e"))
}

// A printer from a source is never one connected here, whatever its path,
// and the facets show a server's name as that server spells it.
func TestTheSourceFilterTellsAPrinterFromASourceFromALocalOne(t *testing.T) {
	t.Parallel()

	filter := deviceFilter{sources: []string{sourceLocal}}
	require.False(t, filter.admitsSource(deviceFacts{sourced: true}), "a printer from a source was listed as local")
	require.True(t, filter.admitsSource(deviceFacts{}))

	graph := newGraph(t)
	plane := planeOn(t, graph)
	link := linkOn(t, plane)

	id := link.announce(t, "hq/Brno/zabovresky/7d1c0a2e", "hq")
	managing(t, graph, id)

	page, err := plane.List(t.Context(), manager, httpapi.DeviceQuery{})
	require.NoError(t, err)

	var shown []string

	for _, facet := range page.Filters {
		if facet.Param == filterSource {
			for _, value := range facet.Values {
				shown = append(shown, value.Value)
			}
		}
	}

	require.ElementsMatch(t, []string{"Brno", "Brno/zabovresky"}, shown)
}

// requireRetiredAtSourceOnly waits for one device to be retired at its source.
func requireRetiredAtSourceOnly(t *testing.T, plane *devices, id string) {
	t.Helper()

	require.Eventually(t, func() bool {
		reason, _, retired := plane.entryOf(t, id).retirement()

		return retired && reason == retirementSourceGone
	}, 5*time.Second, 10*time.Millisecond, "the printer was not retired")
}

// requireNoGrantsOn checks that no grant but the org placement is left on a
// device.
func requireNoGrantsOn(t *testing.T, graph *authz.Store, id string) {
	t.Helper()

	tuples, err := graph.Tuples(t.Context())
	require.NoError(t, err)

	for _, held := range tuples {
		if held.Object().ID() == id {
			require.Equal(t, authz.RelOrg, held.Relation(), "a grant on the device stayed")
		}
	}
}

// source is the host's side of this link instance.
func (l *linkHarness) source() *linkSource {
	source, ok := l.sources.forModule(l.instance).(*linkSource)
	if !ok {
		panic("the link source is not the host's own")
	}

	return source
}

// requireRetiredAtSource waits for the retirement a withdraw or an uninstall
// starts, and checks what it leaves.
func requireRetiredAtSource(t *testing.T, plane *devices, graph *authz.Store, id string) {
	t.Helper()

	require.Eventually(t, func() bool {
		reason, _, retired := plane.entryOf(t, id).retirement()

		return retired && reason == retirementSourceGone
	}, 5*time.Second, 10*time.Millisecond, "the printer was not retired")

	require.Eventually(t, func() bool {
		tuples, err := graph.Tuples(t.Context())
		require.NoError(t, err)

		for _, held := range tuples {
			if held.Object().ID() == id && held.Relation() != authz.RelOrg {
				return false
			}
		}

		return true
	}, 5*time.Second, 10*time.Millisecond, "a grant on the retired printer stayed")

	require.Eventually(t, func() bool {
		return plane.identities.metDevice("link:fractal:brno/zabovresky/7d1c0a2e") == ""
	}, 5*time.Second, 10*time.Millisecond, "the binding of the retired printer was kept")
}

// viewing gives the operator the viewer role on one device.
func viewing(t *testing.T, graph *authz.Store, id string) {
	t.Helper()

	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelViewer, operator)))
}

// entryOf is the entry the plane holds for an id, live or departed.
func (d *devices) entryOf(t *testing.T, id string) *device {
	t.Helper()

	entry, seen := d.known(id)
	require.True(t, seen, "the plane holds no entry for %s", id)

	return entry
}

// linkHarness is one process of a link module and the host's side of it.
type linkHarness struct {
	instance ref.Ref
	plane    *devices
	sources  *moduleSources
	module   *driverwire.Module
	driver   *sourcedPrinters
	// stop ends the module process.
	stop func()
}

// linkOn starts the first process of the link module fractal on a pipe.
func linkOn(t *testing.T, plane *devices) *linkHarness {
	t.Helper()

	return linkAgain(t, &moduleSources{
		baseline: func(ref.Ref) (connectorapi.Set, error) {
			return connectorapi.Set{pauseVerb: {Flag: true, Kind: connectorapi.KindFlag}}, nil
		},
		plane: plane,
		log:   discard(),
	})
}

// restart starts the next process of the module, which the host meets with
// the sources it kept.
func (l *linkHarness) restart(t *testing.T) *linkHarness {
	t.Helper()

	return linkAgain(t, l.sources)
}

func linkAgain(t *testing.T, sources *moduleSources) *linkHarness {
	t.Helper()

	instance, err := ref.New(ref.KindLink, "fractal")
	require.NoError(t, err)

	hostEnd, childEnd := sourcePipe(t)
	hostMethods, childMethods := wirerpc.Methods{}, wirerpc.Methods{}

	host, err := wirerpc.NewConn(hostEnd, wirerpc.Options{Role: wirerpc.RoleHost, Methods: hostMethods})
	require.NoError(t, err)

	child, err := wirerpc.NewConn(childEnd, wirerpc.Options{Role: wirerpc.RoleChild, Methods: childMethods})
	require.NoError(t, err)

	client := driverwire.NewClient()

	sources.mu.Lock()
	sources.client = func(ref.Ref) *driverwire.Client { return client }
	sources.reach = func(context.Context, ref.Ref) (driverwire.Peer, <-chan struct{}, error) {
		return host, host.Done(), nil
	}
	sources.mu.Unlock()

	driver := &sourcedPrinters{renamed: make(chan string, 1)}
	module := driverwire.NewModule(child, nil)
	require.NoError(t, module.Use(driver))

	maps.Copy(hostMethods, client.Handlers())
	maps.Copy(hostMethods, driverwire.SourceHandlers(sources.forModule(instance)))
	maps.Copy(childMethods, module.Handlers())

	ctx, cancel := context.WithCancel(context.Background())
	stop := sync.OnceFunc(func() {
		module.Close()
		cancel()
		_ = hostEnd.Close()
		_ = childEnd.Close()
	})

	t.Cleanup(stop)

	go func() { _ = host.Serve(ctx) }()
	go func() { _ = child.Serve(ctx) }()

	return &linkHarness{
		instance: instance, plane: sources.plane, sources: sources, module: module, driver: driver, stop: stop,
	}
}

// announce announces a printer and waits until the plane holds its session.
func (l *linkHarness) announce(t *testing.T, key, here string) string {
	t.Helper()

	require.NoError(t, l.module.Announce(t.Context(), driverwire.AnnounceParams{Key: key, Here: here}))

	return l.arrived(t, key, here)
}

// arrived waits until the plane holds the session of an announced printer.
func (l *linkHarness) arrived(t *testing.T, key, here string) string {
	t.Helper()

	unit := sourcedUnit(l.instance, relativeKey(key, here))

	var id string

	require.Eventually(t, func() bool {
		id = l.plane.identities.metDevice(unit)
		if id == "" {
			return false
		}

		entry, live := l.plane.entry(id)

		return live && entry.departure() == nil
	}, 5*time.Second, 10*time.Millisecond, "the announced printer did not arrive")

	return id
}

// exit ends the module process and waits for the printer to depart.
func (l *linkHarness) exit(t *testing.T, id string) {
	t.Helper()

	l.stop()

	require.Eventually(t, func() bool { return l.plane.entryOf(t, id).departure() != nil },
		5*time.Second, 10*time.Millisecond, "the printer did not depart with its module")
}

// sourcedPrinters serves an MK4 at any address.
type sourcedPrinters struct {
	renamed  chan string
	noSerial bool
	// history is the history every printer keeps, one print per page, and
	// reads counts how many pages were read.
	history []connectorapi.EndedJob
	reads   atomic.Int32
	// refuse is how many connects are refused before one is served.
	refuse atomic.Int32
}

func (*sourcedPrinters) Baseline() connectorapi.Set {
	return connectorapi.Set{pauseVerb: {Flag: true, Kind: connectorapi.KindFlag}}
}

func (d *sourcedPrinters) Connect(
	_ context.Context, _ connectorapi.Endpoint, profile connectorapi.Set,
) (connectorapi.Session, error) {
	if d.refuse.Add(-1) >= 0 {
		return nil, errors.New("the printer node is not in the shadow yet")
	}

	d.refuse.Store(0)

	serial := "SN0001"
	if d.noSerial {
		serial = ""
	}

	s := &sourcedPrinter{
		serial: serial, caps: d.Baseline().Intersect(profile), renamed: d.renamed,
		states: make(chan connectorapi.StatePatch, 16), driver: d,
	}
	s.states <- connectorapi.StatePatch{Path: "/state", Value: json.RawMessage(`"IDLE"`)}

	return s, nil
}

// sourcedPrinter is one printer the link serves. It reports a unit id of its
// own, which the host does not take.
type sourcedPrinter struct {
	serial  string
	caps    connectorapi.Set
	renamed chan string
	driver  *sourcedPrinters

	mu     sync.Mutex
	states chan connectorapi.StatePatch
	closed bool
}

func (s *sourcedPrinter) Identity() connectorapi.Identity {
	return connectorapi.Identity{Vendor: "Prusa", Model: "MK4", Serial: s.serial, UnitUID: "claimed-by-the-module"}
}

func (s *sourcedPrinter) Capabilities() (connectorapi.Set, uint64) { return s.caps.Clone(), 1 }

func (s *sourcedPrinter) Do(context.Context, connectorapi.Command) (connectorapi.Result, error) {
	return connectorapi.Result{OK: true}, nil
}

func (s *sourcedPrinter) State() <-chan connectorapi.StatePatch { return s.states }

func (s *sourcedPrinter) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.closed {
		s.closed = true
		close(s.states)
	}

	return nil
}

// Rename reports the new name in the state, as a server below does once it
// has taken it.
func (s *sourcedPrinter) Rename(_ context.Context, name string) error {
	s.renamed <- name

	raw, err := json.Marshal(name)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return errors.New("the session is closed")
	}

	s.states <- connectorapi.StatePatch{Path: sourceNamePath, Value: raw}

	return nil
}

// History answers one print per page, the cursor being the index of the next.
func (s *sourcedPrinter) History(_ context.Context, after string) (connectorapi.HistoryPage, error) {
	s.driver.reads.Add(1)

	index := 0
	if after != "" {
		var err error
		if index, err = strconv.Atoi(after); err != nil {
			return connectorapi.HistoryPage{}, err
		}
	}

	if index >= len(s.driver.history) {
		return connectorapi.HistoryPage{}, nil
	}

	page := connectorapi.HistoryPage{Jobs: []connectorapi.EndedJob{s.driver.history[index]}}
	if index+1 < len(s.driver.history) {
		page.Next = strconv.Itoa(index + 1)
	}

	return page, nil
}

// sourcePipe is the two ends of a channel built from operating system pipes.
func sourcePipe(t *testing.T) (host, child *sourcePipeEnd) {
	t.Helper()

	hostReads, childWrites, err := os.Pipe()
	require.NoError(t, err)

	childReads, hostWrites, err := os.Pipe()
	require.NoError(t, err)

	return &sourcePipeEnd{hostReads, hostWrites}, &sourcePipeEnd{childReads, childWrites}
}

type sourcePipeEnd struct{ r, w *os.File }

func (e *sourcePipeEnd) Read(p []byte) (int, error)  { return e.r.Read(p) }
func (e *sourcePipeEnd) Write(p []byte) (int, error) { return e.w.Write(p) }
func (e *sourcePipeEnd) Close() error                { return errors.Join(e.r.Close(), e.w.Close()) }

// refusingOnce is a record store that refuses the first write of a
// retirement and takes the rest, which is a database that did not answer for
// a moment.
type refusingOnce struct {
	records

	refused atomic.Bool
}

func (r *refusingOnce) SaveDeviceRecords(ctx context.Context, records ...devicestore.DeviceRecord) error {
	retires := slices.ContainsFunc(records, func(record devicestore.DeviceRecord) bool {
		return record.RetiredReason != ""
	})

	if retires && r.refused.CompareAndSwap(false, true) {
		return errors.New("the record store is not answering")
	}

	return r.records.SaveDeviceRecords(ctx, records...)
}
