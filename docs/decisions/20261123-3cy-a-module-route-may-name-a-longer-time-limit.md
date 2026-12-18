---
title: "ADR-20261123-3cy: A module route may name a longer time limit"
description: "An operation in a module's OpenAPI fragment may name its own time limit, up to 50 seconds, and the host holds a call to that route to it instead of the instance's ten seconds."
date: 2026-11-23
status: proposed
supersedes: []
amends: []
tags:
  - adr
  - extensions
  - sdk
---
# ADR-20261123-3cy: A module route may name a longer time limit

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md)

The host holds every call into a module to the instance's call time limit,
which is ten seconds. A route that waits on a printer cannot answer inside
it. A move of the bed and a printer that finishes a short G-code run both
take longer. Such a module had to answer at once and make its client ask
again in steps shorter than ten seconds. Each client then carried the same
loop.

## rules

1. An operation in a module's OpenAPI fragment may carry
   `x-timeout-seconds` (`routesapi.TimeoutExtension`): a whole number of
   seconds from 1 to 50 (`routesapi.MaxRouteTimeout`).
2. `routesapi.ParseFragment` refuses any other value, so `routesapi.Describe`
   refuses it where the module is built and the host refuses it at launch.
3. A call to a route is held to the limit its operation names, or to the
   instance's call time limit where that is longer. A call to any other
   route is held to the instance's call time limit, as before. A staged
   route takes the longer of the limit it names and the budget of its
   staged body. The rule is the same for a request through the module's
   mount and for a call another module makes with `routes.call`.
4. A request matches an operation by its method and its path relative to
   the mount. A `{parameter}` segment matches one segment that is not empty.
   Where two paths match, the one with more fixed segments wins.
5. The limit is read from the fragment the running child shipped, so a
   restart with a new fragment changes it.
6. Everything else the host applies to a call stays: the breaker, the
   concurrent call slots and the timeout error, which names the limit that
   expired.

## enforcement

`TestAnOperationNamesItsOwnTimeout` and `TestAFragmentTheHostCannotPublishIsRefused`
in `sdk/routesapi` hold rules 1, 2 and 4. `TestTheMountReadsTheBudgetAnOperationNames`
in `internal/app/resourcehost` holds rules 3 and 5.
`TestCallWithinTakesTheLongerBudget` in
`internal/extension/supervisor` holds rule 6.

## rejected

| option | why not |
|---|---|
| a key in `module.yaml` | see [why not module.yaml](#why-not-moduleyaml) |
| one limit for the whole instance, set by the operator | the module knows which route waits, and every other route would lose its ten seconds |
| no upper bound | the HTTP server stops writing an answer 60 seconds after it read the request |
| a limit longer than the HTTP request budget, which the core's own routes take | a module route takes no request budget. Its time limit is the only one that ends the wait |

### Why not module.yaml

The manifest of a module that runs a process is not kept after install, so a
key there would need a copy in every declaration the install writes. The
fragment ships with each start and already names every route, so a limit
written beside its route cannot name a route the module does not serve.
