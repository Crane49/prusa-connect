### Added

- Cameras that receive images can declare their minimum image interval with the optional min_interval setting. The Cameras tab displays this value when it is set.
- `GET /api/v1/devices` takes `sort=camera`, which lists first the printers that have a camera the caller may see and orders each group by name. With `order=desc` the printers without a camera come first.
