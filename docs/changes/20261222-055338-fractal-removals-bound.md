### Fixed

- Printers removed on a server below while the link above was down leave the server above once the link returns, up to 4096 of them instead of 256. A server that has to forget an older removal logs the node at warn
- A server no longer saves its list of removed printers below again each time a server below sends that list on reconnect
