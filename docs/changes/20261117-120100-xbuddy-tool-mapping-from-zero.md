### Changed
- The xBuddy driver refuses a `tool_mapping` argument of `core.command.start_print` that is out of shape before it reaches the printer.
- A `tool_mapping` the xBuddy driver refuses answers `core.validation/ARGUMENT_MALFORMED`, an HTTP 400, and a print from a storage that carries one is refused before its file is sent.
