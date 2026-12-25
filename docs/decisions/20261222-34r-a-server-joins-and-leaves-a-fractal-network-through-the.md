---
title: "ADR-20261222-34r: a server joins and leaves a Fractal network through the links API"
description: "The core gets four operations on a link: accept, join, leave and access. Accept and join install the Fractal module when it is missing, write its settings, make the certificates and write the grants, so a person or a program connects two servers without a settings file."
date: 2026-12-22
status: proposed
supersedes: []
amends: [ADR-20261219-3jt, ADR-20261113-6t7]
tags:
  - adr
  - federation
  - fractal
  - links
---
# ADR-20261222-34r: a server joins and leaves a Fractal network through the links API

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Builds on [ADR-20260921-wkf](20260921-wkf-fractal-is-a-module-and-the-protocol-is-in-the-sdk.md), the links API and the module contract, and [ADR-20261020-tca](20261020-tca-a-fractal-node-keeps-a-shadow-of-the-nodes-above-it.md) rule 2, the core does not import the protocol | Amends [ADR-20261219-3jt](20261219-3jt-fractal-shows-the-printers-of-the-servers-below-as-devices.md) rule 8 and [ADR-20261113-6t7](20261113-6t7-every-printer-of-a-server-is-a-fractal-node-of-its-own.md) rule 22

An administrator with two servers wants one of them under the other. The
steps are an install of the Fractal module with a JSON settings file, ports,
certificates and grants written over REST. Nobody who runs one server alone
gets through that list.

The core now has one procedure for it, as operations of the links API. The
page of [ADR-20261222-ayn](20261222-ayn-the-fractal-page-shows-the-network-and-runs-the-wizard.md)
calls them, and so does a script or an AI assistant. The contract
`sdk/linkapi` stays as it is. The Fractal module keeps its revocations in a file
of their own, which rule 20 needs.

Two rules of other records change:

- ADR-20261219-3jt rule 8 has one switch for each printer, and the grants API
  decides both grants against the caller who turns it on. With rules 25 to 27,
  one choice turns the switch of many printers on. The core checks once that
  the person administers those printers. It writes and withdraws the grants
  later with its own authority. The switch of a single printer stays as it was.
- ADR-20261113-6t7 rule 22 lets a server with a printer join another one only
  after an operator deletes the data directory of the module. With rules 15
  and 20, `join` and `leave` delete it, except the files the recipe keeps. A
  join a person writes into the settings still needs the operator.

## rules

### the operations

1. The links API has four more operations on `/api/v1/links/{name}`:
   `POST .../accept`, `POST .../join`, `POST .../leave` and
   `POST .../access`. They answer for the link `fractal` whether or not the
   module is installed.
2. Each operation takes `dry_run`. A dry run makes every check of the real
   call, writes nothing and answers the same body. When the module is missing,
   that includes the checks of its install: the release, its checksums, its
   dependencies, its settings and the lock file.
3. Each operation needs what an install of a module needs: the admin role on
   the org and `configure_resource` on the kind `link`. The core checks the
   caller before the operation waits for another one. `accept` and `join` are
   refused while `core.modules_enabled` is `false`, as an install is. `leave`
   and `access` work then, because they start no module.
4. `accept` and `join` install the module when the server has none, with
   `approve` and `approve_listen`, from the release the server image ships. The
   image lists that release in `core.modules_local`. The install grants
   everything the module asks for, so a person has to see it before. A dry run
   that would install the module answers `procedure.install`: the module, its
   version, and the permissions, ports and storage it asks for. The shape is the
   one the plan of an install has.
5. An operation writes the settings through the resource store and restarts
   the module, as `put-resource` does. It never writes the operator's own
   configuration file. A link the operator declared there is refused with
   `LINK_DECLARED_IN_FILE`. The shipped `config.yaml` therefore declares none.
   `accept` and `join` are refused with `LINK_OTHER_EXISTS` while either file
   declares another instance of the kind `link`, on or off. A server is in one
   network, and the grants of rule 26 know one server above.
6. The answer is the link, as `get-link` answers it, with one more member,
   `procedure`. It names the step the link is at: `not_configured`,
   `joining`, `waiting_for_approval`, `connected`, `unreachable` or `refused`.
   `get-link` carries the same member, so a client polls one address.
   `procedure.refusal` sorts what the server above answered: `waiting`,
   `removed`, `collision`, `credential`, `unavailable` or `other`. A client says
   what to do from that and knows no number of the protocol.
   `procedure.tls` names the encryption the link has, as rule 19 lists it, and
   never a certificate file. While `parent_access` is `selected`,
   `procedure.devices` lists the selected printers the caller administers.
   `procedure.may_configure` says whether the caller has the rights of rule 3.

