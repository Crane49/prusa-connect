### Added
- [sdk] A module route now receives the `Accept-Encoding` header and may answer with `Content-Encoding`, so it can send a large answer compressed. The server passes the compressed bytes on unchanged and never compresses a module's answer itself, so a module that does not compress answers as before.
