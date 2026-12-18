# PrusaSlicer 2 Connector

This module lets PrusaSlicer 2.4 and later send a print to each printer of
this server, the way it sends one to a printer with PrusaLink. PrusaSlicer 2
does not know a Prusa Connect server, and the cloud mode of PrusaSlicer 3 is
the job of [prusaslicer3-connector](../prusaslicer3-connector/README.md). Here each
printer of this server gets an address of its own, and PrusaSlicer talks to
that address as if it were the printer.

It is set up for each printer, not for the server. Each printer has its own
address, and its own PrusaSlicer 2 Connector card with the steps, the API key
and Save to storage. The card is on the printer's page, on its Printer tab,
under the Connection card. The largest upload is set for the whole server, on
the extension's Uploads tab under Settings, Extensions.

## Setting it up in PrusaSlicer

1. Open the printer's page on this server. On its Printer tab, under the
   Connection card, the PrusaSlicer 2 Connector card shows the address and the button
   **Create an API key**.
2. In PrusaSlicer, click **Add physical printer** next to the printer profile.
3. Set **Host Type** to PrusaLink and paste the address into
   **Hostname, IP or URL**. It looks like
   `http://192.168.1.20:8080/api/v1/modules/<namespace>/printers/<id>/`.
4. For an HTTPS address with a certificate the setup wizard made, PrusaSlicer
   must trust its root certificate. On Linux, set **HTTPS CA file** to
   `prusa-connect-ca.crt`, the PEM file the wizard offers for download, or to
   `config/config.d/certs/ca.crt` from the server. On Windows and macOS,
   PrusaSlicer has no such field and uses the certificates of the system, so
   add that file to the system. A DER file fails here with error 77,
   "Problem with the SSL CA cert".
5. Set **Authorization Type** to API key and paste the key.
6. Click **Test**. **Upload and Print** then sends the file to the printer
   and starts it, and **Upload** puts it on the printer without starting it.

One key works for every printer its person may operate, so a person with
several printers adds one physical printer for each and may paste the same
key into each. The key is an API credential of this server with the operate
scope. It is listed under **Settings**, **API credentials**, where the person
revokes it.

PrusaSlicer's **Browse** button looks only for OctoPrint on the network, so it
finds no printer of this server. The person pastes the address.

PrusaSlicer's **Physical printer** tab opens the address in a web view and
sends no API key with it. The core answers that tab with a short page that
names this extension, with its summary.

## The requests

Every path is under the module's mount,
`/api/v1/modules/<namespace>/printers/{printer}/`. PrusaSlicer adds the
PrusaLink path to the address the person pasted, and sends the key in
`X-Api-Key` on every request. The core resolves the person from the key before
the module runs, and refuses a request with no key or an unknown one with 401.

| request | PrusaSlicer sends it | the module answers |
|---|---|---|
| `GET api/version` | on **Test**, and before each upload | `api`, `text: PrusaLink`, the printer's name and `upload-by-put: false`, or 404 |
| `GET api/v1/storage` | before the upload dialog | one storage, `/local`, never read-only and never full |
| `POST api/files/local` | every upload, with the file in a form and the folder in `path` | 201. With `print=true` the printer starts the file, and without it the file only lands |
| `PUT api/v1/files/local/{name}` | other PrusaLink clients, with the file as the body | the same, with `Print-After-Upload: ?1` in place of `print=true`. It takes no folder |

The version answer says `upload-by-put: false`, so PrusaSlicer 2.6 and later
send a form like the older releases do. A PUT address with a folder in it has
more segments than the route, and the core would refuse a large file there at
1 MiB. The form keeps the folder out of the address. PrusaSlicer reads the
answer before each upload, so a change takes effect on the next one.

The version answers 404 when the printer is not there or the person may not
see it, so **Test** fails on a wrong address.

The host writes the body of both upload routes to the module's data folder
before the module runs, so a file of hundreds of megabytes costs the module no
memory. The form is unpacked into a second file there, so an upload needs
twice its size on disk while it runs. The operator approves the limit at install, 1024 MiB as the module
asks, and may change it on the extension's Uploads tab.

### The folder

PrusaSlicer's upload dialog has one name field. A person types the folder in
front of the file name with forward slashes, such as `plast/petg/benchy.gcode`.
The file goes into that folder of the printer's USB drive, at any depth. The
module takes a backslash for a slash, because PrusaSlicer on Windows can write
one. The folder never reaches
a path on this server: Save to storage keeps the file flat in its own folder.

The module does not create the folder, which needs the right to send the
printer commands. When a folder is named it asks the printer whether it holds
it, through `core-device.files`, before anything is moved or saved. What the
server already holds of the folder is enough, so repeated uploads do not make
the printer read it again. Otherwise the printer is asked for at most 15
seconds. A printer that is busy, offline or denied keeps its present answer.
Any other failure, or an answer that is not a folder, is a 409. The core does
not say why a listing failed, so the message does not claim the folder is
missing. When the 15 seconds run out, or the read ends unfinished, the upload
gets the busy 409 and nothing is sent. The read holds the printer's one
command slot, so a send now would wait behind it and reach the accept
bound. The core goes on with the read, and a retry finds the folder held. A
folder the printer refuses to open is named in the 409 before any transfer
starts. An upload with no folder asks nothing.

