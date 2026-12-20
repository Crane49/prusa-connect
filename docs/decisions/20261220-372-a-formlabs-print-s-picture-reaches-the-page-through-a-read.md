---
title: "ADR-20261220-372: A Formlabs print's picture reaches the page through a read-only Dashboard storage"
description: "The Formlabs driver lists the Dashboard's newest print runs as a read-only storage, so a print's picture reaches the job card through the host's own file listing and no new sdk contract."
date: 2026-12-20
status: proposed
supersedes: []
amends:
  - ADR-20261218-ttd
tags:
  - adr
  - devices
---
# ADR-20261220-372: A Formlabs print's picture reaches the page through a read-only Dashboard storage

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261218-ttd](20261218-ttd-a-formlabs-printer-is-read-through-preformserver-by-a.md)

The Formlabs Dashboard Web API gives each print run a picture, as a signed
link that needs no token and expires about an hour after the answer that
carried it. This was read from a Form Studio 1 on 2026-12-20. The job card asks
the host for a print's picture at `GET /api/v1/devices/{device_id}/files/thumbnail`
with the print's path. The host lists that path through the driver's
`connectorapi.Filesystem` and serves the picture the listing carries in
`File.Preview`, after its own checks. So a driver that lists its runs as files
gives the job card a picture with no new sdk contract.

## rules

1. With a Dashboard configured, the Formlabs driver reports one storage,
   `dashboard`, read-only. It holds no other storage, because neither
   PreFormServer nor the Web API lists the files on a Form Studio 1.
2. The folder `dashboard` lists the Dashboard's newest 20 print runs, one file
   each at `dashboard/<run id>`. The name to show is the print's name, and the
   time is when the run ended, or started for a run still on the printer. One
   read of the runs serves the folder for a minute.
3. Listing one run downloads its picture from the signed link and returns it in
   `File.Preview`. The download follows an https link only, and it never sends
   the Web API's token. One picture is at most 4 MiB, and the newest 32 are
   kept in memory. A run whose picture does not download lists with none.
4. A print the Dashboard names writes `/job/path` as `dashboard/<run id>` and
   `/job/display` as the print's name, so the host's request for the print's
   picture reaches its run.
5. The driver declares `core.command.send_info` and
   `core.command.send_file_info` beside the status read, and its profile for
   the Form Studio 1 lists them. A driver with no Dashboard removes both from
   its set, so a printer whose only storage would be empty shows no Files tab.
   This amends rule 11 of ADR-20261218-ttd. The driver still sends the printer
   no command.
6. A printer whose verbs are all reads, these two and the status read, has a
   Files tab and no upload area, Controls tab or tool row.

## enforcement

`drivers/formlabs/pictures_internal_test.go` holds rules 1 to 5. It covers the
storage and the listing of the runs, read once a minute. It covers the picture,
downloaded once with no token sent, and a plain http link that is never asked.
It covers a path the storage does not hold, the print's path, and the set with
and without a Dashboard. The conformance suite in `formlabs_test.go` runs the
published file-listing checks. `packages/svelte/src/domain/offers.test.ts`
holds rule 6.

## rejected

| option | why not |
|---|---|
| a new optional sdk interface for a print's picture | an export from `sdk/` that every host must serve, for what the file listing already carries |
| the signed link in the state tree | it expires within an hour, so a page opened later shows a broken picture |
| a picture rendered by PreFormServer | it needs the print's scene, which this server never holds: prints reach a Form Studio 1 from PreForm |
| the runs at the root, with no storage | the host and the page read a path as storage first, and a file outside any storage has no place in either |