### what the core knows about the module

7. The core holds a recipe for the module `github.com/prusa3d/fractal-link`.
   The recipe is data: the settings the procedure writes, the files of the data
   directory it keeps, the ports a server below needs, and the codes of a
   refusal. The codes tell `waiting_for_approval` from `refused` and sort the
   refusals of rule 6. No other list of them exists outside the module. The core
   still imports nothing from `sdk/fractal`.
8. A test in `packages/fractal` reads the recipe and fails when a setting, a
   file, a port or a code in it is not the module's own.

### accept, on the server above

9. `accept` takes the address the servers below reach this server at, and
   whether a person approves each new server. On the first `accept`,
   `ask_first` is true when the request leaves it out. A later `accept` keeps
   every value the request leaves out.
10. `accept` writes the `accept`, `files` and `shadow` blocks and listens on
    every interface. The trust mode stays `tofu`, where the server trusts the
    key a new server presents first. The operator of a network that checks signed tokens
    writes the settings.
11. The answer lists the ports a server below must reach, each with its
    purpose, and whether this server runs in a container. A page shows the
    person the lines to publish them. The core does not test them from the
    outside.

### join, on the server below

12. `join` takes the address of the server above, the name of this server in
    the network, and `parent_access`.
13. A dry run of `join` connects to the address and answers one fault for
    each way that fails. The name does not resolve. The port refuses. The
    connection times out. The certificate does not cover the address. The
    other end is no Fractal server. Each fault has an entry in the error
    codes with what to do about it. After the join port, a dry run checks the
    ports `messages` and `files` of the server above, because a join needs all
    three. `LINK_PORT_UNREACHABLE` names the one that fails. This server
    learns the numbers of those two only after the join, so the dry run asks
    the ones `accept` opens unless the request sends `messages_port` or
    `files_port`. The real call checks only the join port, because a server
    above that shares no files can be joined.
14. `join` also writes a `files` block, because a print of a file shared from
    above needs one on the server with the printer.
15. A server that already has a place in a tree is refused with
    `LINK_HAS_PLACE`, and the fault names the place. The request is accepted
    with `replace_place`, and then rule 20 runs first.
16. A server with servers below it is refused with `LINK_HAS_SERVERS_BELOW`,
    with or without `replace_place`.

### encryption

17. Each server has a certificate authority for links, in `certs/link` beside
    the file `core.overlay` names. The folder of the configuration file can be
    read-only, as it is in the Kubernetes manifests. `accept` and `join` create
    the authority when it is missing and sign the certificate of this server
    with it. A dry run refuses with `LINK_FOLDER_NOT_WRITABLE` when this server
    cannot write the folder. No storage can be put on it. A backup holds the
    folder and a restore puts it back, because every server that joined trusts
    the key in it.
18. A dry run of `join` reads the authority the server above presents and
    answers its fingerprint. `join` takes that fingerprint and trusts the
    authority only when the two are the same.
19. `tls` in a request is `auto`, `files` with the paths of a certificate, a
    key and an authority, or `off`. `off` is refused unless the request also
    sets `accept_cleartext`. When the request leaves `tls` out, a link that
    accepts or joins keeps the encryption it has, and any other link gets
    `auto`. `accept` refuses a change of the encryption with
    `LINK_ENCRYPTION_IN_USE` while servers are below this one, because it would
    disconnect them.

### leave

20. `leave` removes the `join` block and clears the place of this server:
    it stops the module, deletes its data directory except the files the
    recipe keeps, and starts it. The key of this server is one of those
    files, so the server above still knows it. The list of the servers this one
    revoked is another, because this server may accept others again, and a
    revoked one must not come back then. The module keeps that list in
    `revocations.json`. An older release of the module writes a revocation only
    beside the admissions, which are deleted. The core therefore reads
    the file and looks for each server the link reports as revoked. When the
    file does not list one as revoked, or cannot be read, the operation is
    refused with `LINK_REVOCATIONS_NOT_KEPT`. The core reads the members
    `admissions`, `nodeId` and `revoked` of the file, and the test of rule 8
    holds them. `leave` also stops trusting the authority of the server above:
    it removes that file from `tls.ca_files`. The one that stays there is the
    authority of this server, which signs its own certificate.
21. The data directory of the module is the directory the core granted it
    under `module-data`. The procedure writes that path into the settings.
