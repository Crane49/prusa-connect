//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/prusa3d/prusa-connect/internal/kernel/winservice"
)

const (
	// tableOwnerPIDListener is TCP_TABLE_OWNER_PID_LISTENER, the table of
	// listening ports with the process that owns each.
	tableOwnerPIDListener = 3

	// idRetry is IDRETRY, the answer of a message box closed with Retry.
	idRetry = 4

	edge   = "msedge.exe"
	chrome = "chrome.exe"
)

var (
	errStopped = errors.New("the PrusaConnect service is not running")

	getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
)

// serviceListeners returns the TCP addresses the service listens on. Any
// signed-in user may ask for both the process of a service and the ports.
func serviceListeners() ([]netip.AddrPort, error) {
	pid, err := serviceProcess()
	if err != nil {
		return nil, err
	}

	var found []netip.AddrPort

	for _, family := range []uint32{windows.AF_INET, windows.AF_INET6} {
		table, err := listenerTable(family)
		if err != nil {
			return nil, err
		}

		found = append(found, parseListeners(table, family == windows.AF_INET6, pid)...)
	}

	return found, nil
}

func serviceProcess() (uint32, error) {
	name, err := windows.UTF16PtrFromString(winservice.Name)
	if err != nil {
		return 0, fmt.Errorf("encode the service name: %w", err)
	}

	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, fmt.Errorf("open the service control manager: %w", err)
	}
	defer func() { _ = windows.CloseServiceHandle(manager) }() // the handle was only read from.

	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return 0, fmt.Errorf("open the %s service: %w", winservice.Name, err)
	}
	defer func() { _ = windows.CloseServiceHandle(service) }() // the handle was only read from.

	var (
		status windows.SERVICE_STATUS_PROCESS
		needed uint32
	)

	err = windows.QueryServiceStatusEx(service, windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&status)), uint32(unsafe.Sizeof(status)), &needed)
	if err != nil {
		return 0, fmt.Errorf("read the status of the %s service: %w", winservice.Name, err)
	}

	if status.ProcessId == 0 {
		return 0, errStopped
	}

	return status.ProcessId, nil
}

// listenerTable reads the table of listening ports. The table can grow between
// the call that asks for its size and the one that reads it, so it asks again.
func listenerTable(family uint32) ([]byte, error) {
	var size uint32

	table := []byte(nil)

	for {
		var start unsafe.Pointer
		if len(table) > 0 {
			start = unsafe.Pointer(&table[0])
		}

		code, _, _ := getExtendedTCPTable.Call(uintptr(start), uintptr(unsafe.Pointer(&size)), 0,
			uintptr(family), tableOwnerPIDListener, 0)

		switch err := windows.Errno(code); err {
		case windows.ERROR_SUCCESS:
			return table, nil
		case windows.ERROR_INSUFFICIENT_BUFFER:
			table = make([]byte, size)
		default:
			return nil, fmt.Errorf("list the listening ports: %w", err)
		}
	}
}

// openWindow opens the address in the app mode of Edge or Chrome, a window
// without tabs or an address bar. Without either, the default browser opens it.
func openWindow(ctx context.Context, address string) error {
	for _, name := range browsers() {
		path := installedPath(name)
		if path == "" {
			continue
		}

		// The browser outlives this command, so no cancellation reaches it.
		command := exec.CommandContext(context.WithoutCancel(ctx), path, "--app="+address) //nolint:gosec // the path is where Windows says the browser is.
		if err := command.Start(); err == nil {
			return nil
		}
	}

	target, err := windows.UTF16PtrFromString(address)
	if err != nil {
		return fmt.Errorf("encode %s: %w", address, err)
	}

	if err = windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("open %s in the default browser: %w", address, err)
	}

	return nil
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

func askRetry(message string) bool {
	text, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return false
	}

	title, err := windows.UTF16PtrFromString("Prusa Connect")
	if err != nil {
		return false
	}

	answer, err := windows.MessageBox(0, text, title,
		windows.MB_RETRYCANCEL|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)

	return err == nil && answer == idRetry
}
