### Fixed
- Creating a backup under Settings > Server stopped after 30 seconds, so a server with a large print history never finished one. The backup now runs on the server for up to 2 hours and goes on when the browser tab closes, and `GET /api/v1/server/backups` lists it when it is done.
- Settings > Server > Backups now shows why a backup failed, where it showed nothing. It also says while a backup is being created, and names the backup when it is done.
