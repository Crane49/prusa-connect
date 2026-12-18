### Fixed
- A send the printer refuses because it cannot write to its USB drive now says so and what to do about the drive.
- A file sent to a name that a folder already has on the printer now gets a question that says so and offers no Replace.

### Added
- A send refused with `core.printer/FILE_NAME_TAKEN` has `folder` true when a folder has that name, which `replace` does not remove.
