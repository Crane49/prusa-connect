---
title: "ADR-20261220-yqp: An ended print that has no name takes the name it is given later"
description: "A printer_job row that ended with no path and no name takes both from a later write, so a printer that names a print only once it is over still names its row; every other column of an ended row stays frozen."
date: 2026-12-20
status: proposed
supersedes: []
amends: []
tags:
  - adr
  - devices
---
# ADR-20261220-yqp: An ended print that has no name takes the name it is given later

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Builds on [ADR-20261220-372](20261220-372-a-formlabs-print-s-picture-reaches-the-page-through-a-read.md)

A row of `printer_job` is frozen at the write that ends it. The upsert in
`internal/platform/devicestore/printerjob.go` writes every column only while
`ended` is null, so a restored or stale state tree never reopens a finished
print. A Form Studio 1 on firmware 1.1.1 tells the Formlabs Web API about a
print only once it is over. That was read on 2026-12-20: during a print, the
printer answer held `current_print_run: null` and no run list held the run.
So the Formlabs driver can name such a print, and point it at its picture,
only after its row has ended. Under the freeze the name never reaches the row.

## rules

1. An ended row whose `path` and `display_name` are both empty takes both
   from a later write of the same print. Every other column of an ended row,
   and `ended` itself, stays as the end left it.
2. A row with a path or a name keeps it. The exception fills what is empty
   and never replaces a value, so no stale tree can move a named print.
3. The Formlabs driver keeps a print's own id after its end. It names the
   ended print from the one run the Web API lists as ended within 15 minutes
   of the print's end, and from no run when two match. It reads the run list
   for that only while the ended print is still on the printer, between the
   end and the platform being cleared.
4. The name goes on `/job/display` and the run on `/job/path` as
   `dashboard/<run id>`, as ADR-20261220-372 rule 4 has it for a print named
   while it ran.

## enforcement

`TestAnUnnamedPrintTakesItsNameAfterItsEnd` in
`internal/platform/devicestore/printerjob_test.go` holds rules 1 and 2 on
both engines: the name arrives, the state, progress, outcome and end stay,
and a second name does not replace the first.
`TestAFinishedPrintIsNotReopenedByALaterWrite` beside it still holds the
freeze for a named print. `TestAPrintTheDashboardNamesAfterItsEndTakesThatName`,
`TestTwoRunsEndingTogetherNameNeither` and
`TestASessionNamesAnEndedPrintFromTheRunList` in
`drivers/formlabs/pictures_internal_test.go` hold rules 3 and 4.

## rejected

| option | why not |
|---|---|
| hold the print open until the Dashboard lists its run | the host reads the end from the machine's state, and a printer that says it finished would be shown as still printing |
| give the print the run's id after its end | the row is filed under the print's own id, so a new id is a second row |
| name a print from the run that started nearest it | a print found running after a restart has no start this driver saw, and the end is seen either way |
| the Formlabs website's own API for the running print | undocumented, signed in with a person's website login, and free to change without notice |
