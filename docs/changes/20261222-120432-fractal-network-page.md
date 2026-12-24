### Fixed

- An error message shows its whole first sentence instead of cutting it off after one line.
- A server that joins another one and accepts none answers `accepting: false` in `GET /api/v1/links`. It answered `true` because it also takes the nodes of its own printers.
- `GET /api/v1/links` reports no refusal when the server above cannot take a join request now. The `fault_code` is then `com.prusa.fractal/JOIN_UNAVAILABLE`, and the server asks again by itself.
