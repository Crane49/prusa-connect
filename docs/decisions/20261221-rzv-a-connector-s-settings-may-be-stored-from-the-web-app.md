---
title: "ADR-20261221-rzv: A connector's settings may be stored from the web app"
description: "The settings a driver declares for its connector may be stored in the machine-owned overlay from the web app; a key the operator's file sets wins, a secret is never read back, and a stored change takes effect at the next start."
date: 2026-12-21
status: proposed
supersedes: []
amends: []
tags:
  - adr
  - devices
---
# ADR-20261221-rzv: A connector's settings may be stored from the web app

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md)

A connector is declared under `core.connectors` in the operator's file, and
its `config` block is the driver's own settings. The server never writes that
file, so until now a person changed a setting only by editing it. The
Formlabs driver's `website_api` option takes a login. A person who runs the
Windows installer should not have to type a password into a file from an
administrator window.

The overlay already holds settings that a person chose in the web app, and a
key in the operator's file overrides each of them. They are the time server
switch, the allowed origins and the first-run admission choice. The admission
choice reaches a connector's settings at start in `withAdmission`. A
connector's settings are stored the same way.

## rules

1. The overlay may hold settings for each declared connector, by its instance
   name. A stored key is one the driver declares in its `extension.Doc`
   options. Any other key is refused.
2. At start, a stored key is added to the connector's `config` block only
   where the operator's file does not set it. The file always wins.
3. A connector whose driver refuses its settings with the stored keys added is
   built again without them, and the log says why. A stored setting never
   stops the server from starting.
4. A store is refused when the driver refuses the settings it would build
   with. The driver is built to check them, and not connected.
5. A key the driver declares as a secret is never answered back. A read
   answers `xxxxx` for one that is stored, and a write of `xxxxx` keeps what is
   stored.
6. A stored change takes effect at the next start, because a connector is
   built once. The listing says when the stored settings differ from the ones
   the running connector was built with.
7. Reading and storing take `configure_resource` on the driver kind, the grant
   that already covers this deployment's connector endpoints.

## enforcement

`internal/app/connectorsettings_test.go` holds rules 1, 2, 5 and 6:
`TestAWriteIsHeldToTheDriversOptionsAndTheFile`,
`TestTheFileWinsOverAStoredSetting`, `TestAStoredCredentialIsKeptByTheMarker`
and `TestARestartIsNeededWhenTheStoredSettingsMoved`.
`TestConnectorSettingsTakeConfigureResource` in
`internal/app/resource/connectorsettings_test.go` holds rule 7. Rules 3 and 4
are read in `mountOne` and `checkBuilds` in review.

## rejected

| option | why not |
|---|---|
| write the keys into the setup wizard's file | that file belongs to the first run, and a failed start after the wizard moves it aside with everything in it |
| apply a stored change without a restart | a connector's routes are mounted on the sealed router, which is built once |
| store the settings as endpoint options | endpoint options are read back to anyone who may list endpoints, so a password would be too |
