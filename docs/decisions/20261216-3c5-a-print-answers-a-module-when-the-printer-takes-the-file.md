---
title: "ADR-20261216-3c5: a print answers a module when the printer takes the file"
description: "A keep_both transfer is announced once, under its final name, when the printer takes it. A module that passes accept_within_ms is answered then, or is told the printer refused the file or did not answer in time."
date: 2026-12-16
status: proposed
supersedes: []
amends: [ADR-20261124-t6f, ADR-20261118-5q2]
tags:
  - adr
  - modules
---
# ADR-20261216-3c5: a print answers a module when the printer takes the file

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Builds on [ADR-20261124-t6f](20261124-t6f-a-module-lands-a-file-on-a-printer-without-printing-it.md), [ADR-20261118-5q2](20261118-5q2-a-module-adds-to-a-printer-s-file-menu-and-to-the-question.md)

A slicer that shows "Uploaded" must mean that the printer took the file. Until
now `device.print` and `device.send` answered when the transfer record opened,
so a refusal that came later was only logged. A `keep_both` send also asked the
printer whether a name was free. It took any failed question for a yes. A
printer that refused a name its listing did not show then failed the send. This
record fixes both.

## rules

1. A transfer is announced once. Announced means the `transfer.started` frame
   is published and the transfer is in the listings. Its destination is final
   from then on, and it keeps one record and one id however many names were
   tried.
2. A `keep_both` transfer is announced when the printer takes it: at the
   driver's first progress report, or when the send returns. A caller that
   waits for the whole send, such as the HTTP routes, is also given an
   announcement after 55 s under the name the transfer has. Every other
   transfer is announced when the record opens.
3. Until a `keep_both` transfer is announced, the machine reason `FILE_EXISTS`
   moves it to the next number the printer does not list, and the file is
   offered again. It moves at most ten times, because ten unanswered questions
   of 5 s fit in the 55 s a caller waits. It never moves to a number it
   already tried, and never after a stop. A request body moves only while the
   driver has not opened it. The refusal is read by the fault code and the
   machine reason, because a driver in a module process loses the error a
   fault wrapped. When the renames run out the record settles failed once and
   the caller gets `FILE_NAME_TAKEN`.
4. The question about a name runs for at most 5 s, and the first question the
   printer leaves unanswered ends the asking and offers that name. The printer
   decides when the file is sent. A caller answered at the open cannot be
   renamed later, so its questions have no such limit and an unanswered one
   counts as nothing there.
5. `device.print` and `device.send` take `accept_within_ms`, from 1 to 120000.
   It needs a storage. Without it the call answers when the record opens and
   its transfer is never renamed, as before.
6. With it the call has three answers. The printer takes the file: the call
   answers with the transfer id and the final `path`. The printer refuses the
   file: `ErrPrintRefused`, or `ErrNameTaken` for a held name that `keep_both`
   did not ask to keep. The printer has not answered by the bound, or its
   connection ended first: `ErrBusy`.
7. At the bound the core stops the transfer, so nothing prints, and the record
   settles cancelled with its started frame just before. The bound runs from
   the call and covers the steps before the record opens. A printer that is
   slow to answer the question about a name cannot hold the call past it. A
   module whose connection ends before the acceptance stops the transfer the
   same way. An acceptance that arrived first wins: the two are
   decided under one lock, so a module is never told both. A source file the
   module asked to delete is deleted as after any stop.
8. An older core ignores `accept_within_ms` and answers when the record opens,
   so a module that passes it is safe on a core that does not know it: nothing
   prints twice.
9. The two PrusaSlicer connectors pass the time they have left of 55 s, never
   less than 10 s.
10. A call that waits always ends with an answer. A person may stop the
    transfer before the printer took it. The call then fails with the fault a
    stopped transfer has, and not with `ErrBusy`, which belongs to the bound.
    A transfer the bound stopped is answered `ErrBusy` whichever way the driver
    ended.
11. A file the printer already holds from this server opens no transfer, so
    there is nothing to accept and the bound does not apply. The call waits for
    the start command, which cannot be taken back, and it may outlast the
    time given.
