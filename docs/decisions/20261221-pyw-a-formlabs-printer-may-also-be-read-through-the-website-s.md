---
title: "ADR-20261221-pyw: A Formlabs printer may also be read through the website's own API"
description: "An operator may switch on a second, undocumented Formlabs source with a website login, so a Form Studio 1 print has its name, layers and picture while it runs; it is off by default and only adds to the documented Web API."
date: 2026-12-21
status: proposed
supersedes: []
amends: [ADR-20261220-yqp]
tags:
  - adr
  - devices
---
# ADR-20261221-pyw: A Formlabs printer may also be read through the website's own API

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md) | Amends [ADR-20261220-yqp](20261220-yqp-an-ended-print-that-has-no-name-takes-the-name-it-is-given.md)

A Form Studio 1 on firmware 1.1.1 does not tell the documented Formlabs Web
API about a print until it is over. The Formlabs Dashboard page in a browser
shows the running print anyway, because it reads another API: the website's
own, under `/printernet/v1/` on api.formlabs.com. That API takes a token from
a person's website login, and refuses the token of a Dashboard API client.

This was read on 2026-12-21, five minutes into a print. The website API
answered the printer with its running run: the name, layer 13 of 980, the
run id and the picture. In the same minute the Web API answered
`current_print_run: null`. The website signs in with an OAuth password grant
at `/o/token/`. The client id and secret it sends are named in its own page
script, and the token it gives lasts 90 days.

ADR-20261220-yqp rejected this API because it is not documented, takes a
person's login, and may change without notice. All three are still true. The
operator decides to take that risk, so it is a switch, and it is off unless
the operator turns it on.

## rules

1. The Formlabs driver reads the website API only when its config sets
   `website_api: true`. It then needs `website_email`, `website_password`,
   `dashboard_client_id` and `dashboard_client_secret`, and refuses to start
   without them. With `website_api` off, a written login is not read.
2. The website API only adds to the Web API. It is asked once a Dashboard
   interval while PreFormServer says a print is on. It is asked only when the
   Web API's answer has no running run, or no picture for it. Its run
   takes the place of a missing one, or gives a run with the same id its
   picture. A failed answer leaves the Web API's answer as it was.
3. The driver finds the website's client in the Dashboard page and its
   scripts each time it has no working client, so a client that Formlabs
   replaces is found again. It reads scripts only from the page's own host
   and from hosts under `formlabs.com`, over the scheme of the page.
4. The password is sent only to the token address, and is never logged or
   written to the state tree. The token is kept in memory only, used until 24
   hours before the end its JWT states, and replaced once when the website
   refuses it.
5. A sign-in Formlabs refuses is not tried again for 30 minutes.
6. `/formlabs/website/reachable` says whether the website API answered last.
   It is written from the first print after the server starts.

## enforcement

`drivers/formlabs/website_internal_test.go` holds the rules against a fake
website. `TestTheWebsiteKeysAreCheckedTogether` holds rule 1.
`TestASessionNamesARunningPrintFromTheWebsite` holds rules 2 and 6: a print the
Web API leaves out takes its name, its run id and its picture path from the
website. `TestAScriptOnAnotherHostIsNotRead` holds rule 3.
`TestAWebsiteTokenRefusedEarlySignsInAgainOnce` and
`TestALoginNearItsEndIsRenewed` hold rule 4, and
`TestAWrongPasswordIsNotSentAgainAtOnce` holds rule 5.

## rejected

| option | why not |
|---|---|
| keep only the 90-day token, not the password | a driver has no place of its own to write, so a token is lost at every restart |
| write the website's client id and secret into the driver | Formlabs can replace them, and the driver would stop signing in until a new release |
| read the website API instead of the Web API | it may change without notice, and an operator who does not switch it on keeps everything the Web API gives |
| sign in with the login the Formlabs page uses in a browser | the page's sign-in also has a code flow for single sign-on, which needs a browser |