22. `leave` is refused with `LINK_HAS_SERVERS_BELOW` while this server has
    servers below it. A server that accepts others and holds data of the module
    is refused with `LINK_NOT_ANSWERING` while the link does not say which
    servers are below it. This holds for rules 16 and 19 too. One change of
    the encryption goes through all the same: the link has `tls` set to `files`,
    and this server cannot use those files. The module cannot start with them,
    so it never answers and the servers below cannot connect. Until its
    transport reports, the module answers an empty status. The core reads a
    status with no node id as no answer.
23. `leave` tells the server above nothing. An administrator there removes
    the server with `revoke`.

### what the server above may do

24. `parent_access` is `view`, `all` or `selected` with a list of devices.
    `view` writes no grant.
25. `all` and `selected` switch node control on for those printers. The core
    writes the same grants as `PUT /api/v1/devices/{device_id}/node-control`.
    It checks the rights of the person when they make the choice: they
    administer each printer `devices` names, and for `all` every printer
    connected to this server. An administrator who is blocked on one printer
    can select the others and cannot choose `all`. The core writes the
    grants and takes them back with its own authority, so the choice does not
    depend on what happens to that person later.
26. The core keeps the choice with the link. The name of the server above is
    known only after the join, so the core writes the grants when the link
    first connects. From then on the choice holds for that address and that
    name. When the link reports another address, another name or no server
    above, the core takes the grants back and forgets the choice. A person
    decides again with `access`. `leave` and a `join` of another server take the
    grants back too, also when the module or its `join` block is gone. The core
    then takes back every node control the server above has here, also one a
    person switched on for a single printer. A grant the core cannot take back
    stays in the record, and the core tries again. While the link does not
    answer, the grants and the choice stay.
27. Under `all`, the core switches node control on for every printer that
    registers later. A printer where a person switched it off stays off while
    the choice covers it.

### changes by others while an operation runs

28. An operation writes only over the settings it read. Another change of the
    link in the meantime stays, and the operation is refused with
    `LINK_CHANGED`. Right before its first write the operation asks the link
    once more which servers are below it, and rules 16, 19, 20 and 22 apply to
    that answer.
29. An operation that fails after its first write puts the settings of the
    link back and starts it again. The record of rule 26 is written last, and
    the file of each authority above is named after its fingerprint. A failed
    `join` therefore leaves the choice and the trust of the join before it.
    The core does not act on what the link reports until the operation ends,
    because the module can already run with the new address.

### a change of what the server above may do

30. `access` takes `parent_access` and `devices` as `join` does and replaces
    the choice of the join. The core takes back every node control of the server
    above that the new choice does not cover, also one a person switched on for
    a single printer. It switches the printers of the new choice on, at once
    when the link is connected and otherwise when it connects. A printer that
    `devices` names is switched on again when a person had switched it off.
    `all` names no printer, so one a person switched off under the choice before
    it stays off. After `view`, `all` covers every printer. The module restarts
    only when rule 35 removes a setting. A server that joins none is refused
    with `LINK_NOT_JOINED`.

### what the link read says about the module and a waiting server

31. The link read names the installed release of the module in
    `module_version`. It comes from the declaration, so a link that does not
    run has it too.
32. A server that waits for approval has `expires_at`, the time its request
    leaves the list. The module reports when the server last asked, as the
    `last_seen` of the node, so `sdk/linkapi` keeps its shape. The core adds
    `accept.pending_expires` of the link, or the default the recipe holds. The
    server below asks again by itself, and each time moves `expires_at`. A
    release of the module that does not report the time gives no `expires_at`.
33. The link read names the configuration file in `declared_in_file` when the
    operator declared the link there, so a page can say why rule 5 refuses
    every operation. Only a caller with the rights of rule 3 gets the path. The
    member is there for any type of module, because `config.yaml` once shipped a
    link of an older type.
34. Each node in the link read has `kind`, which is `server` or `printer`. A
    printer connected to this server is a node below it too. The core knows its
    own printers, and no id says which node is one, because a person may name a
    server with a UUID. Rules 16, 19 and 22 count the servers by the same
    function. The events `link.node.joined`, `link.node.lost` and
    `link.node.returned` carry `kind` as well. When the core cannot read its
    printers, `kind` is absent and rules 16, 19 and 22 refuse the operation.

### the settings a join decides

35. `join` and `access` own `command_principal`. With `self`, a command from
    above has the rights of the module, and no `parent_access` limits it. Both
    operations therefore remove a value other than `node`, which is the default
    of the module, also for `view`. A dry run names the setting in
    `procedure.resets`. A person who wants `self` writes it after the operation.