12. A waiting call made for a person ends when that person's last open request
    to the module ends, as far as the server notices it. The core then stops a
    transfer the printer has not accepted, as it does for a dropped connection,
    and a transfer the printer accepted goes on. A call made without a person,
    as a node, or without `accept_within_ms` is not ended this way. Another
    open request of the same person to the same module keeps the call alive.

These rules amend rule 3 of ADR-20261124-t6f, which now holds for a call
without `accept_within_ms`, and rule 13 of ADR-20261118-5q2, which names how
the free number is found.

## enforcement

All tests are in `internal/app` unless a row names another package.

| rule | gate |
|---|---|
| 1, 2 | `TestAKeepBothSendMovesOnWhenThePrinterRefusesTheName` |
| 1, 2 | `TestAKeepBothTransferIsListedOnceThePrinterTookIt` |
| 2 | `TestAKeepBothTransferIsListedAtTheBound` |
| 3 | `TestAKeepBothSendSkipsANumberThePrinterRefused` |
| 3 | `TestAKeepBothSendGivesUpAfterTenRenames` |
| 3 | `TestAKeepBothSendFindsTheFifthCopyOnAPrinterThatListsNone` |
| 3 | `TestAKeepBothPrintStartsTheNameThePrinterTook` |
| 3 | `TestAStopBeforeThePrinterTookTheFileOffersNothingMore` |
| 3 | `TestABodyIsRenamedOnlyBeforeItIsOpened` |
| 3 | `TestARefusalFromADriverInAModuleIsReadByItsCode` |
| 4 | the printer that does not answer in `TestAKeepBothSendMovesOnWhenThePrinterRefusesTheName` |
| 5 | `TestTheTimeAModuleWaitsIsHeldToItsBounds` in `sdk/deviceapi` |
| 4, 5 | `TestAModuleAnsweredAtTheOpenKeepsItsName` |
| 4 | `TestAModuleAnsweredAtTheOpenWaitsForASlowNameCheck` |
| 5 | `TestAModuleThatDoesNotWaitIsAnsweredAtTheOpen` |
| 6 | `TestAWaitingModuleIsAnsweredWhenThePrinterTakesTheFile` |
| 6 | `TestAWaitingModuleGetsTheNumberThePrinterTook` |
| 6 | `TestAWaitingModuleIsToldTheRefusal` |
| 6, 7 | `TestAWaitingModuleIsBusyAtTheBound` |
| 6, 7 | `TestAnUnansweredOfferIsBusyForAWaitingModule` |
| 7 | `TestTheBoundCoversAnUnansweredNameCheck` |
| 7 | `TestAnAcceptanceAndTheBoundNeverBothWin` |
| 7 | `TestAWaitingModuleThatIsGoneBeforeTheAcceptanceStopsTheTransfer` |
| 7 | `TestAWaitingModuleHearsOfADriverThatReportsNothing` |
| 7 | `TestAWaitingModuleHearsOfAPanic` |
| 10 | `TestAStoppedWaitingSendIsAnswered` |
| 10 | `TestADriverThatFailsOnTheBoundStillGivesTheBoundsAnswer` |
| 11 | `TestAHeldCopyOpensNoTransferAndWaitsForTheStart` |
| 12 | `TestAWaitingCallEndsWithThePersonsLastRequest` in `resourcehost` |
| 12 | `TestATransferTheModuleWaitedForGoesOnWhenItsConnectionEnds` |
| 8 | `TestTheHostReadsAPrintAsItWasWritten` in `sdk/deviceapi`, where the field is optional on the wire |

## rejected

| option | why not |
|---|---|
| answer every module at the acceptance, with no field | a module that cannot wait would hold a call slot for as long as a printer takes, and simple-queue's route allows 10 s |
| rename inside 5 s for a module that does not wait too | a second bound and more states, and it still misses a refusal that takes 40 s |
| refuse the send when the name check fails | it refuses sends to free names, and an answered check can be wrong too |
| correct the connectors' README only | the defect stays |
| wait until the file has landed | a large file takes minutes, and a proxy may cut the request while the print starts |
