# Formlabs driver

This driver shows a Formlabs resin printer in Prusa Connect beside the Prusa
printers. It was written against a Form Studio 1, and other Formlabs printers
that PreFormServer lists should work the same way. The design is
[ADR-20261218-ttd](../../docs/decisions/20261218-ttd-a-formlabs-printer-is-read-through-preformserver-by-a.md).

It monitors. It does not start, pause or cancel a print.

## What you see

| Formlabs says | Prusa Connect shows |
|---|---|
| Ready | Idle |
| Printing | Printing, with the time left and the progress |
| Printing, and the Dashboard says Pausing or Paused | Paused |
| Printing or Not ready, and the Dashboard says Waiting for Resolution | Needs attention, and the print stays open |
| Not ready, after a print | Finished, clear the platform, and the print is recorded as finished |
| Not ready, after a print the Dashboard says was aborted | Stopped |
| Not ready, with no print before it | Needs attention |

The Formlabs Dashboard shows a printer as Idle whenever it does not print, also
while parts are still on the platform. This driver shows Idle once the printer
itself says Ready, which is after the platform was cleared.

With the Local API alone the progress is an estimate from the time elapsed and
the time left, shown once the driver has seen the print start. With the
Dashboard it is the layer being printed out of the layer count, and the print
carries its name.

When the printer reports new firmware, the server connects to it again, and
the printer's page shows the new version. The printer is offline for a few
seconds while this happens. If a print is on the platform, it happens once that
print has ended.

The tank, the resin and each cartridge are in the printer's state under
`/formlabs/`. The amount of resin used is what the printer last reported, and
a Form Studio 1 updates it after a print rather than during one.

## Profile

`profiles.json` is the driver's capability profile for the Form Studio 1, from
firmware 1.0.0. The host loads it through `connectorapi.ShipsProfiles`. Another
Formlabs model works without a profile and shows a notice that no profile
covers it, until a row for it is added to that file.

## Set it up

1. Run PreFormServer on a computer on the printer's network. It is Formlabs'
   own download. The computer that runs Prusa Connect is simplest:

   ```powershell
   cd C:\PreFormServer
   .\PreFormServer.exe --port 44388
   ```

   `deploy/windows/preformserver-autostart.ps1` starts it at every sign-in.

2. Declare the driver in the server's configuration. The Windows installer's
   server reads `C:\ProgramData\PrusaConnect\config\config.yaml`.

   > [!IMPORTANT]
   > With no connector declared, the server mounts the Prusa connector on its
   > own. Once any connector is declared it mounts only those, so declare
   > `xbuddy` too or the Prusa printers stop connecting.

   ```yaml
   core:
     connectors:
       xbuddy:
         type: xbuddy
       formlabs:
         type: formlabs
   ```

   Restart the service: `Restart-Service PrusaConnect`.

3. Add the printer as an endpoint. The web app has no form for a printer the
   server dials yet, so this is one API call. Create an API credential with
   the administer scope on the credentials page, then in PowerShell:

   ```powershell
   $token = 'the credential'
   Invoke-RestMethod -Method Put http://127.0.0.1:8080/api/v1/connector-endpoints/form-studio `
     -Headers @{ Authorization = "Bearer $token"; 'If-None-Match' = '*' } `
     -ContentType application/json `
     -Body '{"connector": "formlabs", "address": "http://127.0.0.1:44388", "enabled": true}'
   ```

   With more than one real printer on PreFormServer, name one in the options:
   `"options": {"printer": "FormStudio1-ExampleDevice"}`. The serial name is
   on the printer's screen and in PreFormServer's device list.

## Add the Dashboard

The Dashboard adds the print's name, its real id and its layers. It needs the
printer online and registered to your Formlabs account.

1. In the Formlabs Dashboard, open Developer Tools and create an API client.
   Keep its client id and client secret.
2. Add them to the connector's config block and restart the service:

   ```yaml
       formlabs:
         type: formlabs
         config:
           dashboard_client_id: "your client id"
           dashboard_client_secret: "your client secret"
   ```

The secret is declared as one, so the API never returns it and the server
never logs it.

With the Dashboard, a print shows on the printer's page once it has the
Dashboard's id. A print that was already running when the server started takes
its id when the Dashboard first answers, usually within seconds.

The Dashboard also gives these, under `/formlabs/` in the printer's state:

| path | what it is |
|---|---|
| `previous/name`, `previous/outcome`, `previous/finished_at`, `previous/volume_ml`, `previous/layer_count` | the print before the one on the printer, and the resin and layers it used |
| `temperature` | the printer's temperature in degrees Celsius |
| `build_platform`, `dashboard/ready_to_print` | what is on the build platform, and whether a print can start |
| `dashboard/last_ping` | when the printer last reached Formlabs |
| `tank/name`, `tank/print_time_s`, `tank/first_fill` | the tank's name, how long it has printed, and when it was first filled |
| `cartridges/<id>/slot`, `name`, `empty` | each cartridge's slot and name, for a cartridge PreFormServer also lists |
| `events` | the newest five events of the last day, newest first |

A path the printer has no reading for is left out. A Form Studio 1 on firmware
1.1.1 sends the print before, and no temperature, tank, cartridge or event.
A print run of status ERROR ends as unknown, because a Form Studio 1 reports
some finished prints that way.

### Print pictures

With the Dashboard, the printer has a Files tab with one read-only storage,
`dashboard`. It lists the 20 newest print runs by name, and opening one shows
Formlabs' picture of the print. The print on the printer is its run on that
storage, so its picture also shows on the job card. Pictures come from a
signed Formlabs link that needs no token, so the driver sends none. Each is
downloaded once and kept in memory. Without the Dashboard the printer has no
Files tab. [ADR-20261220-372](../../docs/decisions/20261220-372-a-formlabs-print-s-picture-reaches-the-page-through-a-read.md)
has the rules.

## Add the website API (pre-release)

A Form Studio 1 on firmware 1.1.1 tells the Dashboard's Web API about a print
only once it is over. While it prints, the page has no name and no picture.
The Formlabs website has its own API, which the Dashboard page in a browser
reads, and it has the running print. This option reads that API too.

> [!WARNING]
> Formlabs does not document this API and may change it at any time. It signs
> in with your Formlabs website login, so the password is in the config file.
> It is off by default.

It needs the Dashboard API client above. Add three keys and restart the
service:

```yaml
    formlabs:
      type: formlabs
      config:
        dashboard_client_id: "your client id"
        dashboard_client_secret: "your client secret"
        website_api: true
        website_email: "you@example.com"
        website_password: "your Formlabs password"