36. A server above that checks signed tokens needs one from this server. The
    procedure issues none and no request carries one, so the wizard does not
    ask for it. The person writes it to `join.credential` in the settings of
    the link, on the Extensions page. The fault of a refused credential says
    so. `join` keeps a token it finds there, also when the address is another
    one, because the core cannot know which server a token is for. A server the
    person joins by mistake then receives it. With `tls` set to `auto`, rule 18
    makes the person compare the fingerprint first. `leave` removes the token with the block.

### the approval of a server

37. `approve-link-node` takes `public_key`, the key the person compared. The
    core reads the status of the link and refuses with `LINK_REQUEST_CHANGED`
    when no node with this name has this key. `sdk/linkapi` keeps its call,
    which names the node only. A request replaced between the reading and that
    call is therefore not seen. A call without `public_key` checks no key.

## enforcement

| rule | gate | state |
|---|---|---|
| 1, 2, 6 | `TestALinkOperationOnADryRunWritesNothing` in `internal/app` | exists |
| 3, 6 | `TestTheLinkSaysWhoMayChangeIt` in `internal/app` | exists |
| 6, 24 | `TestTheLinkNamesTheSelectedPrinters` in `internal/app` | exists |
| 6, 19 | `TestTheLinkSaysHowItEncrypts` and `TestTheEncryptionIsReadFromWhatTheModuleDoes` in `internal/app` | exists |
| 2 | `TestADryRunMakesTheChecksOfTheInstall` in `internal/app` | exists |
| 3 | `TestALinkOperationNeedsTheRightsOfAnInstall` in `internal/app` | exists |
| 3 | `TestACallerWithoutRightsDoesNotWait` and `TestLeaveAndAccessWorkWithModulesOff` in `internal/app` | exists |
| 4 | `TestADryRunSaysWhatTheModuleAsksFor` in `internal/app` | exists |
| 5 | `TestALinkDeclaredInTheFileIsRefused` in `internal/app` | exists |
| 5 | `TestAnotherLinkStopsAcceptAndJoin` in `internal/app` | exists |
| 5 | `TestTheShippedConfigurationLeavesTheFractalLinkToItsPage` in `internal/app` | exists |
| 6, 7 | `TestTheStepSaysWhatThePersonCanDo` in `internal/app` | exists |
| 7 | `internal/arch/fractal_imports_test.go` | exists |
| 8 | `TestTheCoreRecipeNamesThisModule` in `packages/fractal` | exists |
| 7, 10, 14 | `TestTheModuleReadsTheSettingsOfTheCore` in `packages/fractal` | exists |
| 9, 19 | `TestARepeatedAcceptKeepsWhatItLeavesOut` and `TestARepeatedJoinKeepsWhatItLeavesOut` in `internal/app` | exists |
| 13 | `TestADryRunOfJoinNamesWhyTheAddressFails` in `internal/app` | exists |
| 13 | `TestADryRunOfJoinChecksEveryPort` and `TestTheProbeNamesThePortThatFails` in `internal/app` | exists |
| 15, 16, 22 | `TestAServerWithAPlaceIsRefused` in `internal/app` | exists |
| 17 | `TestTheLinkCertificatesAreBesideTheOverlay` in `internal/app` | exists |
| 17 | `TestTheLinkCertificatesAreOwnedWhereverTheOverlayIs` in `internal/app` | exists |
| 17 | `TestARestoreBringsBackTheLinkAuthority` in `internal/app` | exists |
| 18, 19 | `TestJoinTrustsOnlyTheFingerprintItWasGiven` in `internal/app` | exists |
| 20 | `TestLeaveKeepsTheKeyOfTheServer` and `TestALeaveKeepsTheRevocations` in `internal/app` | exists |
| 20 | `TestARevocationTheModuleDidNotKeepStopsALeave` in `internal/app` | exists |
| 20 | `TestARevocationOutlivesALeave` in `packages/fractal/natsbind` | exists |
| 16, 19, 22 | `TestALinkThatJustStartedIsNotChanged` in `internal/app` | exists |
| 19, 22 | `TestBrokenCertificateFilesCanBeReplaced` in `internal/app` | exists |
| 22, 26 | `TestEveryReportNamesTheNode` in `packages/fractal` | exists |
| 25 | `TestTheHostSetsNodeControlWithoutACaller` in `internal/authz` | exists |
| 25 | `TestAllNeedsEveryPrinter` in `internal/app` | exists |
| 25, 26 | `TestTheChoiceOutlivesTheRoleOfItsPerson` in `internal/app` | exists |
| 26 | `TestAnotherServerAboveGetsNoControl` in `internal/app` | exists |
| 26 | `TestALinkThatDoesNotAnswerKeepsItsGrants` in `internal/app` | exists |
| 26, 30 | `TestAGrantOfThePrinterSwitchEndsWithTheChoice` in `internal/app` | exists |
| 26 | `TestALeaveTakesControlBackWithoutAJoin` in `internal/app` | exists |
| 26 | `TestAGrantThatCannotBeTakenBackIsTriedAgain` in `internal/app` | exists |
| 26, 27 | `TestAPrinterAddedLaterGetsNodeControl` in `internal/app` | exists |
| 27, 30 | `TestAllKeepsAPrinterSwitchedOff` in `internal/app` | exists |
| 28 | `TestAJoinDoesNotActOnWhatItReadBeforeTheProbe` in `internal/app` | exists |
| 29 | `TestAFailedJoinStartsTheLinkAgain` and `TestAFailedInstallRecordsNoJoin` in `internal/app` | exists |
| 29 | `TestAFailedJoinKeepsTheChoiceBeforeIt` in `internal/app` | exists |
| 30 | `TestTheAccessOfTheServerAboveChangesAfterTheJoin` in `internal/app` | exists |
| 30 | `TestTheAccessIsRefused` in `internal/app` | exists |
| 31 | `TestTheLinkSaysWhichReleaseItRuns` in `internal/app` | exists |
| 32 | `TestAWaitingServerHasAnExpiry` in `internal/app` | exists |
| 32 | `TestTheReadingSaysWhatEveryServerBelowMayDo` in `packages/fractal` | exists |
| 32 | `TestAnUnknownIdentityWaitsForAnOperator` in `packages/fractal/natsbind` | exists |
| 33 | `TestTheLinkNamesTheFileThatDeclaresIt` in `internal/app` | exists |
| 34 | `TestAServerNamedLikeAPrinterIsAServer` in `internal/app` | exists |
| 34 | `TestAnEventSaysWhetherTheNodeIsAPrinter` in `internal/app/resourcehost` | exists |
| 35 | `TestTheServerAboveActsAsItself` in `internal/app` | exists |
| 36 | `TestAJoinKeepsTheCredential` in `internal/app` | exists |
| 37 | `TestAnApprovalIsForTheKeyThePersonCompared` in `internal/app` | exists |
| 1, 2, 7, 11, 13, 15, 18, 20, 23, 30, 37 | `make fractal-check SUITE=setup`, over two real servers | exists |

