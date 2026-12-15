### Fixed
- An update from 0.1.0-beta.3 failed at "Run preflight and prepare" with `migration rehearsal: signal: killed` on a server with a large print history. Preparing an update copied and checked the whole history database, and now it copies only the server's own database, which is the one it rehearses.
- An update that failed at "Run preflight and prepare" said only `migration rehearsal: exit status 1`. The log and the Updates page now give the reason the new version reported, such as the database it could not read.
- Each failed attempt to prepare an update left a full copy of a database in a `.upgrade-rehearsal-*` folder beside `resources.json`, and nothing removed it. The server now removes the copy when a rehearsal ends, and removes the ones older versions left when it starts.
