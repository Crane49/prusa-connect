### Added
- [sdk] A link module can announce and withdraw printers with the `device.announce` and `device.withdraw` wire calls, and a driver session can take a rename of its printer through the optional `Renamer` part. The server does not answer these calls yet.
- A device record in `GET /api/v1/devices` may carry `source`, the path of the server below that holds the printer. No device carries it yet.
