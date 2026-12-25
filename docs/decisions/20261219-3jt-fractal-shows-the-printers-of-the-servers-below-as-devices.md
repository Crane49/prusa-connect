---
title: "ADR-20261219-3jt: Fractal shows the printers of the servers below as devices of this one"
description: "The Fractal module announces every printer node below this server as a device, through the seam of ADR-20261219-5m2. It always keeps the printer interfaces in its shadow, never exports a printer it announced, and leaves control to the server that holds the printer. New Prusa interfaces carry the name, the presence, the control switch, the job history and the storages."
date: 2026-12-19
status: proposed
supersedes: []
amends: [ADR-20261113-6t7]
tags:
  - adr
  - federation
  - fractal
---
# ADR-20261219-3jt: Fractal shows the printers of the servers below as devices of this one

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261113-6t7](20261113-6t7-every-printer-of-a-server-is-a-fractal-node-of-its-own.md) rule 1 | Uses [ADR-20261219-5m2](20261219-5m2-a-link-module-may-be-a-source-of-devices.md) | Follows [ADR-20261023-7r3](20261023-7r3-fractal-files-are-shared-folders-fetched-over-https.md) rule 11

A person on the server `hq` wants to see and use the printers of `brno` and
of `zabovresky` below it. Each printer of a server is a Fractal node of its
own under ADR-20261113-6t7, so `hq` already receives their state in its
shadow. The shadow is the copy of the state of the nodes below that a server
keeps. This record says how the Fractal module turns those nodes into devices
of `hq` through ADR-20261219-5m2. It also says what the servers below publish,
so that such a device works like a local printer.

## rules

### the printers the module announces

1. The module announces every printer node in its descendant shadow that is
   at least two levels below `here`. A printer node is a node whose
   `Device1.type` is `printer`. The key is the node path, and `here` is the
   module's own node path. A node directly below `here` is a server below or
   one of this server's own printers, so the module never announces it,
   whatever its `Device1` says.
2. The module never exports upward a device it announced itself. A device
   whose driver is this module's own instance has no node of its own under
   ADR-20261113-6t7 rule 1. The printer already has a node below, and a
   second node would show it twice above.
3. A printer whose `Device1` is `STALE`, or whose `Presence1.connected` is
   false, keeps its session. The module reports it as not connected, so this
   server shows it as not reporting, since `Presence1.lastSeen` or else the
   time of its last report. An interface that stays `STALE` while `Device1`
   reports is one the printer no longer has, such as the slots of a detached
   multi-material unit. The module reads neither the state nor the verbs of
   such an interface. The server that holds a printer keeps the printer's
   node while the printer is away, with `Presence1.connected` false and
   `Presence1.lastSeen` the time it went away, and its methods refused.
4. When the link to the child that leads to a printer is lost, the module
   withdraws the printer with the reason `lost`. When that child is revoked,
   or when the node leaves the shadow under rule 15, it withdraws it with
   `gone`. A printer withdrawn as
   `lost` before is withdrawn as `gone` too. Every withdrawal carries
   `here`.

### the shadow

5. A server that runs the module keeps the printer interfaces of every node
   below it in its descendant shadow. It does so whatever `shadow.patterns`
   selects besides, as ADR-20261023-7r3 rule 11 does for `ContentStore1`. The
   interfaces are `Device1`, `Printer1`, `FDMPrinter1`, `FDMPrinterHead1`,
   `FilamentSlot1`, `PrintJob1`, `FDMPrintJob1`, `UpgradableDevice1` and the
   interfaces of rule 12. The default of `shadow.patterns` does not change.

### control from above

6. A call from above runs on the server that holds the printer as
   `node:<the server directly above it>`, under ADR-20261113-6t7 rule 15.
   That server alone decides whether the call runs.
7. A server between the two checks nothing. It passes the call down as
   Fractal routes it. A person who may operate the printer on `hq` reaches
   it whenever `zabovresky` allows control to `brno`.
8. Each printer has a switch on the server that holds it: allow control from
   the servers above. It is off by default. On, it grants `operator` on the
   device to `node:<parent>`, and `viewer` on the storage kind, so a file
   can be printed. Off removes the operator grant. It removes the storage
   grant only when no printer lets the node in. The grants API rules decide
   both grants. Turning the switch on takes the right to confer both.
   Turning it off leaves the storage grant to a caller who may not withdraw
   it, so a grant written directly by someone the caller does not outrank
   stays.
