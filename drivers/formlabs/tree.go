package formlabs

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// The state paths this dialect writes besides the server's own. Everything
// Formlabs reports that no shared path has a word for is under /formlabs, so a
// page that knows this dialect finds it in one place.
const (
	statePath = "/state"

	statusPath             = "/formlabs/status"
	connectionPath         = "/formlabs/connection"
	ipAddressPath          = "/formlabs/ip_address"
	readyToPrintPath       = "/formlabs/ready_to_print"
	remotePrintEnabledPath = "/formlabs/remote_print_enabled"
	tankIDPath             = "/formlabs/tank/id"
	tankMaterialPath       = "/formlabs/tank/material"
	tankLayersPath         = "/formlabs/tank/layers_printed"
	cartridgesRoot         = "/formlabs/cartridges/"

	dashboardReachablePath = "/formlabs/dashboard/reachable"
	dashboardStatusPath    = "/formlabs/dashboard/status"
	dashboardAliasPath     = "/formlabs/dashboard/alias"

	printLayerPath      = "/formlabs/print/layer"
	printLayerCountPath = "/formlabs/print/layer_count"
	printMaterialPath   = "/formlabs/print/material_name"
	printVolumePath     = "/formlabs/print/volume_ml"
	printRunStatusPath  = "/formlabs/print/run_status"
)

// cartridgeID is the spelling a cartridge id must have to become a path
// segment. Formlabs' ids are hexadecimal; anything else is left out rather
// than escaped, because a path is an address and not a place for text.
var cartridgeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// tree is the state tree one reading and its view describe, as path and JSON
// value.
func tree(r reading, v view, dashboardConfigured, dashboardReachable bool) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	put := func(path string, value any) {
		encoded, err := json.Marshal(value)
		if err != nil {
			return
		}

		out[path] = encoded
	}

	put(statePath, v.state)

	if job := v.job; job != nil && job.id != "" {
		put(connectorapi.JobIDPath, job.id)

		if job.name != "" {
			put(connectorapi.JobPathPath, job.name)
			put(connectorapi.JobSizePath, nil)
		}

		if job.on() {
			put(connectorapi.JobTimeRemainingPath, wholeSeconds(v.remaining))

			if v.printing > 0 {
				put(connectorapi.JobTimePrintingPath, wholeSeconds(v.printing))
			}
		} else {
			put(connectorapi.JobOutcomePath, job.outcome)
			put(connectorapi.JobTimeRemainingPath, 0)
		}

		if v.progress >= 0 {
			put(connectorapi.JobProgressPath, v.progress)
		}
	}

	local := r.local
	put(statusPath, local.Status)
	putText(put, connectionPath, local.ConnectionType)
	putText(put, ipAddressPath, local.IPAddress)

	if local.ReadyToPrintNow != nil {
		put(readyToPrintPath, *local.ReadyToPrintNow)
	}

	if local.RemotePrintEnabled != nil {
		put(remotePrintEnabledPath, *local.RemotePrintEnabled)
	}

	putText(put, tankIDPath, local.TankID)
	putText(put, tankMaterialPath, local.TankMaterial)

	for id, cartridge := range local.Cartridges {
		if !cartridgeID.MatchString(id) {
			continue
		}

		root := cartridgesRoot + id + "/"
		putText(put, root+"material", cartridge.MaterialCode)

		if cartridge.OriginalML > 0 {
			put(root+"volume_ml", roundML(cartridge.OriginalML))
			put(root+"dispensed_ml", roundML(cartridge.DispensedML))
			put(root+"remaining_ml", roundML(math.Max(0, cartridge.OriginalML-cartridge.DispensedML)))
		}
	}

	if dashboardConfigured {
		put(dashboardReachablePath, dashboardReachable)
	}

	dashboardTree(put, r, v)

	return out
}

// dashboardTree adds what only the Dashboard knows.
func dashboardTree(put func(string, any), r reading, v view) {
	if r.dash == nil {
		return
	}

	putText(put, dashboardStatusPath, r.dash.PrinterStatus.Status)
	putText(put, dashboardAliasPath, r.dash.Alias)

	if tank := r.dash.TankStatus; tank != nil && tank.Tank != nil && tank.Tank.LayersPrinted != nil {
		put(tankLayersPath, *tank.Tank.LayersPrinted)
	}

	run := r.run()
	if !v.sameRun || run == nil {
		return
	}

	putText(put, printRunStatusPath, run.Status)
	putText(put, printMaterialPath, run.MaterialName)

	if run.CurrentlyPrintingLayer != nil {
		put(printLayerPath, *run.CurrentlyPrintingLayer)
	}

	if run.LayerCount != nil {
		put(printLayerCountPath, *run.LayerCount)
	}

	if run.VolumeML != nil {
		put(printVolumePath, roundML(*run.VolumeML))
	}
}

func putText(put func(string, any), path, value string) {
	if value != "" {
		put(path, value)
	}
}

func wholeSeconds(d time.Duration) int64 { return int64(d.Round(time.Second) / time.Second) }

func roundML(v float64) float64 { return math.Round(v*10) / 10 }

// diff is the patches that move the host's tree from before to after, in the
// order the host must read them.
//
// A print opens on a running state, so /state goes first when the printer is
// printing. A print closes on its outcome, so the job paths go first when it
// is not: the host then reads the outcome before the state that ends the
// print.
func diff(before, after map[string]json.RawMessage) []connectorapi.StatePatch {
	var job, rest []connectorapi.StatePatch

	var state *connectorapi.StatePatch

	add := func(path string, value json.RawMessage) {
		patch := connectorapi.StatePatch{Path: path, Value: value}

		switch {
		case path == statePath:
			state = &patch
		case len(path) > len("/job/") && path[:len("/job/")] == "/job/":
			job = append(job, patch)
		default:
			rest = append(rest, patch)
		}
	}

	for path, value := range after {
		if old, ok := before[path]; ok && string(old) == string(value) {
			continue
		}

		add(path, value)
	}

	for path := range before {
		if _, ok := after[path]; !ok {
			add(path, json.RawMessage("null"))
		}
	}

	byPath := func(list []connectorapi.StatePatch) {
		sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	}

	byPath(job)
	byPath(rest)

	out := make([]connectorapi.StatePatch, 0, len(job)+len(rest)+1)

	running := false
	if value, ok := after[statePath]; ok {
		running = string(value) == `"`+string(statePrinting)+`"` || string(value) == `"`+string(statePaused)+`"`
	}

	if state != nil && running {
		out = append(out, *state)
	}

	out = append(out, job...)

	if state != nil && !running {
		out = append(out, *state)
	}

	return append(out, rest...)
}
