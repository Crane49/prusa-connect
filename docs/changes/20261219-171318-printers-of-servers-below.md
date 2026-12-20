### Added
- [sdk] A link module can announce and withdraw printers with the `device.announce` and `device.withdraw` wire calls. A driver session can take a rename of its printer through the optional `Renamer` part.
- [sdk] A link module declares the verbs its printers may accept in a `devices` block of its manifest, and the install records it.
- [sdk] A link module announces and withdraws its devices with `driverwire.Module.Announce` and `Withdraw`, and a host answers both with `driverwire.SourceHandlers`. A module session that implements `Renamer` now takes a rename over the wire with `driver.rename`.
- A device record in `GET /api/v1/devices` may carry `source`, the path of the server below that holds the printer.
- The printers a link module announces are listed in `GET /api/v1/devices` with no owner and with `source` set. The listing filters and orders them by `source`, and a person cannot retire one: the server refuses with `DEVICE_SOURCED`.
- [sdk] `sdk/fractal/prusa` has six new interfaces of a printer on a server below: `DeviceName1`, `Presence1`, `DeviceIssues1`, `RemoteControl1`, `Camera1` and `PrintHistory1`, with the enumeration `IssueSeverity`.
- The Fractal module keeps a copy of the printer interfaces of every server below, whatever `shadow.patterns` selects.
- A server with the Fractal module shows the printers of every server below it among its own printers, and sends them commands. The server that holds a printer decides whether a command runs.
- [sdk] A module can rename a device with the `device.rename` wire call of `sdk/deviceapi`.
- The Fractal module publishes the name of each printer and whether it is connected to the server above. The server above can rename a printer.
- The Fractal module tells the server above whether your server lets it operate each printer.
- The Files tab of a printer of a server below lists the files on the printer, read-only, when that server publishes its storage as `ContentStore1` on the printer node. The Fractal module keeps a copy of `ContentStore1` of every node below, also without a `files` block.
- [sdk] A driver session can carry the history of its device through the optional `HistorySource` part, and `driver.history` carries a page of it over the wire.
- [sdk] `sdk/fractal/prusa` reads and writes the page `PrintHistory1.List` returns with `HistoryPage`.
- A printer of a server below brings the prints that ended there before it arrived into the job history of this server, once.
- The Fractal module publishes the job history of each printer as `PrintHistory1`, and reads it from the printers of the servers below.
- The Fractal module publishes each storage of a printer as `ContentStore1` on the node of the printer, so the server above lists its files and prints them. The module now requires `core-device.files`.
- [sdk] A driver module reports changes of the files of a session with the `driver.files_changed` wire call. The host takes them as it takes the file changes of a local driver.
- The Files tab of a printer of a server below shows a change of the files on the printer without a refresh. The Fractal module now requires `core-driver.files_changed`.

### Changed
- The heater chips and the filament menu at the top of a printer page are shut for a person who may not operate the printer. Their title gives the reason. The same holds for a printer whose server below does not allow control from above, and there the material chips are shut too.
- A printer of a server below offers no upload. Its Now tab says it prints from a shared folder and links to Storage. Its Files tab shows an empty root, not a request to put in a USB drive.
- The Cameras tab of a printer of a server below says its cameras are not shown here yet. It offers no camera to add.
