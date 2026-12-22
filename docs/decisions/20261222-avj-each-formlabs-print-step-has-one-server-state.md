---
title: "ADR-20261222-avj: Each Formlabs print step has one server state"
description: "Each status word of PreFormServer and each run state of the Formlabs Web API maps to one server state, and a printer with a clear platform is IDLE."
date: 2026-12-22
status: proposed
supersedes: []
amends: [ADR-20261218-ttd]
tags:
  - adr
  - devices
---
# ADR-20261222-avj: Each Formlabs print step has one server state

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261218-ttd](20261218-ttd-a-formlabs-printer-is-read-through-preformserver-by-a.md)

The driver reported PreFormServer's "Ready" as `READY`. On this server `READY`
is a printer a person has marked for its next print, and the dashboard counts
it under Done, collect prints. So a Form Studio 1 with a clear platform asked
for a print to be collected, while the Formlabs Dashboard said Idle.

The Web API reference lists thirteen run states. Formlabs' own Idle means only
that no print runs, so it cannot say whether parts are still on the platform.
PreFormServer can: it says "Not ready" until the platform is cleared.

## rules

1. "Ready" is `IDLE`. The driver never reports `READY`.
2. "Not ready" after a print is `FINISHED`, or `STOPPED` when the Web API says
   the run was aborted, until PreFormServer says "Ready".
3. Formlabs' own Idle never clears a print from the platform.
4. The run states `PREPRINT`, `PREHEAT`, `PRECOAT`, `PRINTING`, `POSTCOAT` and
   `ABORTING` are `PRINTING`. `PAUSING` and `PAUSED` are `PAUSED`.
5. `WAITING_FOR_RESOLUTION` is `ATTENTION`, and the print stays open, also when
   PreFormServer says "Not ready".
6. A status word the driver does not know, with no time left on a print, is
   read by `ready_to_print_now`: true is `IDLE`.

## enforcement

| rule | gate |
|---|---|
| 1, 2 | `TestAPrintGoesFromPrintingToCollectedToIdle` in `drivers/formlabs/steps_internal_test.go` |
| 3 | none. The driver does not read the Dashboard's printer status into `/state` |
| 4 | `TestEveryRunStepReadsAsOneState` |
| 5 | `TestEveryRunStepReadsAsOneState` and `TestAPrintWaitingForAnAnswerStaysOpen` |
| 6 | `TestAnUnknownWordOnAReadyPrinterIsIdle` |

## rejected

| option | why not |
|---|---|
| count `READY` under Idle on the dashboard | a Prusa printer in `READY` is one a person marked, and its count is upstream's choice |
| `BUSY` for the steps before the first layer | the host closes a print on `BUSY` |
| take Idle from the Formlabs Dashboard | it says Idle while parts are still on the platform |
