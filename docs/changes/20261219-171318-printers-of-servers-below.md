### Added
- [sdk] A link module can announce and withdraw printers with the `device.announce` and `device.withdraw` wire calls. A driver session can take a rename of its printer through the optional `Renamer` part.
- [sdk] A link module declares the verbs its printers may accept in a `devices` block of its manifest, and the install records it.
- [sdk] A link module announces and withdraws its devices with `driverwire.Module.Announce` and `Withdraw`, and a host answers both with `driverwire.SourceHandlers`. A module session that implements `Renamer` now takes a rename over the wire with `driver.rename`.
- A device record in `GET /api/v1/devices` may carry `source`, the path of the server below that holds the printer.
- The printers a link module announces are listed in `GET /api/v1/devices` with no owner and with `source` set. The listing filters and orders them by `source`, and a person cannot retire one: the server refuses with `DEVICE_SOURCED`.
- [sdk] `sdk/fractal/prusa` has six new interfaces of a printer on a server below: `DeviceName1`, `Presence1`, `DeviceIssues1`, `RemoteControl1`, `Camera1` and `PrintHistory1`, with the enumeration `IssueSeverity`.
- The Fractal module keeps a copy of the printer interfaces of every server below, whatever `shadow.patterns` selects.
- A server with the Fractal module shows the printers of every server below it among its own printers, and sends them commands. The server that holds a printer decides whether a command runs.
- [sdk] A module can rename a device with the `device.rename` wire call of `sdk/deviceapi`. The server does not answer it yet.
