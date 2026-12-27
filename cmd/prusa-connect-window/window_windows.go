//go:build windows

package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	edge   = "msedge.exe"
	chrome = "chrome.exe"

	chromiumClass  = "Chrome_WidgetWin_1"
	windowAttempts = 60
	windowInterval = 250 * time.Millisecond
)

// appWindow is the window the web app is shown in. A browser draws it, so it
// belongs to the browser's process, and a second request would open a second
// window. The handle is kept so that the window is brought forward instead.
type appWindow struct {
	mu     sync.Mutex
	handle windows.HWND
}

// open brings the window forward, or opens one in the app mode of Edge or
// Chrome. Without either, the default browser opens the address. A click while
// a window is on its way does nothing.
func (w *appWindow) open(address string) error {
	if !w.mu.TryLock() {
		return nil
	}
	defer w.mu.Unlock()

	defer enterCOM()()

	program := appBrowser()
	if program == "" {
		return openInBrowser(address)
	}

	if !w.isOpen() {
		// This program may have started again since it opened the window.
		w.handle = findIdentified(program)
	}

	if w.handle != 0 {
		bringForward(w.handle)

		return nil
	}

	name := serverName(context.Background(), probeClient(), address)
	before := browserWindows(program)

	//nolint:noctx // the browser outlives this program.
	command := exec.Command(program, "--app="+address)
	if err := command.Start(); err != nil {
		return fmt.Errorf("start %s: %w", program, err)
	}

	go func() { _ = command.Wait() }() // releases the process handle; a browser's exit code says nothing here.

	w.handle = waitForWindow(program, name, before)
	w.identify()

	return nil
}

// keepIdentity gives the window its identity again when the browser has set
// its own. A browser does that when, for one, the person's profile changes.
func (w *appWindow) keepIdentity() {
	if !w.mu.TryLock() {
		return
	}
	defer w.mu.Unlock()

	defer enterCOM()()

	if w.isOpen() {
		w.identify()
	}
}

func (w *appWindow) isOpen() bool {
	return w.handle != 0 && windows.IsWindow(w.handle) && className(w.handle) == chromiumClass
}

// identify leaves a window it fails on as the browser made it: the window
// works, and only shares its taskbar button. The next reading tries again.
func (w *appWindow) identify() {
	if w.handle != 0 && windowIdentity(w.handle) != appIdentity {
		_ = setWindowIdentity(w.handle)
	}
}

func openInBrowser(address string) error {
	return shellExecute("open", address, "", windows.SW_SHOWNORMAL)
}

// waitForWindow returns the window the browser opened since before was read,
// or 0. It reads the title too, because a person may open another app window in
// the same seconds.
func waitForWindow(program, server string, before map[windows.HWND]bool) windows.HWND {
	for range windowAttempts {
		time.Sleep(windowInterval)

		for handle := range browserWindows(program) {
			if !before[handle] && isAppTitle(windowText(handle), server) {
				return handle
			}
		}
	}

	return 0
}

func findIdentified(program string) windows.HWND {
	for handle := range browserWindows(program) {
		if windowIdentity(handle) == appIdentity {
			return handle
		}
	}

	return 0
}

// browserWindows is every visible window of one browser. Other programs are
// built on Chromium and share its window class, so the process is checked too.
func browserWindows(program string) map[windows.HWND]bool {
	out := map[windows.HWND]bool{}

	for _, handle := range topLevelWindows() {
		if windows.IsWindowVisible(handle) && className(handle) == chromiumClass &&
			strings.EqualFold(filepath.Base(processPath(handle)), filepath.Base(program)) {
			out[handle] = true
		}
	}

	return out
}

func processPath(handle windows.HWND) string {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(handle, &pid); err != nil {
		return ""
	}

	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}

	defer func() { _ = windows.CloseHandle(process) }() // a read-only handle.

	size := uint32(windows.MAX_LONG_PATH)
	buffer := make([]uint16, size)

	if err = windows.QueryFullProcessImageName(process, 0, &buffer[0], &size); err != nil {
		return ""
	}

	return windows.UTF16ToString(buffer[:size])
}

// appBrowser returns the path of the browser that shows the window, or nothing.
func appBrowser() string {
	for _, name := range browsers() {
		if path := installedPath(name); path != "" {
			return path
		}
	}

	return ""
}

// browsers returns the browsers with an app mode. Chrome comes first for a
// person whose default browser it is, because their sign-in is there.
func browsers() []string {
	const choice = `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\http\UserChoice`

	if registryText(registry.CURRENT_USER, choice, "ProgId") == "ChromeHTML" {
		return []string{chrome, edge}
	}

	return []string{edge, chrome}
}

// installedPath returns where a program is installed, or nothing.
func installedPath(name string) string {
	const programs = `Software\Microsoft\Windows\CurrentVersion\App Paths\`

	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if path := registryText(root, programs+name, ""); path != "" {
			return path
		}
	}

	return ""
}

func registryText(root registry.Key, path, name string) string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer func() { _ = key.Close() }() // the key was only read from.

	value, _, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}

	return value
}
