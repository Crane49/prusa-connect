### Added
- A printer driver in a module of its own can ship capability profiles, by implementing `connectorapi.ShipsProfiles` with a file in the core's profile format. The Formlabs driver ships one for the Form Studio 1, so the printer no longer shows the notice that no capability profile covers it.