## rejected

| option | why not |
|---|---|
| the page writes the settings with `put-resource` and the docs list the calls | the steps then exist in the page and in the docs, and a script follows a third copy |
| `join` and `leave` in `sdk/linkapi` | ADR-20260921-wkf rule 9 keeps that contract at four calls, and a module cannot install or restart itself |
| a document that lists the steps | nobody reads it, and a program cannot run it |
| signed tokens in the procedure | the server signs none, and each printer needs a token of its own |
| an invitation code from the server above | the module has no such join, so it is a change of the protocol |
| the authority of the first-run wizard | it exists only where a person chose it, and a second run of the wizard replaces it |
| an org role for `node:<server above>` | the vocabulary gives an org role to people and groups only, on purpose |
| a leave refused while this server has revoked one | nothing takes a revocation back, so such a server could never leave |
| the core copies the revocations | it would write a file whose format belongs to the module |
| a test of the ports from outside the network | it needs a service on the internet, and many of these servers have no way out |
| a move of a server together with the servers below it | the protocol lets no server with a node below it join another one |

## not built yet

- Rule 37 leaves a short gap, because the module does not compare the key. It
  needs a member in the approve call of `sdk/linkapi`.
- Rule 28 leaves a short gap. The operation does not see a server that somebody
  approves between the last question and the stop of the module.
- A link that does not answer names no revoked server. A server that accepts no
  others can then leave with an older release of the module, and rule 20 does
  not see a revocation that is lost.
- Rule 26 needs the name of the server above. The core does not know it when no
  record holds it and the link does not answer. A grant a person wrote for a
  single printer then stays after `leave`.
- The server above has no way to admit again a name it revoked. See the
  issue for `revoke`.
- `kind` follows the id of a node and not its key. A node that waits under
  the id of a printer of this server, with a key of its own, is answered as a
  printer, and the page lists it nowhere. The core cannot tell it from the node
  of that printer in the moment before the module approves that one. It needs
  the module to say which request carries the key of a printer's node, which
  is a member in the status of `sdk/linkapi`.
- A server far below reports nothing about its own connections. The page
  reads the copy this server holds.