```

The password is declared as a secret, like the client secret: the API never
returns it and the server never logs it. The driver signs in at the first
print after the server starts, keeps the token in memory, and signs in again
before the token ends, which is after 90 days. A refused sign-in is tried
again after 30 minutes. If you sign in to Formlabs with Google or another
single sign-on, this option does not work.

While a print runs, the website API is asked once every `dashboard_interval`.
`/formlabs/website/reachable` in the printer's state says whether it answered.
If it stops answering, the printer shows what the Web API gives, and the log
says "the Formlabs website API did not answer". To stop it, set
`website_api: false` or remove the three keys.
[ADR-20261221-pyw](../../docs/decisions/20261221-pyw-a-formlabs-printer-may-also-be-read-through-the-website-s.md)
has the rules.

## Settings

| key | default | what it does |
|---|---|---|
| `timeout` | `10s` | how long one request to PreFormServer or the Dashboard may take |
| `poll_interval` | `10s` | how often PreFormServer is asked, at least `2s` |
| `dashboard_client_id` | none | the Dashboard API client, empty reads no Dashboard |
| `dashboard_client_secret` | none | its secret |
| `dashboard_interval` | `1m` | how often the Dashboard is asked about each printer, at least `30s` |
| `dashboard_events_interval` | `1m` | how often the Dashboard's events for each printer are read, at least `30s` |
| `dashboard_url` | `https://api.formlabs.com` | the Web API, changed only for a test server |
| `website_api` | `false` | pre-release: also read the running print from the Formlabs website's own API |
| `website_email` | none | the Formlabs website login `website_api` signs in with |
| `website_password` | none | its password |

The Web API allows 1500 requests an hour for each user. Each printer costs
one request every `dashboard_interval` and one every
`dashboard_events_interval`. While it prints, it costs one more a minute for
its run list, read sooner until the running print is in it. At one a minute
each, one account covers 8 printers.

A Form Studio 1 on firmware 1.1.1 leaves its running print out of the printer
answer, and out of every run list, until the print is over. The driver then
names the ended print from the run that ended within 15 minutes of it, or of
the end the printer last predicted while it printed. Its row in History takes
that name and picture. This works while the print is
still on the printer: a platform cleared before the run is listed leaves the
print unnamed. While it prints, the page shows the time left and the progress
PreFormServer gives. [ADR-20261220-yqp](../../docs/decisions/20261220-yqp-an-ended-print-that-has-no-name-takes-the-name-it-is-given.md)
has the rules.

| endpoint option | what it does |
|---|---|
| `printer` | the printer's serial name or IP address, needed when PreFormServer lists more than one |
| `dashboard_serial` | the printer's serial on the Dashboard, when it is not the serial name |

## When it goes wrong

| what you see | why, and what to do |
|---|---|
| `PREFORMSERVER_UNREACHABLE` | PreFormServer is not running, or the address is wrong. Start it and check the address |
| `PRINTER_NOT_FOUND` | the printer is off or not on the network, or PreFormServer lists more than one printer and the endpoint names none |
| the printer goes offline after a minute | PreFormServer stopped answering. The server dials again on its own |
| no print name | the Dashboard is not configured, or the printer is not on your account |
| "dashboard_client_id and dashboard_client_secret were not accepted" in the log | copy both again from Developer Tools on the Dashboard, with no space before or after, or make a new API client |
| "website_email and website_password were not accepted" in the log | sign in at dashboard.formlabs.com with the same email and password to check them, then restart the service |

## Test it

```sh
go test ./...
```

The tests run the published conformance suite and replay a real print. The
fixtures in `testdata/` were read from a Form Studio 1 on 2026-12-18 over 2
hours, with the printer's name, tank, cartridge and address replaced.
