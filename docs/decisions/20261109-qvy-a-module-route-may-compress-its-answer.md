---
title: "ADR-20261109-qvy: a module route may compress its answer"
description: "Accept-Encoding reaches a module and Content-Encoding reaches the person, so a module may send its answer compressed, and the host never compresses it."
date: 2026-11-09
status: proposed
supersedes: []
amends: [ADR-20261028-7be, ADR-20261118-nnm]
tags:
  - adr
  - extensions
---
# ADR-20261109-qvy: a module route may compress its answer

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261028-7be](20261028-7be-a-module-route-sees-only-the-headers-the-host-passes.md) and [ADR-20261118-nnm](20261118-nnm-a-module-asks-the-operator-for-the-request-headers-it-reads.md)

The header lists of ADR-20261028-7be held back `Accept-Encoding` on the way in and `Content-Encoding` on the way out. A module could therefore never send a compressed answer. It never learned that the caller accepts gzip, and the host dropped the header that says a body is compressed. A module that lists queue lines, printers and prints sees such a list grow large. A compressed answer also stays further below the bound of one answer, `routesapi.MaxModuleBody`.

## rules

1. `Accept-Encoding` is one of the request headers every module gets, `manifest.DefaultRequestHeaders` of ADR-20261118-nnm. A module never asks for it under `routes.headers`.
2. An answer reaches the person with the headers of ADR-20261028-7be rule 2 and `Content-Encoding`.
3. The host relays the body of an answer as the module wrote it. It never compresses an answer and never decompresses one, so an answer is never compressed twice.
4. `Content-Length` stays behind, as before. The host's server counts the bytes it writes, so the length a person reads is the length of the compressed body.
5. A module chooses the encoding from `Accept-Encoding`. It answers `Vary: Accept-Encoding` on every answer of a route that compresses, so a cache keeps the two forms apart, and it gives each form its own `ETag`.
6. A call from one module to another passes `Accept-Encoding` under ADR-20261028-7be rule 4. A calling module that names it reads the body in the encoding the answer names.

## enforcement

`sdk/routesapi/headers_test.go` holds both lists to the new headers and to a `Content-Length` that stays behind. `TestAModuleCompressesItsAnswerForAClientThatAcceptsGzip`, `TestAModuleAnswersPlainToAClientThatDoesNotAcceptGzip` and `TestTheHostCompressesNoAnswerItself` in `internal/app/resourcehost` hold the HTTP mount to rules 1 to 4 over a real socket.

## rejected

| option | why not |
|---|---|
| the host compresses every module answer | see [the host compresses nothing](#the-host-compresses-nothing) |
| the host checks the encoding a module chose | an encoding the caller did not ask for fails for every client, and the module author sees it at once |
| pass `Content-Length` too | a module that compresses after it set the length sends a wrong one, and the server always counts right |

### The host compresses nothing

The host would spend its own CPU on the work of a module. A module that already compresses would need a way to say so. An answer that is already compressed, such as an image, gains nothing.
