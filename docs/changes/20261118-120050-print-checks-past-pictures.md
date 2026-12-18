### Fixed
- A text G-code file whose pictures fill more than its first 256 KiB now reports the printer checks of its first G-code lines under `print.checks`, where it reported none. The start of such a file is now read past its pictures, up to 4 MiB, and a module reading the file through `storage.stat` sees the same checks.