9. The server that holds the printer publishes the state of the switch in
   `RemoteControl1.allowed`. It reads the value from its own grants again at
   each resync, so a change shows within one resync interval. The core sends
   no event for a grant change. When the core does not answer, the value
   stays as it was. A server above greys out the actions of a printer whose
   value is false, and says why. While the value is false, the server that
   holds the printer publishes no listing of the printer's storages.
10. A rename on a server above writes `DeviceName1.name`. The server that
    holds the printer applies it to its own device record, and it needs the
    same permission as any other call. A DES has no answer, so a rename or a
    change of any property waits up to 10 seconds for the shadow to hold the
    requested value. When it does not, the server above reports the change as
    refused.
11. A print on a printer below uses a file from a shared folder, through a
    fractal URL. The module shares no file on its own for a print.

### the vocabulary

12. The new Prusa interfaces are in `sdk/fractal/prusa`. Each one is exposed
    upward.

    | interface | members | instances |
    |---|---|---|
    | `DeviceName1` | `name` string, read and write, may be null | 0 or 1 |
    | `Presence1` | `connected` bool; `lastSeen` int, Unix ms, may be null | 0 or 1 |
    | `RemoteControl1` | `allowed` bool | 0 or 1 |
    | `PrintHistory1` | method `List(after)` returns a page of finished jobs | 0 or 1 |
    | `PrintFile1` | `path`, `displayName` string; `size` int, bytes; each may be null | 0 or 1 |
    | `PrintOutcome1` | `outcome` `HistoryOutcome`, null while a print runs | 0 or 1 |
    | `PrinterStorage1` | `rootHash` string or null; `mediaPresent`, `removable` bool; `free` int or null; method `List(identity)` | one per storage |

    A page of `PrintHistory1.List` is JSON text. The `description` of the
    method in its definition file gives its format. The `state` of a print is
    a `PrinterState`, and its `outcome` a `HistoryOutcome`: `FINISHED`,
    `FAILED` or `CANCELLED`. `PrintFile1` names the file of the current
    or last print, which `PrintJob1` does not carry. `PrintOutcome1` says how
    the last print ended. A server above reads it before `Printer1.state`
    says the print is over. A `PrinterStorage1` instance is named as its
    storage. `PrinterStorage1.List` returns a listing in the format of
    `ContentStore1.List`. The identity of a file in it names no
    bytes, under rule 14. A printer reports no capacity, so the interface has
    none. The issues and the cameras of a printer get an interface when a
    server publishes them, not before.
13. Each new interface follows these rules:
    - an interface has one concern, and a node may have any number of
      instances of it
    - an interface fixes the name and the type of each property
    - a value that is not known is null
    - an extension is a new interface. `Printer1`, `Device1` and the base
      enumerations never change
    - a state is a property and never a method
    - an existing interface is used where it fits
    - nothing travels outside the vocabulary, so there is no second channel
      between two servers
14. The firmware version is `UpgradableDevice1.firmwareVersion`. The files on
    the printer are `PrinterStorage1` on the printer node, for a listing and
    for a print of a file that is already there. A server above neither
    uploads nor deletes there. A printer gives no digest of its files. The
    identity of a file there is the SHA-256 of the storage name, the path, the
    size and the time of change. It names no bytes, and no server fetches the
    file by it. A storage of a printer is therefore never `ContentStore1`.
    Every server reads `ContentStore1` as a shared folder whose files it can
    fetch (ADR-20261023-7r3 rules 20 and 22).

### a node that leaves the tree

15. A server that revokes a node below, or whose printer leaves it for good
    because a person retired or deleted it, removes the node from its shadow.
    It sends a LOS with `removed` true upward. Every server on the way removes
    the node, and every node under it, from its own shadow, and forwards the
    LOS. It checks nothing more than for any LOS. A server that does not know
    `removed` reads the LOS as a loss and still forwards it unchanged.
    A LOS is lost while a link is down, so a server keeps the last 4096 LOS
    with `removed` true that it sent or forwarded. It sends each again when
    it answers an RBR, so a server above forgets the node at the full resync
    after the link returns. It keeps them in its data directory, so a restart
    does not forget them. A server forgets a removal when the node connects
    or reports again. The link status of a server lists up to 4096 nodes below
    it, and a server above holds fewer printers from one module. A server
    that forgets an older removal logs the node at warn, as a server above
    that missed it keeps the node.

