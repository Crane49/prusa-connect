---
title: "ADR-20261222-ayn: the Fractal page shows the network and runs the wizard"
description: "The app has a Fractal page in its main menu. It shows the servers of the network as a tree and as a map, marks every connection that does not work, lets an administrator approve and remove servers, and runs the wizard that connects this server."
date: 2026-12-22
status: proposed
supersedes: []
amends: []
tags:
  - adr
  - federation
  - fractal
  - ui
---
# ADR-20261222-ayn: the Fractal page shows the network and runs the wizard

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Builds on [ADR-20261222-34r](20261222-34r-a-server-joins-and-leaves-a-fractal-network-through-the.md), the operations the wizard calls

An administrator of several servers asks whether the connections between
them work, and where one fails. A server that waits for approval is approved
over REST only, and nothing tells the administrator that it waits.

The app now has a page for it. The largest network it is drawn for has one
server at the top, a few under it and four hundred small ones below those.

## rules

### the page and who sees it

1. The page is a screen of the app at `/fractal`, with an entry in the main
   menu. It is not a page of the module, so it uses the components, the
   translations and the tests of the app. It shows the link `fractal`, which
   the wizards set up. A link of another name is on the Extensions page only.
2. A person who may configure the kind `link` always sees the entry. Any
   other person sees it only while this server has a link they may view.
3. On a server that is in no network the page says how two servers connect
   and shows two actions. A server that left is in none, although its link runs
   on with its own printers. `Let servers connect` comes first, because the server above has
   to be set up before another one can connect to it. `Connect to a server`
   comes second. Each opens the wizard with the same title, and the panel of
   this server calls the two the same. The page offers the wizards only while
   `procedure.may_configure` of the link is true, because the core lets nobody
   else run them.
4. The page changes the tree in no other way. It has no drag of a server or
   a printer and no access tab.

### words

5. The menu entry and the page are called `Fractal`. The app says `server` for
   a member of the network, `connection` for what joins two servers, and
   `Fractal network` for all of them. It says `server above` and `servers
   below`.
6. `node`, `link` and `node path` appear only under Diagnostics and in the
   API. A printer is a node too, and a link is the whole attachment of one
   server, so both words mislead a person on this page.

### the state of a connection

7. A connection is `connected`, `lost`, `waiting for approval` or `removed`.
   The page reads the server above and the servers directly below from
   `get-link`, and what the server above refused from `procedure.refusal`. A
   node there and in the list of nodes further below says in
   `kind` whether it is a server or a printer. The page never reads that from
   the name.
8. A server further below has no such reading here. Its connection is shown
   as lost while its values in the copy this server holds are out of date and
   the values of the server above it are current. A server that reports no
   values of its own is never shown as lost. It is connected while anything
   under it is current, and its state is not known otherwise. A server under
   it is then compared with the next server above that reports values.
9. A lost connection shows the time since the last contact. The list of
   servers further below gives no time, so for one of those the panel shows
   the time of the newest value this server holds from it. That takes one read
   for each server, so the tree and the map do not show it.

### the tree

10. The tree lists the servers by their place, and a row opens and closes.
    Each row shows the state of the connection and how many servers and
    printers are under it. A connection that works has a small mark and no
    badge. A server that reported nothing yet says that its printers are not
    known, and never shows zero.
11. A closed row shows how many connections under it do not work and how
    many servers wait for approval.
12. The head of the page shows the same counts for the whole network. A
    filter there leaves only the servers with a problem, in the tree and on
    the map.

### the map

13. The map draws this server, one card for the servers above it, and the
    servers below it. A person opens and closes what is below a server. A
    branch with a problem starts open. A click on a server selects it and
    never draws the map around another one, so no server leaves the screen.
14. Every connection has a line of its own, and the whole line carries its
    state by its color, its pattern and a mark. The contrast to the
    background is at least 3:1 in both themes, and a legend explains the
    lines. It names a removed server only while one is on the map. Up to ten
    servers below one are drawn each. With more, the map draws one group for
    each state, and a click opens it in the tree. The page chooses a zoom at
    which a card can be read. `Fit` shows the whole map, as far as the zoom
    goes.
