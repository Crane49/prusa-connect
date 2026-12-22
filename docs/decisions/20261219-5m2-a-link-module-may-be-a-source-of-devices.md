---
title: "ADR-20261219-5m2: a link module may be a source of devices"
description: "A link module announces and withdraws printers over the driver wire, and the host opens a session for each one through the driver contract. Such a printer is an ordinary device of this server with no endpoint, no owner and a source that names where it comes from."
date: 2026-12-19
status: proposed
supersedes: []
amends: [ADR-20261123-sat]
tags:
  - adr
  - connector
  - module
  - federation
---
# ADR-20261219-5m2: a link module may be a source of devices

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261123-sat](20261123-sat-a-printer-driver-may-run-in-a-module-process-and-the-host.md) | Builds on [ADR-20260921-wkf](20260921-wkf-fractal-is-a-module-and-the-protocol-is-in-the-sdk.md) | Read with [ADR-20261219-3jt](20261219-3jt-fractal-shows-the-printers-of-the-servers-below-as-devices.md)

A server joined to other servers should show their printers in its own
printer list. Such a printer should work like a printer connected to this
server: on the dashboard, in the detail page, in the job history and in the
grants. A link module already knows these printers, because it keeps a copy of
the state of every server below. The core has no way to receive a printer from
a module. A module of kind `driver` can serve printers under ADR-20261123-sat,
but the host dials each one from an endpoint that a person declared. A link
knows its printers at run time, and they come and go as the servers below
change.

This record lets a link module announce printers to the host. The host then
reaches each one through the driver contract of ADR-20261123-sat, and the rest
of the core treats it as any other device. The Fractal side of it is
ADR-20261219-3jt.

## rules

### the seam

1. A module of kind `link` may be a source of devices. Its manifest declares
   this with a `devices` block that carries the baseline: the verbs any of its
   devices may accept, as JSON `connectorapi.Set`. The install records the
   block, and the host reads it from there, as ADR-20261123-sat rule 3 says
   of the `driver` block.
2. The module calls the host with `device.announce` for a device it has, and
   with `device.withdraw` for a device it no longer has. Both are in
   `sdk/driverwire`. A module names them in `require` with the `core-`
   prefix, as it names any host method.
3. `device.announce` carries the device's key and `here`. The key is the
   device's path in the link's tree, such as `hq/brno/zabovresky/<uuid>`.
   `here` is this server's own path in that tree, such as `hq`. The key is
   at least two segments below `here`: the server that holds the device,
   then the device. The host refuses a key whose first segment below `here`
   is `local` in any case, because rule 15 gives that word to the printers
   connected here. The host answers, and then opens the session itself with
   `driver.connect`, naming the key as the endpoint address.
4. From the session on, the device crosses on the calls of ADR-20261123-sat
   rules 6 to 8. The host checks what the module sends as rule 10 there
   says, with the `devices` baseline as the ceiling.
5. A module holds at most `driverwire.MaxAnnounced` devices. The host refuses
   an announce over that limit, and a key longer than
   `driverwire.MaxPathBytes`.
6. No endpoint is declared for a device from a source, and a person never
   declares one. The endpoint API does not list it.

### identity and placement

7. The host mints the device id as it does for any printer. It binds the id
   to the unit id `<module instance ref>:<key below here>`, which is the key
   without `here` and the slash after it. On `hq` the printer
   `hq/brno/zabovresky/<uuid>` of the module `link:fractal` has the unit id
   `link:fractal:brno/zabovresky/<uuid>`. A server moved under another one
   keeps the ids of the printers below it, because the key below it does not
   change. The host refuses a printer connected here whose unit id starts
   with `link:`. A device of a module can then never take the unit id of such
   a printer, or of another module's device. What the module reports as the
   unit id is not used.
8. A key that moves is a new device. A printer moved to another server below
   has a new key, so it gets a new id, and the old id is withdrawn as rule 11
   says.
9. A device from a source is admitted without approval and has no owner. The
   host places it in the organization, as it places any device it
   registers. Who may observe or operate it on this server is decided by
   ordinary grants on the device.

### withdraw and the end of a module

10. `device.withdraw` carries a reason. `lost` means the module cannot reach
    the device now. The host closes the session, and the device departs. It is shown as not reporting,
    as a local printer whose connection ended.