### the history

16. A server above reads `PrintHistory1.List` once per printer, to fill its
    own job history with the jobs that ended before the printer arrived. From
    then on it records jobs from the state, as it does for a local printer.
    The server that holds the printer answers `List` whether or not it allows
    control from above, as it publishes the state. The switch of rule 8
    gates commands and file listings, not what a printer has done.

## enforcement

| rule | gate | state |
|---|---|---|
| 1, 3, 4 | the remote printers suite of `make fractal-check`: `hq` lists the printers of two levels below with their paths | owed |
| 1 | `TestANodeDirectlyBelowIsNeverAnnounced` | exists |
| 3 | `TestALeftoverInterfaceKeepsThePrinterConnected`, `TestAPrinterThatIsAwayKeepsItsNode` | exists |
| 4 | `TestARevokedChildRetiresItsPrintersAfterALoss`, `TestARemovedPrinterIsRetiredAfterALoss` | exists |
| 9 | `TestRemoteControlIsWhatTheHostAnswersForTheNodeAbove`, `TestAGrantToTheServerAboveScansTheStoragesAgain` | exists |
| 14 | `TestTheStorageOfAPrinterIsPublished`, `TestTheFilesOfAPrinterReachTheServerAbove`, `TestTheStoresListNoStorageOfAPrinter` | exists |
| 10 | `TestAChangeTheServerBelowRefusesIsReported` | exists |
| 15 | `TestARemovedNodeLeavesEveryShadowAbove`, `TestAPrinterThatLeftLeavesTheTree`, `TestARemovedPrinterLeavesTheTree` | exists |
| 15 | `TestARemovalWhileTheLinkWasDownReachesTheTop`, `TestANodeThatRejoinedIsNotRemovedAgain` | exists |
| 15 | `TestANodeSendsAgainEveryRemovalOfALongOutage`, `TestARemovalPastTheBoundIsForgottenWithAWarning` | exists |
| 2 | a bridge case that a device of this module's instance gets no node | owed |
| 5 | a config case that the printer interfaces are selected with empty `shadow.patterns` | owed |
| 7, 8, 9 | the remote printers suite: switch off greys the actions on `hq`, switch on lets a pause through | owed |
| 12, 13 | `TestPrusaFilesMatchTheSpecification`, with the specification that carries the new interfaces | owed |

## rejected

| option | why not |
|---|---|
| each server between checks a call against its own grants | a person would need a grant on every level, and the server that holds the printer decides anyway |
| the switch is on by default | a server would hand control of its printers to every server above it without a person deciding |
| a printer away from its server reads `BLOCKED` above | `BLOCKED` is a state of a printer that is there. A person reads it as a fault to fix |
| a private message between two Prusa servers for name and history | it is a second vocabulary beside the interfaces, which every other Fractal node could not read |
| `DeviceIssues1` and `Camera1` now | an interface cannot change once published, and no server publishes or reads them yet |
| a server above retires a printer that stayed `STALE` for some days | a printer switched off for a holiday would lose its id and its history on every server above |
| leave the printer interfaces to `shadow.patterns` | the list of printers would be empty on a server with default settings |
| a share made on its own for each print | it would publish a file a person did not choose to share |
| a storage of a printer as `ContentStore1` | every server above, an older one too, lists it as a shared folder, and a print from it fails |

## open items

- The Fractal specification does not yet define the interfaces of rule 12.
  Until it does, the specification test compares against a local copy that
  carries them.
- The Fractal specification does not yet define `LOS.removed` of rule 15.
  The author of Fractal is to review it. Three questions are open: the name
  of the field, whether a new message type fits better, and whether a node
  should check anything before it removes a subtree. A fourth is whether the
  answer to an RBR should carry the removals again.
- A server that was not running when a node below was removed receives the
  LOS again at the full resync once it runs. Its module restarted, though, and
  does not know what it announced before, so such a printer stays not
  reporting there.
- A DES has no answer in the protocol. A change of a property waits for the
  value in the shadow, so a refusal shows only after 10 seconds, and a slow
  printer can look like a refusal.
- The memory budget of a module is 128 MiB. The cost of hundreds of
  announced printers is not measured yet.
