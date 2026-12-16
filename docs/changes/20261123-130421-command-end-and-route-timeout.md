### Changed
- [sdk] A module's `device.command` that the printer took and could not carry out now fails with `deviceapi.ErrCommandFailed`, where it failed as a host failure before.

### Added
- [sdk] A module route may name its own time limit, up to 50 seconds, with `x-timeout-seconds` on its operation in the module's OpenAPI fragment. The limit holds for a call from another module as for a request through the mount. Every other module route keeps the 10-second limit.
- [sdk] `POST /api/v1/devices/{device_id}/commands` and `POST /api/v1/devices/{device_id}/gcode` take `await_end_ms`, and the module method `device.command_until_end` takes `wait_ms`, to be answered when the printer reports that the command ended rather than when it took it. A wait that runs out answers `running` true, and a printer whose driver cannot say answers `core.printer/COMMAND_END_NOT_REPORTED` with nothing sent.
- [sdk] `connectorapitest.RunDriverContract` holds a session that implements `connectorapi.AwaitsCommandEnd` to the answers it promises, and skips one that does not.
