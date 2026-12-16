---
title: "ADR-20261123-t4r: A caller may wait for a command to end"
description: "A caller of the command routes or of device.command_until_end may be answered when the printer reports that a command ended, within a bounded wait, and a wait that runs out is a distinct answer that says the command may still be running."
date: 2026-11-23
status: proposed
supersedes: []
amends: []
tags:
  - adr
  - sdk
  - api
---
# ADR-20261123-t4r: A caller may wait for a command to end

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md)

A Buddy printer answers a G-code command twice. ACCEPTED says it took the
command, and FINISHED or FAILED says how it ended once every line has run.
The xBuddy driver answered its caller at ACCEPTED and dropped the second
event. A caller that moves an axis and then acts on the machine could not
learn that the move had ended, and a FAILED after ACCEPTED reached nobody.
Only the driver hears that event, so no caller above it can wait for it.

## rules

1. A session that can answer a command at its end implements
   `connectorapi.AwaitsCommandEnd`. `DoUntilEnd` is `Do`, answered by the
   event that ends the command, for at most the wait it is given, counted
   from the moment the device took the command.
2. An end the device reports as a success is a result with `OK`. An end it
   reports as a failure is the error `Do` gives for a failure. A refusal is
   the result `Do` gives for a refusal.
3. A wait that runs out, a connection that ends while the command runs, and
   a driver that stops watching are one answer: `OK` with `Running` set. The
   device may still carry the command out, so a caller does not send it
   again. It reads the device's state.
4. A command the device answers once, at its end, is answered as `Do`
   answers it.
5. The host refuses a caller who asks for the end on a session that does not
   implement `connectorapi.AwaitsCommandEnd`, with
   `core.printer/COMMAND_END_NOT_REPORTED`, after the validation and before
   anything is sent.
6. Over HTTP the caller asks with `await_end_ms`, at most 60000, on
   `send-device-command` and on `send-printer-gcode`. The answer carries
   `running`. A G-code run that waits stops at a line that is still running,
   and reports it as `running`.
7. A module asks with `device.command_until_end` and `wait_ms`, at most
   `deviceapi.MaxWaitMS`. A failure is `deviceapi.ErrCommandFailed`, and a
   driver that cannot say is `deviceapi.ErrEndNotReported`.
8. A host serves `device.command_until_end` only when its fleet implements
   `deviceapi.CommandEnder`. A module learns whether its host waits from
   `deviceapi.ErrNotServed`, or requires `core-device.command_until_end`.
9. The host cuts the wait to what the caller's deadline leaves, less one
   second, so the answer that the command is still running reaches the
   caller first.
10. The record of a command answered with `Running` is `succeeded` with
    `outcome_unknown` set.
11. The xBuddy driver bounds the wait by its command deadline as well. The
    pump stops holding the queue for a command at that deadline, and then
    nothing watches for its end.

## enforcement

`internal/connector/xbuddy/gcodeend_test.go` holds the xBuddy driver to
rules 1 to 4. `internal/printer/capability/commandend_test.go` holds rule 5.
`internal/app/commandend_test.go` holds rules 7, 9 and the refusal codes.
`TestALineStillRunningStopsASequenceThatWaitsForEachEnd` and
`TestAWaitOverTheLongestIsRefused` in `internal/transport/http/httpapi` hold
rule 6. `sdk/deviceapi/commandend_test.go` holds rules 7 and 8.

## rejected

| option | why not |
|---|---|
| answer every G-code command at its end | a caller that reads progress from the state would wait for each line. The wait is the caller's choice |
| a field on `device.command` | a host older than the field ignores it and answers at ACCEPTED, so a module could not tell the two answers apart |
| a method on `deviceapi.Fleet` | every fleet a module or a test wrote would stop compiling |
| an error when the wait runs out | the device took the command. A caller that retries an error runs the command twice |
| an unbounded wait | the driver stops watching at its command deadline, so a longer wait would watch for an end nothing reports |
