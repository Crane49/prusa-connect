package main

import (
	"encoding/binary"
	"net/netip"
)

// row says where the fields of one row of a Windows table of listening ports
// are, in bytes from the start of the row.
type row struct {
	size, address, addressSize, port, pid int
}

// tableHeader is the row count at the start of the table.
const tableHeader = 4

var (
	// MIB_TCPROW_OWNER_PID: state, local address, local port, remote address,
	// remote port, process id.
	rowIPv4 = row{size: 24, address: 4, addressSize: 4, port: 8, pid: 20} //nolint:mnd // Windows sets the layout.
	// MIB_TCP6ROW_OWNER_PID: local address, scope, local port, remote address,
	// scope, remote port, state, process id.
	rowIPv6 = row{size: 56, address: 0, addressSize: 16, port: 20, pid: 52} //nolint:mnd // Windows sets the layout.
)

// parseListeners returns the addresses in the table that one process owns.
func parseListeners(table []byte, ipv6 bool, pid uint32) []netip.AddrPort {
	if len(table) < tableHeader {
		return nil
	}

	layout := rowIPv4
	if ipv6 {
		layout = rowIPv6
	}

	count := binary.LittleEndian.Uint32(table)
	rows := table[tableHeader:]

	var found []netip.AddrPort

	for ; count > 0 && len(rows) >= layout.size; count-- {
		current := rows[:layout.size]
		rows = rows[layout.size:]

		if binary.LittleEndian.Uint32(current[layout.pid:]) != pid {
			continue
		}

		address, ok := netip.AddrFromSlice(current[layout.address : layout.address+layout.addressSize])
		if !ok {
			continue
		}

		// The port is in network byte order, unlike the numbers around it.
		found = append(found, netip.AddrPortFrom(address, binary.BigEndian.Uint16(current[layout.port:])))
	}

	return found
}
