---
title: "ADR-20261221-3kt: A Formlabs print is matched to its run by the end the printer predicted too"
description: "An ended Formlabs print without a name takes the run that ended within 15 minutes of the end the driver saw, or of the end the printer last predicted while it printed."
date: 2026-12-21
status: proposed
supersedes: []
amends: [ADR-20261220-yqp]
tags:
  - adr
  - devices
---
# ADR-20261221-3kt: A Formlabs print is matched to its run by the end the printer predicted too

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261220-yqp](20261220-yqp-an-ended-print-that-has-no-name-takes-the-name-it-is-given.md)

ADR-20261220-yqp rule 3 names an ended Form Studio 1 print from the one run
the Web API lists as ended within 15 minutes of the end the driver saw. The
driver sees the end when PreFormServer stops saying Printing. On 2026-12-20 a
print's row ended 18 minutes after the Web API's end of its run, so the print
kept no name and no picture. On 2026-12-21 another row ended four hours after
its run.

While a print runs, PreFormServer gives the time left, so each reading
predicts the end. The last prediction is made minutes before the end, and it
does not move when PreFormServer goes on saying Printing.

## rules

1. A print keeps the end its last reading with time left predicted.
2. An ended print without a name may take a run that ended within 15 minutes
   of the end the driver saw, or within 15 minutes of that predicted end.
   Rule 3 of ADR-20261220-yqp is otherwise unchanged: two runs that match name
   the print with neither.

## enforcement

`TestAPrintSeenEndingLateIsNamedByItsPredictedEnd` in
`drivers/formlabs/pictures_internal_test.go` holds both rules: a print seen
ending 40 minutes late is named from its run. `TestARunFarFromBothEndsDoesNotNameThePrint`
beside it holds that a run far from both ends names nothing.

## rejected

| option | why not |
|---|---|
| a wider window around the end the driver saw | a print seen ending hours late needs hours of window, and that takes an earlier run on a day of short prints |
| match on the time the run started | a print found running after a restart has no start this driver saw |
