//go:build windows

package main

import (
	"errors"
	"fmt"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// tableOwnerPIDListener is TCP_TABLE_OWNER_PID_LISTENER, the table of
	// listening ports with the process that owns each.
	tableOwnerPIDListener = 3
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
		table, tableErr := listenerTable(family)
		if tableErr != nil {
			return nil, tableErr
		}

		found = append(found, parseListeners(table, family == windows.AF_INET6, pid)...)
	}

	return found, nil
}

func serviceProcess() (uint32, error) {
	status, err := queryService()
	if err != nil {
		return 0, err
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

		result := windows.Errno(code)
		if result == windows.ERROR_SUCCESS {
			return table, nil
		}

		if result != windows.ERROR_INSUFFICIENT_BUFFER {
			return nil, fmt.Errorf("list the listening ports: %w", result)
		}

		table = make([]byte, size)
	}
}
