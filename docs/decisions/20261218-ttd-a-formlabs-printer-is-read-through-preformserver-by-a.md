---
title: "ADR-20261218-ttd: a Formlabs printer is read through PreFormServer by a driver this fork composes"
description: "A Formlabs resin printer joins the fleet through a driver module under drivers/, which reads Formlabs' Local API and, when configured, its Dashboard Web API, and which the Windows build composes into the server."
date: 2026-12-18
status: proposed
supersedes: []
amends: []
tags:
  - adr
  - devices
  - windows
---
# ADR-20261218-ttd: a Formlabs printer is read through PreFormServer by a driver this fork composes

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Builds on [ADR-20260901-7t4](20260901-7t4-build-time-adapter-composition.md), [ADR-20260831-nbj](20260831-nbj-a-module-declares-a-device-kind-and-the-host-places-it.md), [ADR-20261125-jqp](20261125-jqp-prusa-connect-runs-as-a-windows-service-that-an-installer.md)

A Formlabs printer speaks no protocol that a third party may use. Formlabs
publishes two services instead. PreFormServer, the Local API, runs on a
computer on the printer's network and reports each printer's status, the time
left on a print, the tank and the cartridges. The Dashboard Web API is a cloud
service that also names the print and counts its layers. A Form Studio 1 was
read through PreFormServer 3.66 for one whole print on 2026-12-18, and the
driver is written against that transcript.

## rules

1. A driver for another maker's printer lives under `drivers/<name>/`, as a Go
   module of its own that imports the sdk and the standard library and nothing
   else. The core does not import it.
2. `deploy/windows/build.yaml` names every such driver, and the Windows
   workflows build the server from it with `deploy/windows/build-exe.ps1`.
   The script fails a build whose binary does not carry each named module.
3. The Formlabs driver is an outbound dialect. Its endpoint address is a
   PreFormServer, and the endpoint option `printer` names a printer when the
   server lists more than one.
4. The driver ignores every printer PreFormServer lists with the connection
   type `VIRTUAL`. PreFormServer always lists fourteen of them.
5. The driver reports the server's own `/state` words. Formlabs' own status
   text is kept at `/formlabs/status` and is never matched beyond the three
   words a Form Studio 1 was seen to report: Ready, Printing and Not ready.
6. "Not ready" after a print is `FINISHED`, with the outcome `finished`, until
   the printer reports Ready. "Not ready" with no print before it is
   `ATTENTION`.
7. A print the Dashboard names takes the Dashboard's print id. A print it does
   not name within two Dashboard intervals takes an id derived from the
   printer and the predicted finish time, rounded to ten minutes.
8. A print the Dashboard reports as `ERROR` ends with the outcome `unknown`,
   not `failed`. A Form Studio 1 has reported a print it finished as failed.
9. A missed answer changes nothing in the state tree. After a minute without
   one the session ends, and the host shows the printer offline.
10. Everything Formlabs reports that the shared state paths have no word for
    is written under `/formlabs/`.
11. The driver sends the printer no command. It declares only the status read.
12. The driver ships a capability profile for the Form Studio 1, from firmware
    1.0.0, as a file through `connectorapi.ShipsProfiles`. The host loads it
    with `profile.Load`, the loader and checks of its own file, and a file it
    refuses stops the connector from mounting.

## enforcement

| rule | gate |
|---|---|
| 1 | `drivers/formlabs/go.mod`, which requires only the sdk |
| 2 | `deploy/windows/build-exe.ps1`, which fails a binary that `go version -m` does not show carrying each module |
| 3, 4 | `TestFindingThePrinter` in `drivers/formlabs/formlabs_test.go` |
| 5, 6 | `TestTheRecordedPrintReadsAsOnePrint` in `drivers/formlabs/replay_internal_test.go`, run against the recorded transcript |
| 7 | `TestADashboardNamesThePrint`, `TestAPrintWaitsForTheDashboardThenDerives` and `TestARestartMidPrintKeepsTheDerivedID` |
| 8 | `TestADashboardNamesThePrint` |
| 9 | `TestAPrinterGoneLongerThanTheGraceEndsTheSession` in `drivers/formlabs/session_internal_test.go` |
| 12 | `TestTheProfileFileCoversTheDeclaredModel`, and the profile file tests in `internal/app/connectors_test.go` |
| all | the published conformance suite, `TestContract` |

## rejected

| option | why not |
|---|---|
| the driver under `examples/adapters/` | an example is code to copy, and this driver ships in the installer |
| the driver in a repository of its own | the Windows build then names it by version, and every change needs a tag in two places |
| the Dashboard alone | it needs the printer online and an account, and it allows 1500 requests an hour per user |
| a `/state` of `UNKNOWN` while PreFormServer does not answer | the host closes a print on any state outside printing, paused and attention, so one missed answer would end it |
| an outcome of `failed` for a Dashboard error | a print the firmware wrongly reports as failed would raise an alarm |

## open items

- an id derived mid-print can differ from the first one when the estimate has
  drifted past a ten-minute boundary. The recorded print kept one id from 88 to
  35 minutes before its end and changed at 6 minutes
- PreFormServer has to be running for the printer to be seen, and the
  installer does not install it