15. A server whose connection does not work, or that waits for approval, is
    drawn on its own beside the groups. So is one with a problem further
    below. Only the cards near the visible part of the map are in the DOM, so
    the loss of hundreds of connections at once costs a few cards.
16. A card shows how many printers are under a server and how many of them
    print, are ready and do not report. A server that is lost shows only its
    total and how many do not report. A removed server is not in the count of
    the servers below. These states come from the printers
    the person may see. The page says how many it does not know. One function
    counts the printers of a server for the head of the page, the tree, the map
    and the panel. A link that is switched off lists no printer, so the count
    also takes the printers the person may see.
17. The tree and the map share the selected server and the detail panel. The
    panel is beside the tree and lies over the end of the map, so the map
    keeps its width. On a narrow page both open it in a sheet.

### the detail of a server

18. The panel shows the name, the state of the connection and the last contact.
    It shows the place too, unless that is only the name. The counts of rule
    16 follow, with a link to the printers page. When the connection above does not work, what to do
    about it comes first.
    The same place says what to check when a server below is lost, and that
    an administrator removes it if it was disconnected on purpose. A server
    above that has not said its name yet is called by its address.
19. The actions are approve, reject and remove, on a server directly below
    only. Each asks before it acts. Approve shows the fingerprint of the key
    of that server and sends that key, so a request that changed while the
    person compared is refused and shown again. Reject says that the server
    keeps sending its request until somebody cancels it there, so it appears
    again. Remove says that the name stays refused on this server and that the
    other server connects again only under another name.
    While servers wait, a list at the top of the page offers approve and
    reject for each of them. The list and the last step of the wizard to
    accept say how long a request stays after the server last asked. They show
    no countdown, because a server that waits asks again every few seconds and
    each time moves the end.
20. On this server the actions are to disconnect it from the server above and
    to change what that server may do, each in one dialog. The panel also
    leads to the two wizards. While the server above has not approved this one,
    the panel offers only the request: to show it and to cancel it. When the
    server above refuses the name, because it removed this server or because
    another one has the name, the panel and the wizard to join offer to change
    it. That opens the first step of the wizard with the focus in the name field.
    While this server accepts others, the panel shows
    the address, the fingerprint and the ports they need. The change starts from
    what that server may do now, with the printers it controls ticked. The
    dialog to disconnect says that the printers arrive as new devices with an
    empty history when this server connects again. It also says that the server
    above is not told, and that a new name is needed once it removed this one. While servers below block it,
    it leads to them and offers nothing to confirm.
21. One closed section, Diagnostics, holds the rest. That is `module_version`
    of the link read, the node id and the fingerprints, and the address and
    fault code of the connection above. The listeners and
    the message counters are there too. The code links to the page of error
    codes. A button copies the reading as JSON.
22. The Fractal interfaces of the selected server are at the end of
    Diagnostics under a heading of their own. The page reads them when the
    section opens, and shows them only to a person who may operate the link.
23. The panel shows a value only when the API gives it.

### the wizard

24. The two wizards have pages of their own, `/fractal/accept` and
    `/fractal/join`, in the frame Add a printer has. The list of steps stays
    the same from start to end. The wizards call the operations of
    ADR-20261222-34r and hold no step of their own that changes the server.
    Each step that can fail runs the dry run first and shows the fault with
    what to do about it, in the words of rules 5 and 6. The real call sends
    the body the dry run checked. When that call would install the Fractal
    extension, the wizard first lists everything `procedure.install` says the
    extension asks for. The list is at the step Check to accept and at the
    step Access to join, which is the last one before the request.
    An error in the wizard to join calls the other server by the address the
    person entered, because they know no server above yet. A field the server
    refused says it once, at the field. An address pasted from a browser loses
    its scheme, its port and its path.
    A control that had the focus often leaves the page here, when a step opens
    by itself or a decision is taken. The focus then goes to the heading of the
    step or of the list, and after a failed check to the refused field or the
    fault. A screen reader is told which step opened.
    What a person entered waits in the storage of the tab until the request is
    sent, so a reload runs the check again and comes back to the same step. It
    holds no secret. A server that is set up forgets a change nobody finished
    once the person leaves the page. When the answer to a request is lost, the
    wizard offers to check the state and not to send the request again.
