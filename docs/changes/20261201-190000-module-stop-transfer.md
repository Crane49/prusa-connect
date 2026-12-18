### Added
- [sdk] The module method `device.stop_transfer` stops one transfer of a printer by the `transfer_id` that `device.print` or `device.send` answered, as `POST /api/v1/devices/{device_id}/transfers/{transfer_id}/stop` does. A transfer that already ended answers `deviceapi.ErrNoTransfer`, and a host older than the method answers `deviceapi.ErrNotServed` with nothing sent.
