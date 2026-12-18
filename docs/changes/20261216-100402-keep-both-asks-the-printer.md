### Added
- [sdk] A module can pass `accept_within_ms` to `device.print` and `device.send`, and the call then answers when the printer has accepted or refused the file.

### Fixed
- A file sent with `keep_both` gets the next free number when the printer says the name is taken. This holds when the printer did not answer the name check or does not list that file.