25. The steps to accept are This server, Check, Connect a server and Approve.
    The third shows what the other server needs: the address, the fingerprint
    and the ports. A server that is set up opens on it, so a person finds the
    values again at any time. The last step shows each server that asks, as it
    asks, with approve and reject. It ends with a way to Storage, where the
    folders to share are.
    A new server always waits for approval. The wizard has no switch for that,
    and leaves a choice made over the API as it is. It starts with the
    encryption `procedure.tls` names, and keeps it unless the person chooses
    another one. It then says that the server takes a new one only while no
    other server is below it. The wizard to join starts the same way.
26. The steps to join are The other server, Fingerprint, Access, Approval and
    Connected. The step Fingerprint stays when there is nothing to compare,
    and says why. A reload comes back to a request that is on its way, and a
    person can take the request back. The step Access says that a printer
    added later is not one of the selected ones.
    The step Access and the dialog of rule 20 name each setting in
    `procedure.resets` before the real call. The dialog sends the change only
    after a second **Save** then.
    Every place that shows a fingerprint draws it with one component: the
    wizards, the list of waiting servers, the dialog to approve one, the panel
    of this server and Diagnostics. So both servers show it under the same
    name and in the same groups, four of them in a line at any width. Each
    step says where the other server shows it. Diagnostics of this server has
    two fingerprints, and says first what each is for.
27. A server that has a place gives it up only when the person confirms it, at
    the step Access. The step says that the printers arrive above as new
    devices.
32. The picker of the printers, at the step Access and in the dialog of
    rule 20, is a field of a form. It is not a listing in the sense of
    ADR-20261105-74w. It has no bulk actions and opens no row, so a press on the
    row ticks it. Its ticks are the value of the field, and a search only finds
    the next printer to tick. So a search keeps them. While the search hides
    ticked printers, the picker says how many are selected and how many of
    them are hidden.

### notices

28. The menu entry shows a count: the servers that wait for approval plus the
    connections that do not work, further below too. A server above that
    removed this one counts as a refused connection and not as a lost one. The
    head of the page shows the same numbers, from the same function. The count
    is red once a connection does not work, and yellow for requests alone. The app reads the servers
    further below on every page, once a minute, so the count is right after a
    reload.
29. A server that asks to join and a connection that is lost each raise a
    notice in the bell, which names the server, and a toast, which does not. The
    server chooses its own name, so a toast with the name would let anybody who
    reaches the port write on the screen. A server that was rejected raises no
    second notice while the page stays open, because it asks again by itself.

### a network the configuration file declares

30. The core refuses every operation on a link the operator declared in the
    configuration file. When `declared_in_file` of the link is set, the page and
    both wizards show that file, the block to change and what to do. They offer
    no action that the core would refuse. A link that is switched off there has
    to leave the file, and the page says so. Only an administrator gets the
    path. Any other person sees the page without this notice.

### a server above with other ports

31. The wizard to join shows no port at first, because almost every server uses
    the same numbers. When the check answers `LINK_PORT_UNREACHABLE`, the first
    step shows the ports `messages` and `files` with their usual numbers and
    marks the one that failed. The next check and the request send what the
    person entered there. The panel of the server above and its wizard list each
    port under the name the fields have, so its administrator can read the
    numbers out.

## enforcement