### Upload and Print

The module checks the name, asks the core whether the person may operate the
printer, and checks that the printer is idle, ready, finished or stopped. It
then moves the file into its print folder and asks the core to send it to the
printer's USB drive and start it. PrusaSlicer always asks to overwrite, and
the printer keeps the file it has. So a printer that holds a file of that
name already gets the new one under a numbered name, such as
`benchy[1].gcode`. The core picks it, as for a copy from this server's pages.

The answer comes once the printer has taken the file, so a 201 means the
printer accepted it. The module waits for that for what is left of 55 s since
the request began, and never less than 10 s. The printer may refuse the file,
for example for want of room, or not answer in that time. The answer is then
a 409 with a text, and the core stops the transfer so nothing prints. A try
after that is safe. A failure after the printer took the file, such as the
transfer breaking, is not in the answer. The printer's own screen shows it.

A file the printer already holds from this server opens no transfer, so there
is nothing for it to accept. The call then waits for the start command, which
cannot be taken back, and it may outlast the 55 s.

The wait also ends when the request that carries it ends, as far as the server
notices. A request that PrusaSlicer drops, or that the route's own time limit
cuts, stops a file the printer has not accepted yet, so nothing prints behind
an error. A file the printer accepted goes on.

Two cases leave an upload that shows an error while the print starts:

- a proxy in front of the server that cuts a request in under 60 s. It keeps
  its own connection to this server open, so the server never sees the request
  end
- another open request of the same person to this connector, such as a second
  upload, which keeps the wait alive until it ends too

A server that does not know `accept_within_ms` answers at once, when the
transfer has opened, as before, so the 201 then says less.

A print the core refuses before the printer starts reading the file leaves
nothing behind. After any other failure, such as PrusaSlicer going away
mid-call, the printer may be reading the file, so it stays until the sweep.

A refusal is JSON with a `title` and a `message`, and PrusaSlicer shows both:

| status | when |
|---|---|
| 400 | the name or the folder holds a character a printer refuses, or the target path is too long, or the file is empty |
| 400 | a folder segment is empty, is `.` or `..`, or ends in a dot or a space |
| 403 | the key lacks the operate scope, or its person may not operate the printer or write into the Save to storage storage |
| 404 | no such printer or storage |
| 409 | the printer is not ready to print, refused the file, did not answer in time, or the printer or the server is busy |
| 409 | a folder read took over 15 seconds or ended unfinished. Try again |
| 409 | the Save to storage folder holds every free name |
| 409 | the printer could not open the folder, which may be missing |
| 415 | the file is not `.gcode` or `.bgcode` |
| 503 | the module is starting, the Save to storage storage is gone, or the module failed and logged why |

The printer downloads the file from the module's print folder. The core
removes it from there once it landed, and a file the core did not remove is
swept after a day. The copy on the printer's USB drive is the printer's own
and stays.

### Upload

The file goes to the printer's USB drive the way Upload and Print sends it,
under a numbered name beside a file of that name, and nothing starts. The
printer may be busy, as with PrusaLink. The answer waits for the printer to
take the file, as for Upload and Print. The core removes the file from the
print folder once it landed.

### Last seen

The card says when PrusaSlicer last reached the printer here, to the minute,
or that it has not yet. PrusaSlicer holds no connection open. It asks on
**Test** and before each upload, so the card shows the last of those and not
whether the slicer is open now. The time survives a restart of the server.

### Save to storage

The printer's card on its Printer tab has the same Save to storage switch as
a file dropped on the printer's page. It is one setting for the printer, and
it applies to every upload from PrusaSlicer to it, whoever sends it. A person
who may operate the printer turns it on and picks the storage and folder.
Without the `operate` check the module cannot tell who that is, so nobody may
change the setting.

With it on, each upload to that printer, with or without a print, is written
there as the person whose API key sent it. It goes to the printer from there,
and the copy stays on this server. A file of that name already in the folder
stays, and the upload is saved beside it as `name[1].bgcode`. Two uploads
of one name in the same moment may still find the same free name, and then
one replaces the other on this server. On the printer both stay. A file
saved this way stays in the storage even when the printer then refuses it,
so sending it again saves it beside the first as `name[1]`. A person who may
not write into that storage gets 403, and a storage that is gone gets 503. So
a storage only some people may write to blocks the uploads of the others.
Off, the file is deleted here once it landed.

## What the operator approves at install

- the data folder, for the staged bodies and the print folder
- the `operate` check, so a person who may only view a printer is refused
  before the printer is asked
- the two staged upload routes, with their limit. The form route now carries every upload from PrusaSlicer, so removing it stops them
- the `Print-After-Upload` header, which the module requires. Without it,
  Upload and Print would put the file on the printer and still report a
  print. So the server does not start the module until the operator grants
  the header

## Building and checking it

`make -C extensions check EXT=prusaslicer2-connector` lints the Go half, builds
both halves, installs the release into a demo server over HTTP and over HTTPS
and drives it with `scripts/e2e` the way PrusaSlicer 2 does. `make test` in
this folder runs the Go tests alone.
