//go:build linux

package main

import (
	"errors"

	"golang.org/x/sys/unix"
)

// isVeth reports whether the interface is one end of a veth pair, the link a
// container bridge network gives each container. The driver name separates it
// from a macvlan or ipvlan interface and from a physical NIC, which look the
// same by address alone. A driver that does not answer the question, as a
// WireGuard or a wireless link does not, is not a veth. Any other failure is
// returned, and the link counts as not veth.
func isVeth(name string) (bool, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return false, err
	}
	defer func() { _ = unix.Close(fd) }()

	info, err := unix.IoctlGetEthtoolDrvinfo(fd, name)
	if errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.ENODEV) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return unix.ByteSliceToString(info.Driver[:]) == "veth", nil
}
