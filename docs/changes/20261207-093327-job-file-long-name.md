### Fixed
- After a USB stick swap, a print on Jobs or the printer page no longer shows another file's picture, and Print again no longer starts another file. An xBuddy print is now named by its file's long name, such as `/usb/spacer.bgcode`, everywhere except in prints recorded before this version and paths over 103 bytes.
- A print whose file on the printer now has another size shows no picture on Jobs and on its own page, and Print again does not start it. Prints recorded before this version, and prints on a printer that reports no size, work as before.

### Added
- The jobs routes report `size`, the printed file's length in bytes. `POST /api/v1/devices/{device_id}/print` takes `size` and refuses a printer file of another length with `core.storage/FILE_NOT_FOUND`, and `GET /api/v1/devices/{device_id}/files/thumbnail` no longer serves a file whose length differs from its `size`.
- [sdk] A driver may report the printed file's length at `/job/size`, beside `/job/path`.
- [sdk] `connectorapi.ErrNothingAtPath`: a driver wraps it beside `ErrListingRefused` when the device says the path it was asked about holds nothing.
