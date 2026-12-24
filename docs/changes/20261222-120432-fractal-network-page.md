### Fixed

- A server that joins another one and accepts none answers `accepting: false` in `GET /api/v1/links`. It answered `true` because it also takes the nodes of its own printers.
