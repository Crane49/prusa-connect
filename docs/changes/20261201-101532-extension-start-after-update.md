### Added
- [sdk] `manifest.ParseUI` reads only the `ui` block of a `module.yaml`, for a host that serves a bundle it already installed

### Fixed
- An installed extension keeps starting after a server update adds a manifest rule for new releases, such as the required `license`
