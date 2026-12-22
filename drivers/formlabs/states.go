package formlabs

import "github.com/prusa3d/prusa-connect/sdk/connectorapi"

// The states this dialect reports at /state. The words are the server's own
// /state vocabulary, so a Formlabs printer sorts and filters beside a Prusa
// one. Formlabs' own word is kept beside them at statusPath.
//
// Formlabs' "Ready" is IDLE here. READY on this server is a printer a person
// has marked for the next print, which no Formlabs printer reports.
const (
	stateIdle      connectorapi.StateName = "IDLE"
	statePrinting  connectorapi.StateName = "PRINTING"
	statePaused    connectorapi.StateName = "PAUSED"
	stateFinished  connectorapi.StateName = "FINISHED"
	stateStopped   connectorapi.StateName = "STOPPED"
	stateAttention connectorapi.StateName = "ATTENTION"
)

// states is this dialect's declared state set. This driver monitors and
// commands nothing, so every move is one the printer makes on its own and
// every state accepts the status read alone.
//
// FINISHED is a print that ended with the platform still in the printer: a
// Form Studio 1 reports "Not ready" until somebody takes it out. ATTENTION is
// "Not ready" with no print before it, such as a missing tank, or a print that
// waits for an answer at the printer.
func states() connectorapi.StateSet {
	read := []connectorapi.Capability{VerbSendStateInfo, connectorapi.VerbSendInfo, connectorapi.VerbSendFileInfo}

	return connectorapi.StateSet{
		States: []connectorapi.DeviceState{
			{Name: stateIdle, DisplayName: "Idle", Accepts: read},
			{Name: statePrinting, DisplayName: "Printing", Accepts: read},
			{Name: statePaused, DisplayName: "Paused", Accepts: read},
			{Name: stateFinished, DisplayName: "Finished, clear the platform", Accepts: read},
			{Name: stateStopped, DisplayName: "Stopped", Accepts: read},
			{Name: stateAttention, DisplayName: "Needs attention", Accepts: read},
		},
		Transitions: []connectorapi.Transition{
			{From: stateIdle, To: statePrinting},
			{From: stateIdle, To: stateAttention},
			{From: statePrinting, To: statePaused},
			{From: statePrinting, To: stateFinished},
			{From: statePrinting, To: stateStopped},
			{From: statePrinting, To: stateIdle},
			{From: statePrinting, To: stateAttention},
			{From: statePaused, To: statePrinting},
			{From: statePaused, To: stateStopped},
			{From: statePaused, To: stateFinished},
			{From: statePaused, To: stateIdle},
			{From: statePaused, To: stateAttention},
			{From: stateFinished, To: stateIdle},
			{From: stateFinished, To: statePrinting},
			{From: stateStopped, To: stateIdle},
			{From: stateStopped, To: statePrinting},
			{From: stateAttention, To: stateIdle},
			{From: stateAttention, To: statePrinting},
			{From: stateAttention, To: statePaused},
			{From: stateAttention, To: stateFinished},
			{From: stateAttention, To: stateStopped},
		},
	}
}
