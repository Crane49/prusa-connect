---
title: "ADR-20261214-mfw: The printer paths this server serves are frozen"
description: "The SDK file fetch joins /p/register and /p/ws as a frozen printer path this server serves: out of the OpenAPI document and never renamed."
date: 2026-12-14
status: accepted
supersedes: []
amends:
  - ADR-20260825-zkq
  - ADR-20260826-c77
tags:
  - adr
  - api
  - contract
---
# ADR-20261214-mfw: The printer paths this server serves are frozen

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends: [ADR-20260825-zkq](20260825-zkq-api-compatibility.md) rule 13, [ADR-20260826-c77](20260826-c77-one-name-for-one-thing-on-the-wire.md) rule 20

Rule 13 of ADR-20260825-zkq and rule 20 of ADR-20260826-c77 name `/p/register`
and `/p/ws` as the frozen printer paths. A printer on Prusa-Connect-SDK-Printer
also fetches files on a path of its own, fixed in software this project does
not ship. This record lists every printer path this server serves that is
frozen.

## rules

1. These printer paths that this server serves are frozen:
   - `/p/register`, dialled by Buddy firmware and Prusa-Connect-SDK-Printer
   - `/p/ws`, dialled by Buddy firmware, and by Prusa-Connect-SDK-Printer from
     its WebSocket transport on
   - `/p/teams/{team_id}/files/{hash}/raw`, dialled by Prusa-Connect-SDK-Printer
     to fetch a file after `START_CONNECT_DOWNLOAD`
2. Rule 13 of ADR-20260825-zkq and rule 20 of ADR-20260826-c77 apply to every
   path in rule 1: it stays out of the OpenAPI document and is never renamed.
3. A new absolute path that a driver returns from `Routes()`
   (`connectorapi.DialsAbsolutePaths`) joins rule 1 through a record that
   amends this one, in the change that serves it.
4. `/p/auth` is not frozen by this record. This server answers it for the
   callers of the server it replaces, and neither Buddy firmware nor
   Prusa-Connect-SDK-Printer dials it.
5. Printer paths this server does not serve, such as `/p/telemetry`,
   `/p/events` and `/p/camera`, are outside this record.

## enforcement

The tests in `internal/connector/xbuddy` dial each path in rule 1 by its
literal string. The SDK file fetch is dialled in `sdkdownload_test.go`.

## rejected

| option | why not |
|---|---|
| Edit rule 13 and rule 20 in place | A record that changes an older one names it under `amends:`, and the older record is not edited. |
| Read the two lists as examples | Nothing then stops a rename of the SDK fetch, which printers in the field dial. |

## open items

- `test/fleet` has no row for a Prusa-Connect-SDK-Printer printer, so the SDK fetch is held only by the xbuddy tests.
