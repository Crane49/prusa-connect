### Changed

- The shipped `config.yaml` names the Fractal release of the server image in `core.modules_local`. To use `accept` and `join` with a configuration of your own, add `github.com/prusa3d/fractal-link: /opt/modules/fractal` there.
- The shipped `config.yaml` no longer declares the link `fractal`. When your own file still has the block `link: fractal:`, neither the Fractal page nor the API can change it. Remove the block, restart the server and connect the servers on the Fractal page.
- The store `Link` of `@prusa/connect-ui` reads the link `fractal`. `current` was the first link of the server while none was selected, `declared` was true for any link, and `select('')` went back to the first one. A page that shows another link has to select it by name.
- A value with a copy button does not say `Read-only` under it. The space is there only for the outcome of the copy.

### Added

- `POST /api/v1/links/fractal/accept`, `/join` and `/leave` take servers under this one, put it under another one and take it out again. They install the Fractal extension, write its settings and its certificates, and change nothing with `dry_run=true`.
- `GET /api/v1/links/fractal` carries `procedure`, with the step a join is at, the ports to publish and the fingerprints to compare. An administrator reads it before the extension is installed too.
- A dry run of `join` also checks the ports `messages` and `files` of the server above, and `LINK_PORT_UNREACHABLE` names the one that fails. Send `messages_port` or `files_port` when that server uses other ports than 7422 and 8443.
- A dry run of `accept` or `join` that would install the Fractal extension lists the permissions and ports it asks for in `procedure.install`. The real call grants all of them.
- `POST /api/v1/links/fractal/join` takes `parent_access`, which lets the server above control all printers of this one or a list of them. `all` includes a printer added later, and a printer where you switched the control off stays off.
- `POST /api/v1/links/fractal/access` changes what the server above may do with the printers of this one after a join. It takes `parent_access` and `devices` as `join` does, and the link restarts only when a setting has to change.
- `join` and `access` remove the setting `command_principal` when it is not `node`, because the server above could then control every printer. A dry run names it in `procedure.resets`.
- `parent_access` set to `all` is refused when this server has a printer you do not administer. Send `selected` with the printers you administer.
- `access`, `leave` and a join of another server take back every node control the server above has and the new choice does not cover. This includes a printer you switched on with `PUT /api/v1/devices/{device_id}/node-control`.
- `leave` and `access` work while `core.modules_enabled` is `false`. `accept` and `join` answer `MODULES_DISABLED` then.
- `join` keeps the token in `join.credential`, which a server above that checks signed tokens needs. Write it in the settings of the Fractal extension on the Extensions page.
- `accept` and `join` answer `LINK_OTHER_EXISTS` while the server declares a link of another name, on or off. The Fractal page shows the link `fractal` only.
- `join`, `leave` and a change of `tls` answer `LINK_NOT_ANSWERING` on a server that accepts others while its link has just started and does not say which servers are below it. Try again after a few seconds.
- `accept` takes another `tls` while the certificate files of a link that does not run are missing or not valid. The servers below then have to join again.
- A backup holds the certificates this server uses towards other servers, and a restore puts them back. Without them every server that joined this one has to join again.
- The bell and a short message on the screen tell you when a server asks to join your Fractal network and when the connection to a server is lost. A server you rejected keeps sending its request, and the bell stays quiet about it until you load the page again.
- The Printers page keeps the servers you filter by in its address, so a link opens the same list.
- The new Fractal page shows every server of your network and which connections do not work. It counts the printers of each server, with those of the servers below it. A list at the top holds the servers that wait for your approval, and the menu entry counts every connection that needs you, in red once one does not work. The page says how long a request stays after a server stops asking.
- Both servers show a fingerprint in the same rows of four groups and under the same name, wherever the Fractal page asks you to compare one.
- The Fractal page also draws your network as a map. Each line shows whether that connection works, and each server shows how many of its printers print, are ready or do not report. **Fit** shows the whole map at once. The page address keeps the choice between tree and map.
- Two wizards on the Fractal page connect your server to another one or let other servers connect to yours. Each has a page of its own that shows all its steps, checks the settings before it changes anything and tells you which fingerprint to compare. You approve a new server in the wizard as soon as it asks. When a firewall blocks a port of the other server, the wizard names that port before anything changes. You can paste the address of the other server from your browser, and a reload keeps what you entered. When the Fractal extension is missing, each wizard lists what the extension asks for before it installs it. You also disconnect your server on the Fractal page.
- The Fractal page and its wizards keep your place when you use a keyboard or a screen reader. After a check that fails, the focus is on the field or the message. After you approve, reject or remove a server, it is on the list or the panel you were in.
- The Fractal page tells you what to do about a connection that does not work. It says what to check when a server is lost. When the server above removed this one or already has a server of its name, you change the name from the page. While your server waits for approval, the page offers to show or cancel the request.
- When your configuration file declares the link `fractal`, the Fractal page shows an administrator that file, the block to change and what to do. The page cannot change such a link.
- When the server above uses other ports than 7422 and 8443, the wizard to connect to a server asks for their numbers. The Fractal page of that server lists each port by the same name.
- When your server has no Fractal extension to install, the wizards on the Fractal page say so and tell you where to name one.
- `make demo` builds the Fractal extension and offers it, so you can try the wizards of the Fractal page there.
- The Fractal page changes what the server above may do with your printers after you connected. Choose whether it only sees them, controls all of them or controls the ones you select. The page says whether a printer where someone switched control off stays off.
- The Fractal page tells you before it removes the setting `command_principal` of the Fractal extension. The wizard to connect to a server says so at the step Access. The dialog that changes the access says so after the first **Save** and waits for a second one.
- `module_version` in `GET /api/v1/links` and `GET /api/v1/links/fractal` names the installed version of the Fractal extension. It is there while the link is switched off too.
- `declared_in_file` in `GET /api/v1/links/fractal` names the configuration file when the link is declared there. The API cannot change such a link. Only a caller with the rights to change the link gets it.
- `POST /api/v1/links/{name}/nodes/{id}/approve` takes `public_key` and answers `LINK_REQUEST_CHANGED` when the server that waits has another key. The Fractal page sends the key you compared.
- `kind` on each node in `GET /api/v1/links` says whether the node is a server or a printer connected to this server. The events about a node that joined, was lost or returned carry it too, so a server may have a UUID as its name.
- `expires_at` on a server that waits for approval in `GET /api/v1/links/fractal` says when its request leaves the list. It moves each time the server asks again, and `last_heartbeat` is the time it last asked.
- `procedure.refusal` in `GET /api/v1/links/fractal` says what the server above refused: `waiting`, `removed`, `collision`, `credential`, `unavailable` or `other`. It is there while the state of the uplink is `denied`.
- `procedure.tls` in `GET /api/v1/links/fractal` says how the link encrypts its connections: `auto`, `files` or `off`. It never names a certificate file.
- `procedure.devices` in `GET /api/v1/links/fractal` lists the printers the server above may control while `parent_access` is `selected`. It holds only the printers you administer.
- `procedure.may_configure` in `GET /api/v1/links/fractal` says whether you have the rights that `accept`, `join`, `leave` and `access` need.

### Fixed

- An error message shows its whole first sentence instead of cutting it off after one line.
- A server that joins another one and accepts none answers `accepting: false` in `GET /api/v1/links`. It answered `true` because it also takes the nodes of its own printers.
- `GET /api/v1/links` reports no refusal when the server above cannot take a join request now. The `fault_code` is then `com.prusa.fractal/JOIN_UNAVAILABLE`, and the server asks again by itself.
