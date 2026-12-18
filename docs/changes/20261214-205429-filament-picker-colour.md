### Added
- With Materials 0.4.0 or later installed, the filament menu of a printer's page lists the materials and spools in stock where it lists filament types. Picking one sends Load filament or Change filament with its material type and its colour, and Materials puts the choice on the tool when the load ends.

### Fixed
- With a history declared under `resources.history`, a printer's page says a command's outcome is unknown when the send failed after the server started the command and `GET /api/v1/commands/{command_id}` gave no record. Before, it said the printer refused the command, which the printer may still run.