11. `gone` means the device has left for good, for example because the
    server below was revoked or the printer was removed there. The host closes
    the session and retires the device with the reason `removed_at_source`. Its
    history stays readable under Retired printers. Its grants and cameras
    are removed, and its identity binding is released. The device stays in
    the organization. A `gone` for a key the module process did not announce
    retires the device bound under it too. A restarted module may withdraw a
    device it announced before the restart. `device.withdraw` carries `here`
    as the announce did, and the host then retires the device bound under
    exactly that key. A withdraw without `here` is matched on the end of the
    key, which an older module sends. An announce of the same key while the
    retirement runs waits for it, and the printer arrives as a new device.
12. A module process that exits ends every session it held, as
    ADR-20261123-sat rule 9 says. Its devices are shown as not reporting until the
    module serves again and announces them. A module switched off is the
    same case.
13. A module that is uninstalled retires every device it announced, as rule
    11 says. So does a module whose install no longer has a `devices` block.
    The host finds them by their identity bindings, so a device whose entry
    the host no longer keeps in memory is retired too.

### what a client sees

14. The device record carries `source` when the device came from a module.
    `source.module` is the module instance ref. `source.path` is the path of
    the server that holds the printer, relative to this server: the key
    without `here` and without its last segment. On `hq` the printer
    `hq/brno/zabovresky/<uuid>` has the path `["brno", "zabovresky"]`. A
    printer connected to this server has no `source`.
15. `GET /api/v1/devices` takes a `source` filter. `local` selects the
    printers with no source. A server path, such as `brno` or
    `brno/zabovresky`, selects the printers of that server and of every
    server below it, and the match ignores case. The filter runs inside the listing
    query, as every filter of that endpoint does. The `sort` parameter takes
    `source`, which orders by the path.
16. Retire on a device from a source whose session is open is refused with
    the fault `DEVICE_SOURCED`. The printer belongs to the server that holds
    it, and it is removed there. A device from a source whose session has
    ended may be retired by a person, with the reason `removed_by_operator`.
    A module that restarted does not know which keys it announced before, so
    a printer removed below in the meantime gets no `gone`. This server cannot
    tell that printer from one that is only switched off. The retirement
    reaches this server only: the server below keeps the printer, and an
    announce of its key arrives as a new device. Its grants stay, as for a
    printer of this server retired by a person. It counts among the retired
    devices of its link instance. Past `maxRetiredSourced` of rule 23 the
    oldest of them go with their prints and grants.

### rename

17. A session may have the optional part `connectorapi.Renamer`. A rename of
    a device whose session has it goes to the session, and the source decides
    whether it is allowed. The name the device then reports in its state at
    `/name` is the name the host shows, without control characters and cut
    to the length of a name typed here. A device from a source has no name of
    this server's own. A rename the session refuses with a fault answers that
    fault. A session that has ended answers `SESSION_ENDED`, a session with
    no rename part `CAPABILITY_NOT_SUPPORTED`, and any other failure
    `LINK_NOT_ANSWERING`.
18. `driver.rename` carries a rename across the wire, and
    `driverwire.Parts.Rename` says a session has the part.
19. A device from a source that reports no name is shown as its model and
    the last four characters of its serial, such as `MK4 …0000`. Without a
    serial the host uses the last four characters of the key's last segment.

### history

21. A session may have the optional part `connectorapi.HistorySource`. On
    every arrival of a device from a source the host reads its history page
    by page, newest first. It stops at the newest print this server holds of
    the device. It keeps every print that started after that one and
    ended before the arrival. It records every later print from the state,
    as for a printer connected here. The id of a kept print is a version 7
    UUID made from the device id, the print's id at the source and its
    start. So a second read writes the same rows, and a source cannot name a
    print of another device.
22. `driver.history` carries a page across the wire, and
    `driverwire.Parts.History` says a session has the part. A page carries at
    most `connectorapi.MaxHistoryPage` prints, and every print has an id and
    an end.

### bounds

