---
title: Connect servers with Fractal
description: The API calls that put one server under another, for a script or an AI agent. Accept, join, approve, leave, and join again somewhere else.
audience: run
rewrite:
  describes: current
  implementedBy:
    - internal/transport/http/httpapi/linkprocedure.go
    - internal/transport/http/httpfault/links.go
    - internal/app/linkprocedure.go
    - internal/app/linksetup.go
    - internal/app/linkreport.go
    - internal/app/linkprobe.go
    - internal/app/linkrecipe.json
---

This page is for a script or an AI agent. A person opens **Fractal** in the
main menu instead. The two wizards there make the same calls and show what
to compare.

A Fractal network is a tree of servers. A server shows the printers of the
servers below it. You connect two servers with three calls: `accept` on the
server above, `join` on the server below, and `approve` on the server above.

## Before you start {#before}

You need on both servers:

- an account with the admin role on the organization and `configure_resource`
  on the kind `link`. To approve a server you need `operate_resource` on the
  link
- an API credential of that account with the scope `administer`. See
  [Mint a token with a scope](./scoped-credentials-and-app-pairing.md#mint)
- the Fractal release in `core.modules_local`. The shipped `config.yaml` names
  `/opt/modules/fractal`, a folder only the server image has. See
  [A server outside the image](#release)
- no link `fractal` in the configuration file. `declared_in_file` in the answer
  of `GET /api/v1/links/fractal` names the file that has one. Remove the block
  from that file and restart the server
- no other instance of the kind `link`, on or off. `accept` and `join` answer
  `LINK_OTHER_EXISTS` while there is one

The server below must reach these TCP ports on the server above. The server
below opens every connection, so it needs no open port itself:

| port | name | purpose |
|---|---|---|
| `4222` | `join` | a server below asks to join here |
| `7422` | `messages` | a server below keeps its connection open here |
| `8443` | `files` | a server below fetches the files of a print here |

In a container, publish all three on the machine that runs it. `procedure`
in the answer of `accept` lists the ports your server uses.

### A server outside the image {#release}

Without a release, the dry runs of `accept` and `join` answer
`core.validation/MODULE_NOT_OFFERED`, and the wizard says that this server has no
Fractal extension to install. Build a release from the source code:

```bash
make demo-modules
```

Then name its folder in the configuration file, and restart the server:

```yaml
core:
  modules_local:
    github.com/prusa3d/fractal-link: /path/to/prusa-connect/bin/demo-modules/extensions/fractal-link
```

`make demo` does both by itself.

## The variables of the examples {#variables}

The examples use `curl` and `jq`, and these variables:

```sh
ABOVE=http://hq.example.com:8080/api/v1/links/fractal
BELOW=http://workshop.example.com:8080/api/v1/links/fractal
AUTH_ABOVE="Authorization: Bearer $TOKEN_ABOVE"
AUTH_BELOW="Authorization: Bearer $TOKEN_BELOW"
JSON='Content-Type: application/json'
```

The link is always named `fractal`. Each call answers the whole link, and the
examples show the part you need. With `dry_run=true` a call makes every check
and writes nothing.

## 1. Accept servers on the server above {#accept}

`address` is the host name or the IP address the servers below use, with no
port. Run the check first, then the same call without `dry_run`:

```sh
curl -s -X POST "$ABOVE/accept?dry_run=true" -H "$AUTH_ABOVE" -H "$JSON" \
  -d '{"address":"hq.example.com"}' | jq .procedure
curl -s -X POST "$ABOVE/accept" -H "$AUTH_ABOVE" -H "$JSON" \
  -d '{"address":"hq.example.com"}' | jq .procedure
```

On a server without the Fractal module, the first call also lists what the
module asks for. The second call installs the module and grants all of it, so
read `install` before you continue:

```json
{
  "module": "github.com/prusa3d/fractal-link",
  "version": "1.0.0",
  "requests": {
    "permissions": ["observe", "operate", "read_storage"],
    "listen": [
      {"name": "files", "network": "tcp", "port": 8443, "why": "the servers below fetch the files this server shares over HTTPS"}
    ],
    "data": true
  }
}
```

A dry run of `join` answers `install` too. The second call answers:

```json
{
  "step": "not_configured",
  "may_configure": true,
  "address": "hq.example.com",
  "ports": [
    {"name": "join", "protocol": "tcp", "port": 4222, "purpose": "a server below asks to join here"},
    {"name": "messages", "protocol": "tcp", "port": 7422, "purpose": "a server below keeps its connection open here"},
    {"name": "files", "protocol": "tcp", "port": 8443, "purpose": "a server below fetches the files of a print here"}
  ],
  "container": false,
  "tls": "auto",
  "authority_fingerprint": "98:5B:E0:3F:77:31:66:4B:73:1E:E9:03:8C:33:5F:49:C2:7B:B6:2B:B7:42:43:8D:8E:79:4A:8F:AD:D6:97:59"
}
```

`not_configured` is right here. `step` is about the server above this one, and
this server has none. `authority_fingerprint` names the certificate authority
of this server. You compare it in the next step. `may_configure` says whether
your account may make the calls on this page, and `tls` is how this server
encrypts.

The wizard **Let servers connect** shows the same values at the step
**Connect a server**.

A person approves each new server. Send `"ask_first": false` to let every
server in that reaches the port.

Call `accept` again to change one value. What the request leaves out, such as
`ask_first` or `tls`, stays as it is. A change of `tls` is refused while servers
are below this one.

## 2. Join from the server below {#join}

The dry run connects to the server above and answers the fingerprint it sees:

```sh
curl -s -X POST "$BELOW/join?dry_run=true" -H "$AUTH_BELOW" -H "$JSON" \
  -d '{"address":"hq.example.com","name":"workshop"}' | jq .procedure
```

```json
{
  "step": "not_configured",
  "may_configure": true,
  "container": false,
  "tls": "auto",
  "parent_fingerprint": "98:5B:E0:3F:77:31:66:4B:73:1E:E9:03:8C:33:5F:49:C2:7B:B6:2B:B7:42:43:8D:8E:79:4A:8F:AD:D6:97:59",
  "parent_access": "view"
}
```

The dry run also checks that this server reaches the ports `messages` and
`files` of the server above. `LINK_PORT_UNREACHABLE` names the one that fails.
If the server above uses other numbers than `7422` and `8443`, send them as
`messages_port` and `files_port`. The wizard asks for the two numbers when this
check fails. The Fractal page of the server above shows them to its
administrator.

Read the fingerprint from the server above itself, and compare the two. If they
differ, stop: another machine may be answering at the address.

```sh
FINGERPRINT=$(curl -s "$ABOVE" -H "$AUTH_ABOVE" | jq -r .procedure.authority_fingerprint)
```

A person compares the two in the wizard **Connect to a server**, at the step
**Fingerprint**.

Then join, with the fingerprint from the server above:

```sh
curl -s -X POST "$BELOW/join" -H "$AUTH_BELOW" -H "$JSON" \
  -d '{"address":"hq.example.com","name":"workshop","parent_access":"view","fingerprint":"'"$FINGERPRINT"'"}' \
  | jq .procedure.step
```

```json
"joining"
```

`name` is the name of this server in the network. `parent_access` says what the
server above may do with the printers of this one:

| `parent_access` | the server above |
|---|---|
| `view` | sees the printers. This is the default |
| `all` | also controls every printer, with those you add later. You have to administer every printer of this server |
| `selected` | also controls the printers whose ids are in `devices` |

The step **Access** of the wizard asks the same.

A repeated `join` of the same address keeps `tls` and `parent_access` when the
request leaves them out. To change only `parent_access`, use
[`access`](#access).

### A server above that checks tokens {#token}

A server above with `accept.verification` set to `jwt` admits only a server
with a signed token. No call issues one. Open the Extensions page of the
server below, write the token to `join.credential` in the settings of the
Fractal extension, and join. `join` keeps the token, also when you join another
server above, and sends it there. `leave` removes it.

## 3. Approve on the server above {#approve}

Read the server below until `step` is `waiting_for_approval`:

```sh
curl -s "$BELOW" -H "$AUTH_BELOW" | jq '.procedure | {step, reason}'
```

```json
{
  "step": "waiting_for_approval",
  "reason": "waiting for an operator to approve this node"
}
```

The wizard waits at the step **Approval**, and shows the key fingerprint to
compare on the server above.

The server above lists it with the admission `pending`. Any machine can ask
under a name, so compare the two keys. Then approve it by its name and its key:

```sh
curl -s "$ABOVE" -H "$AUTH_ABOVE" | jq -c '.nodes[] | {id, admission, alive}'
KEY=$(curl -s "$BELOW" -H "$AUTH_BELOW" | jq -r .public_key)
curl -s -X POST "$ABOVE/nodes/workshop/approve" -H "$AUTH_ABOVE" -H 'Content-Type: application/json' \
  -d '{"public_key":"'"$KEY"'"}' -o /dev/null -w '%{http_code}\n'
```

```text
{"id":"workshop","admission":"pending","alive":false}
200
```

When another machine asks under that name now, the call answers
`LINK_REQUEST_CHANGED` and approves nothing. Without `public_key` the call
approves whichever machine asks. The server compares the key just before it
approves, so a request that is replaced in that moment is not seen. After you
approve, read `public_key` in the entry of the server to be sure.

While a server waits, `expires_at` in its entry says when the request leaves the
list. A server below that still runs asks again by itself and moves that time.

Read the server below again, about once a second, until `step` is `connected`.
It asks the server above again by itself, so this takes a few seconds.

| `step` | means | do |
|---|---|---|
| `not_configured` | there is no server above | join |
| `joining` | it is connecting | read again |
| `waiting_for_approval` | nobody has approved it yet | approve it on the server above |
| `connected` | it works | nothing |
| `unreachable` | the connection does not open, or it broke | read `reason`, then check the address and the ports |
| `refused` | the server above refuses this server | read `reason`. A removed name stays refused, so join with another `name` |

`refusal` beside `step` says what the server above answered:

| `refusal` | means | do |
|---|---|---|
| `waiting` | nobody has approved this server yet | approve it on the server above |
| `removed` | the server above revoked this server | join with another `name` |
| `collision` | another server there has the name | join with another `name` |
| `credential` | the server above did not accept the token | write a new one to `join.credential`. See [tokens](#token) |
| `unavailable` | the server above can take no server now | wait. This server asks again |
| `other` | something else | read `reason` |

## 4. Change what the server above may do {#access}

`access` replaces the choice of the join. It takes `parent_access` and
`devices`, and `parent_access` is required. Run it on the server below:

```sh
curl -s -X POST "$BELOW/access?dry_run=true" -H "$AUTH_BELOW" -H "$JSON" \
  -d '{"parent_access":"selected","devices":["'"$PRINTER"'"]}' | jq .procedure.parent_access
curl -s -X POST "$BELOW/access" -H "$AUTH_BELOW" -H "$JSON" \
  -d '{"parent_access":"selected","devices":["'"$PRINTER"'"]}' | jq .procedure.parent_access
```

```json
"selected"
```

`PRINTER` is the id of a printer on this server. Send every printer the server
above may control, because `devices` replaces the list before it. Read that
list first. It names the printers you administer:

```sh
curl -s "$BELOW" -H "$AUTH_BELOW" | jq '.procedure | {parent_access, devices}'
```

A person uses **Change what … may do**, which names the server above, on the page. The printers selected
now are ticked when it opens.

A call of `access` has these effects:

- The connection stays, and the module does not start again. With another
  `command_principal` than `node` in the settings of the link it does. `access`
  and `join` remove that setting, because a command from above would have the
  rights of the module. A dry run names it in `procedure.resets`. The page
  then names the setting and asks for **Save** once more.
- Control of every printer the new choice does not cover ends at once.
- New control starts at once when the servers are connected, and otherwise when
  they connect.
- A printer you name in `devices` is switched on again, even if a person had
  switched it off.
- `all` leaves a printer off that a person switched off under `all` or
  `selected`. After `view`, `all` switches every printer on.

To switch one printer on or off and leave the others alone, call
[`set-node-control`](./reference/api/grants.md#set-node-control) on the server
below. That holds until the next call of `access`, `leave` or a `join` of
another server. A printer you switched on this way and the new choice does not
cover is then switched off:

| you switched the printer | and then | the server above controls it |
|---|---|---|
| on | `access` with `view`, or `selected` without it | no |
| on | `access` with `all`, or `selected` with it | yes |
| off | `access` with `all` | no |
| off | `access` with `selected` and the printer in `devices` | yes |
| on | `leave`, or a `join` of another server | no |

## 5. Leave the network {#leave}

`leave` takes no body. Calling it twice is safe:

```sh
curl -s -X POST "$BELOW/leave" -H "$AUTH_BELOW" | jq .procedure.step
```

```json
"not_configured"
```

The server above no longer controls any printer of this server, also one you
switched on with `set-node-control`. It is told nothing. It still lists the
server, with `alive` set to `false`. The server keeps its key, so it can join
there again under the same name and needs no new approval.

If it will not come back, remove it on the server above. That server then
refuses the name, and nothing takes this back:

```sh
curl -s -X POST "$ABOVE/nodes/workshop/revoke" -H "$AUTH_ABOVE" -o /dev/null -w '%{http_code}\n'
```

## 6. Move to another server above {#move}

You do not have to leave first. Accept on the new server above, then repeat
steps 2 and 3 with its address and its fingerprint. Add `replace_place` to the
dry run and to the join:

```sh
curl -s -X POST "$BELOW/join?dry_run=true" -H "$AUTH_BELOW" -H "$JSON" \
  -d '{"address":"hq2.example.com","name":"workshop","replace_place":true}' | jq .procedure.parent_fingerprint
```

Without `replace_place` the server answers `LINK_HAS_PLACE`. The new server
above shows the printers as new devices.

## Error codes {#errors}

A refusal is a problem document. Branch on `code`, and read `params` for the
values:

```json
{
  "code": "core.resource/LINK_HAS_PLACE",
  "title": "This server already has a place in a network",
  "detail": "this server is at hq/workshop",
  "params": {"resource": "link:fractal", "place": "hq/workshop"},
  "retryable": false,
  "status": 409
}
```

| code | status | what is wrong | what to do |
|---|---|---|---|
| `core.resource/LINK_ADDRESS_UNKNOWN` | `422` | The name of the server above does not resolve to an address | Check the spelling of the name, or use the IP address of that server. |
| `core.resource/LINK_PORT_REFUSED` | `422` | The server above answers, and nothing listens on the port | Let other servers join on the server above. If it runs in a container, publish the port. |
| `core.resource/LINK_NO_ANSWER` | `422` | Nothing answered at the address of the server above | Check that the server above runs, that the address is right, and that no firewall blocks the port. |
| `core.resource/LINK_PORT_UNREACHABLE` | `422` | The join port of the server above answers, and another port a join needs does not work | `port` names it. Open or publish that port. If its number differs, send `messages_port` or `files_port`. |
| `core.resource/LINK_NOT_FRACTAL` | `422` | Something answers at the address, and it is not the join port of a Fractal server | Use the join port, which is `4222` by default. The web page has another port. |
| `core.resource/LINK_ENCRYPTION_DIFFERS` | `422` | One of the two servers encrypts the connection and the other does not | Use the same `tls` setting on both servers. `detail` says which of them encrypts. |
| `core.resource/LINK_CERTIFICATE_MISMATCH` | `422` | The certificate of the server above is not valid for the address, or not valid now | Use one of the names in `found`, or accept again under this address. Then compare the clocks. |
| `core.resource/LINK_AUTHORITY_NOT_PRESENTED` | `422` | The server above presents its certificate without the authority that signed it | Copy the certificate of that authority to this server and join with `tls` set to `files`. |
| `core.resource/LINK_AUTHORITY_NOT_TRUSTED` | `422` | The server above does not present the certificate authority this server was told to trust | Compare `found` with the fingerprint on the server above. Join only when they are the same. |
| `core.resource/LINK_HAS_PLACE` | `409` | This server already has a place in a network | `place` names it. To give the place up, send the request again with `replace_place`. |
| `core.resource/LINK_HAS_SERVERS_BELOW` | `409` | Other servers are connected below this one, so it cannot join or leave a network | `servers` names them. Revoke each of them here, then try again. One that left is still listed until you revoke it. |
| `core.resource/LINK_ENCRYPTION_IN_USE` | `409` | Servers below this one use its encryption, and a change would disconnect them | Leave `tls` out to keep it. To change it, revoke the servers in `servers` first. They join again under other names. |
| `core.resource/LINK_NOT_JOINED` | `409` | This server is under no other server, so `access` has nothing to change | Join first. `join` takes `parent_access` too. |
| `core.resource/LINK_OTHER_EXISTS` | `409` | This server declares another link, and it can be in one network only | `found` names it, also when it is switched off. Remove it, then try again. |
| `core.resource/LINK_REQUEST_CHANGED` | `409` | No server with the key you sent waits under this name | Read the link, compare the key of the request that waits now, and approve that key. |
| `core.resource/LINK_CHANGED` | `409` | Somebody else changed the link while the call ran, and their change stays | Read the link, check that your change still fits, and send the request again. |
| `core.resource/LINK_REVOCATIONS_NOT_KEPT` | `409` | This server revoked others, and the installed Fractal module would forget that | Install the release this server offers and switch the link off and on. Then send the request again. |
| `core.resource/LINK_FOLDER_NOT_WRITABLE` | `409` | This server cannot write the folder of its link certificates, which is beside the file `core.overlay` names | Let this server write to `folder`, or set `core.overlay` to a file on a volume it can write. Restart it and try again. |
| `core.resource/LINK_DECLARED_IN_FILE` | `409` | The link is declared in the configuration file of this server, which the API never writes | Change the link in `file` and restart, or remove its block, restart and try again. |
| `core.resource/LINK_DATA_ELSEWHERE` | `409` | The link keeps its key in a folder this server did not give it | Switch the link off, move its files to `folder`, set `data_dir` to it, and switch the link on. |
| `core.validation/MODULE_NOT_OFFERED` | `400` | No catalogue this server reads offers such a release for this server | Name the Fractal release in `core.modules_local`, then try again. |
| `core.internal/LINK_NOT_ANSWERING` | `503` | The link did not answer this request inside the budget, or answered something this server will not read | Try again if the link has just started. Otherwise read its log, then switch it off and on. |

A link whose certificate files are missing or not valid never starts, so it
answers `LINK_NOT_ANSWERING` each time. Renew the files, or call `accept` with
another `tls`. That call goes through while the files are broken. The servers
below then have to join again.

`core.validation/REQUEST_INVALID` with the status `422` means a member of the
request is wrong or missing. `location` names it.

[Error codes](./error-codes.md) has the full text of each code. The members of
each request are in the [API reference](./reference/api/resources.md#join-link).