| rule | gate | state |
|---|---|---|
| 2 | `fractal-attention.test.ts` in `frontend` | exists |
| 3 | `network.test.ts` in `frontend`, a server that left and still has printers | exists |
| 3, 20 | `fractal-screen.svelte.test.ts` and `server-detail.svelte.test.ts` in `frontend` | exists |
| 20, 24 | `access-dialog.svelte.test.ts` in `frontend`, the change of what the server above may do | exists |
| 5 | `words.test.ts` in `frontend`, the terms of the rule and a list of other words for them | exists |
| 6 | `words.test.ts` in `frontend`, over the keys under `app.fractal.network` | exists |
| 5, 6, 24 | `words.test.ts` in `frontend`: each `LINK_` code of the error registry has advice of its own in English and Czech | exists |
| 7 | `network.test.ts`, `link-state.test.ts` and `fractal-screen.svelte.test.ts`, a server named like a printer | exists |
| 8, 11 | `network.test.ts`, the pure function that builds the tree from the two readings | exists |
| 14, 15 | `map-layout.test.ts`, the pure functions that group the servers, place the lines and pick the cards to draw | exists |
| 13, 14 | `network-map.svelte.test.ts`, the cards after a click and the state of each line | exists |
| 15 | `network-map.svelte.test.ts`, the number of cards in the DOM with 400 lost servers | exists |
| 14 | the contrast of the lines | review only |
| 16 | `printers.test.ts`, the pure functions that count the printers by state | exists |
| 16 | `fractal-screen.svelte.test.ts` in `frontend`, one count of the printers while the link is off | exists |
| 17, 19 | `fractal-screen.svelte.test.ts` in `frontend`, the panel over the map and in a sheet, and the list of waiting servers | exists |
| 19 | `request-expiry.test.ts` in `frontend`, how long a request stays | exists |
| 21 to 23, 26 | `server-detail.svelte.test.ts` in `frontend` | exists |
| 3, 24 | `fractal-wizard-screens.svelte.test.ts` in `frontend`, the pages of the two wizards | exists |
| 24, 25 | `accept-wizard.svelte.test.ts` in `frontend`, with a server set up already, one that asks, and the list before the install | exists |
| 24 | `step-wizard.svelte.test.ts` and `fractal-screen.svelte.test.ts`, where the focus is | exists |
| 24 | `accept-wizard.svelte.test.ts` and `join-wizard.svelte.test.ts`, the focus and the kept draft | exists |
| 26 | `fingerprint.test.ts` in `frontend`, the groups of a fingerprint | exists |
| 20, 24, 26, 27 | `join-wizard.svelte.test.ts` and `leave-dialog.svelte.test.ts` in `frontend` | exists |
| 32 | `join-wizard.svelte.test.ts` in `frontend`, the selected printers a search hides | exists |
| 24 to 27 | the two wizards over two real servers. `make fractal-check SUITE=setup` makes the same calls and opens no page | planned |
| 28, 29 | `fractal-attention.test.ts` and the notice tests in `packages/svelte` | exists |
| 30 | `fractal-screen.svelte.test.ts` and `fractal-wizard-screens.svelte.test.ts` in `frontend` | exists |
| 31 | `join-wizard.svelte.test.ts`, `accept-wizard.svelte.test.ts` and `server-detail.svelte.test.ts` in `frontend` | exists |
| every state of the page | a story for each, per `storybook.md` | exists |

## rejected

| option | why not |
|---|---|
| a map alone | four hundred servers under one do not fit a map a person can read |
| a map of every server | the same, and the tree already lists every server |
| the page as a bundle of the module | a second build and a second copy of the components, for a screen that reads the core API as well |
| `Connect` as the word for a server | Prusa Connect is also the name of the cloud service |
| `link` as the word for a connection | in the API one link is every connection of a server |
| the wizards in a dialog | a reload loses the step, and no other flow with several steps looks like that |
| a list of printers in the panel | the printers page already filters by server |
| a tab for requests | a person has to open a tab to see it. The list at the top of the page is there while a server waits |
| a map drawn around the selected server | a click hid every other server, and a person lost the way back |
| e-mail or a webhook for a lost connection | the app has no such channel for anything yet, and printers need it too |

## not built yet

- A server further below shows no reason for a lost connection. It needs an
  interface that reports the connections of a server to the servers above.
- A waiting server does not show since when it waits. `get-link` gives only the
  time it last asked, which is never more than a few seconds ago.
- The page of error codes has no entry for the codes of the Fractal extension,
  so the link of rule 21 opens the top of that page for them.
- A lost connection to the server above shows when it opened, and not the time
  since the last contact that rule 9 asks for. `get-link` gives no last contact
  for that server.
- The copy keeps an interface that a server no longer has. Once the connection
  was lost, that interface stays out of date. A server further below that has
  only such interfaces, and nothing current under it, is shown as lost.