23. A link module cannot make this server keep an unbounded number of
    records by announcing new keys. The bounds are constants in
    `internal/app`, per link instance:

    | constant | value | what happens past it |
    |---|---|---|
    | `maxSourcedDevices` | 2 × `MaxAnnounced`, 4000 | an announce of a new key is refused. Devices that are not retired count, whether live or not |
    | `newSourcedPerWindow` | `MaxAnnounced`, 2000 per hour | an announce of a new key is refused until the hour ends |
    | `maxRetiredSourced` | `MaxAnnounced`, 2000 | the oldest retired devices are removed, with their records, their prints and their grants |
    | `maxBackfilledPrints` | 1000 | one history read keeps no more prints |
    | `maxBackfilledPerInstance` | 100000 | the history reads keep no more prints until this server restarts |

    A key the host already holds is not a new key.

### the core and Fractal

20. The core imports nothing from `sdk/fractal`. It sees keys and paths as
    strings, and types from `sdk/driverwire` and `sdk/connectorapi`. Any link
    module may be a source, and the Fractal module stays optional.

## enforcement

| rule | gate | state |
|---|---|---|
| 2, 3, 10, 18 | `TestAnAnnouncedDeviceCrossesTheWire` in `sdk/driverwire` | exists |
| 5 | `TestAModuleCannotAnnounceOverTheLimits` and `TestAModuleCannotAnnounceMoreThanItsLimit` | exists |
| 7 | `TestAPrinterFromASourceHasAUnitIDNoLocalPrinterTakes`, `TestAServerMovedUnderAnotherKeepsItsRemotePrinters` | exists |
| 9, 14 | `TestAnAnnouncedPrinterArrivesWithNoOwnerInTheOrg` | exists |
| 10 | `TestALostPrinterDeparts` | exists |
| 3 | `TestAModuleCannotAnnounceOverTheLimits`, `TestAServerBelowCalledLocalIsRefused` | exists |
| 11 | `TestAGonePrinterIsRetiredAndItsGrantsRemoved`, `TestAGonePrinterOfARestartedModuleIsRetired` | exists |
| 11 | `TestAGoneWithHereRetiresOnlyThatKey` | exists |
| 11 | `TestAPrinterAnnouncedAgainRightAfterAGoneArrivesAsANewDevice` | exists |
| 12 | `TestAModuleExitLeavesItsPrintersDeparted` | exists |
| 13 | `TestAnUninstalledLinkRetiresItsPrinters`, `TestAnUninstallRetiresAPrinterWhoseEntryWasDropped` | exists |
| 15 | `TestTheListingFiltersAndOrdersBySource`, `TestTheSourceFilterTellsAPrinterFromASourceFromALocalOne` | exists |
| 16 | `TestAPrinterFromASourceIsNotRetiredByAPerson`, and `make error-codes-check` | exists |
| 16 | `TestAPrinterFromASourceThatDoesNotReportIsRetiredByAPerson` | exists |
| 17, 19 | `TestARenameOfAPrinterFromASourceGoesToItsServer`, `TestARefusedRenameOfAPrinterFromASourceIsAFault` | exists |
| 17 | `TestTheNameOfAPrinterFromASourceIsBounded` | exists |
| 21 | `TestAPrinterFromASourceBringsTheHistoryItDoesNotHold` | exists |
| 22 | `TestTheHistoryOfASessionCrossesTheWire`, `TestAHistoryPageOverTheLimitsIsRefused` in `sdk/driverwire` | exists |
| 23 | `TestALinkCannotAnnounceNewPrintersPastItsBounds`, `TestTheOldestRetiredPrintersOfALinkArePurged` | exists |
| 23 | `TestTheHistoryReadsOfALinkAreBounded` | exists |
| 20 | `internal/arch`: the core imports no package under `sdk/fractal` | exists |

## rejected

| option | why not |
|---|---|
| an endpoint per remote printer, declared by a person | hundreds of endpoints, and none follows a printer that moves or a server that is revoked |
| the core reads the Fractal shadow itself | the core would import Fractal, which ADR-20260921-wkf refuses |
| a new wire contract for remote devices | the driver contract already carries state, commands and files |
| a remote printer waits for approval on each server | the server below already admitted it, and a fleet of hundreds would need a click per printer |
| a remote printer stays on the list when its server is revoked | it can never report again, so it is the case retirement exists for |
| a person retires a printer from a source only after some time away | no wait tells a removed printer from one switched off, and a mistake costs only a new device id |
| the id is the node id of the printer | an id is minted here for every device, and a unit id already binds a machine to it |

## open items

- An announce can carry no per-device ceiling. The capability set a session
  reports is held to the module baseline, so no device has needed one.
