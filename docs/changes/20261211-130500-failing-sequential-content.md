### Added

- [sdk] `connectorapitest.NewFailingSequentialContent` gives a driver's tests a content that opens once and fails after its first bytes. A driver that reads a file once can check with it that a failed read leaves no part of the file on its device.
