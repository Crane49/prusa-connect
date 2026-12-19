### Added
- [sdk] A link module can announce and withdraw printers with the `device.announce` and `device.withdraw` wire calls. A driver session can take a rename of its printer through the optional `Renamer` part. The server does not answer these calls yet.
- [sdk] A link module declares the verbs its printers may accept in a `devices` block of its manifest, and the install records it.
- [sdk] A link module announces and withdraws its devices with `driverwire.Module.Announce` and `Withdraw`, and a host answers both with `driverwire.SourceHandlers`. A module session that implements `Renamer` now takes a rename over the wire with `driver.rename`.
- A device record in `GET /api/v1/devices` may carry `source`, the path of the server below that holds the printer. No device carries it yet.
