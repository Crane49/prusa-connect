---
title: "ADR-20261227-bkh: A tray icon opens Prusa Connect on Windows"
description: "On Windows a small program beside the service shows an icon in the notification area, opens the web app in a window with a taskbar identity of its own, and starts or stops the server."
date: 2026-12-27
status: proposed
supersedes: []
amends: []
tags:
  - adr
---
# ADR-20261227-bkh: A tray icon opens Prusa Connect on Windows

<!-- nav:related -->
> [!NOTE]
> Index: [decisions](README.md)

On Windows the server is a service
([ADR-20261125-jqp](20261125-jqp-prusa-connect-runs-as-a-windows-service-that-an-installer.md)).
A service has no window and may not show an icon. `prusa-connect-window.exe`
runs for the person who is signed in instead. It shows an icon in the
notification area of the taskbar, which is also called the system tray, and
opens the web app from there.

## rules

1. The program is a client of the service. Closing it, or the window it opened,
   never stops the server.
2. The window is an app window of Edge or Chrome: the web app without tabs, an
   address bar or browser buttons. The person's default browser is used when it
   is one of the two, because they are signed in there. Without either, the
   default browser opens.
3. One window is kept. A second request brings it forward.
4. The window has the AppUserModelID `PrusaConnect.Window`, and the installer
   gives the shortcuts the same one. The two browsers name an app window after
   its address without the port, so every web app on `localhost` would share
   one taskbar button.
5. The program finds the port by itself. It reads which ports the process of the
   service listens on, and asks each one for `/api/v1/health`. It never reads
   the configuration, because only administrators may read the data folder.
6. The program runs with the rights of the person. To start, stop or restart the
   service it runs itself again as an administrator, and Windows asks the person
   each time.
7. One program runs per signed-in person. A second start opens the window of the
   first.
8. The installer starts the icon for each person at sign-in, without a window. A
   person turns that off for themselves in the menu of the icon.
9. The installer closes the program before an upgrade or an uninstall.

## enforcement

| rule | gate |
|---|---|
| 3, 4, 5, 8 | the tests in `cmd/prusa-connect-window`, which `.github/workflows/windows.yml` runs on Windows with a real browser |
| 7, 8, 9 | `.github/workflows/windows.yml`, which installs the MSI, starts the program twice and uninstalls it |

Rules 1, 2 and 6 have no gate, and a reviewer checks them on a Windows computer.

## rejected

| option | why not |
|---|---|
| an icon from the server itself | Windows runs services in a session without a desktop, so nobody would see it |
| Electron or another browser inside the installer | more than 100 MB, and a browser this project would have to keep patched |
| a browser profile of its own for the window | the person would sign in again, without their saved passwords |
| a tray library | the calls it wraps are few, and each dependency is one more to review |
| letting every user control the service without a prompt | any program a person runs could then stop the server |

## open items

- `prusa-connect-window.exe` is not signed, so the administrator prompt names an
  unknown publisher
- the icon comes up at sign-in and not at boot, because Windows has no taskbar
  before that
