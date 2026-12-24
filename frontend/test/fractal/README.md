# Fractal tests

Browser tests over trees of Connect servers joined by Fractal, each server in a
container with simulated printers.

## Running

- `make fractal-check` runs every suite.
- `make fractal-check SUITE=printers,files` runs only the suites you name.
- `PCL_FRACTAL_KEEP=1` leaves the trees up after the run. Find where a server
  answers with `docker compose -p prusa-connect-fractal-<suite> port fractal-hq 8080`.
- `make fractal-up` starts a tree for a person to use in a browser, on fixed
  ports from 18300 and with nothing set up. `make fractal-down` removes it.
- `scripts/conctl.sh` does from the command line what the pages do not offer
  yet.
- `PCL_SERVER_DOCKERFILE=docker/server/Dockerfile.dev` builds the server image
  from the faster file for local development. CI builds from the official one.

## How the tests are built

- **Hybrid.** Setup and checks go over the API (`servers.ts`). Only the step a
  test is about is clicked in Chromium.
- **Tree.** A tree is described in `trees/<name>.ts`: its compose file,
  servers, sites, probes, and `prepare()`, which does what a person does before
  the tests begin.
  - `basic`: `hq → brno → zabovresky`, `hq → praha → vinohrady (started by a
test)`.
  - `setup`: `hq` and `brno`, with no Fractal module and no link. It is `basic`
    with `docker/fractal-fixture/fractal-fixture.setup.yml` on top.
- **Compose file.** Each tree has a fixed compose file in the repository.
  Nothing generates it. For `basic`:
  - `docker-compose.fractal.yml` only includes the two files below;
  - `docker/fractal-fixture/fractal-fixture.yml` defines the servers, printers,
    routers with their rules, probes and site networks;
  - `docker/fractal-fixture/fractal-fixture.local.yml` sets the host ports.

  At run time each suite starts the same file under its own compose project.
  The harness sets every `FRACTAL_<SERVER>_PORT` to `0`, so Docker picks free
  ports.

- **Suite.** A suite is a folder in `suites/` whose `suite.ts` names its tree.
  You choose a suite to run, never a tree. Keep its name short: Docker names
  a container `prusa-connect-fractal-<suite>-<service>-1`, and a router finds
  its site by that name in DNS, where one label takes at most 63 characters.
- **One tree per suite.** Each suite gets its own tree, under the compose
  project `prusa-connect-fractal-<suite>`, on free host ports. The suites run
  in parallel.
- **Order.** The files of one suite run in parallel over the same tree. Cases
  that depend on each other stay in one file, where they run in order.
- **Startup.** `global-setup.ts` builds the images once, then starts and
  prepares the trees of all the selected suites at the same time.
- **Firewall.** Each site sits behind a router, `fractal-router-<site>`. Only a
  child may open the Fractal ports of its parent: NATS on 4222 and 7422, files
  on 8443. Everything else is dropped and logged (`fence denied`). Most suites
  require that nothing was dropped.
- **Printers of a test** (`printers.ts`). A test starts its own printer
  simulator with `startPrinter(tree, server, {memory})`, a `compose run` of
  the printer service of the server's site.
  Without memory, which is the default, the printer forgets its token when it
  stops. Also `powerOff`, `powerOn`, `factoryReset` and `removePrinter`.
- **Naming.** The helpers rely on the service names `fractal-<server>`,
  `fractal-router-<site>`, `fractal-probe-<site>` and
  `fractal-printer-in-<site>`.
- **Account.** Every server is set up with the account `test` / `tttttttt`.

## What is tested now

- **below:**
  - hq lists the printers of the servers below once each, under the path of
    their server;
  - the filter of a server selects it and the servers below it;
  - the Printers page of hq shows each of them with that path.

- **growth:**
  - hq holds the state of every printer under the right path;
  - a printer approved on the brno page reaches hq;
  - vinohrady joins praha and hq learns of its printer.
- **borders:**
  - every connection opened down the tree is dropped and logged;
  - a server below reaches only the Fractal ports of the server above.
- **files:**
  - hq shares a folder;
  - zabovresky, two levels below, prints a file from it in the browser;
  - the router counters show that the whole file crossed both borders over
    Fractal.
- **setup:** over the API alone, with no browser:
  - accept, join and leave install the module and connect two servers, and a
    dry run writes nothing;
  - a wrong address, a wrong fingerprint and a second join are refused, each
    with its code;
  - a server that left joins again with the same key, without approval.
- **printers:**
  - a printer with memory comes back after a restart as the same device,
    without approval;
  - a printer without memory, or after a factory reset, asks to register
    again.

## Not tested yet

- Admitting a server by clicking in the UI (a `todo` in growth). The Fractal
  hierarchy page does not exist yet.
- Wide and large trees, and Farm mode.
- Outages:
  - between servers, via `fence add deny`;
  - of a printer's network, which needs the printers behind the router.
- TLS for files.

## Adding things

- **A new suite:** a folder in `suites/` with a `suite.ts` and its tests.
  `vitest.config.ts` finds it on its own.
- **A new tree:**
  1. Add a compose file that follows the naming above.
  2. Make each server's host port a variable.
  3. Describe the tree in `trees/<name>.ts`.
