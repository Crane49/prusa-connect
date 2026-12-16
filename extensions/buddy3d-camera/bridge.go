package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
)

// The files that say a process is inside a container: Docker writes the first
// into every container it starts, Podman the second. The core also reads
// KUBERNETES_SERVICE_HOST (internal/discovery/addresses.go), which the host
// does not pass to a module, so a pod with neither file is not detected.
const (
	dockerEnvironmentFile = "/.dockerenv"
	podmanEnvironmentFile = "/run/.containerenv"
)

// link is one network interface of this machine with the IPv4 addresses a
// camera could be told, which leaves out loopback.
type link struct {
	name      string
	addresses []netip.Addr
	veth      bool
}

// onlyBridge reports whether every address the module could offer sits on a
// container's bridge network, which no camera on the LAN reaches (the rule of
// ADR-20261123-b7n, widened from one link to all of them, because a container
// joined to a second bridge network, a database network for one, is as far
// from the LAN as one on a single bridge). It holds only for a process in a
// container whose every interface is a veth link with private addresses. A
// container on a macvlan, an ipvlan or the host network has another driver on
// some link, and keeps its address.
func onlyBridge(inContainer bool, links []link) bool {
	if !inContainer || len(links) == 0 {
		return false
	}

	for _, one := range links {
		if !one.veth || len(one.addresses) == 0 {
			return false
		}

		for _, address := range one.addresses {
			if !address.IsPrivate() {
				return false
			}
		}
	}

	return true
}

// inContainer reports whether this process runs in a container.
func inContainer() bool {
	for _, file := range []string{dockerEnvironmentFile, podmanEnvironmentFile} {
		if _, err := os.Stat(file); err == nil {
			return true
		}
	}

	return false
}

// links lists the interfaces that carry an address a camera could be told,
// each probed for its driver. A probe that fails leaves the link not veth and
// comes back as the error, so the caller can say why a check did not fire.
func links() ([]link, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list the network interfaces: %w", err)
	}

	var (
		out    []link
		failed error
	)

	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addresses, addrErr := ipv4Addresses(iface)
		if addrErr != nil {
			failed = errors.Join(failed, fmt.Errorf("read the addresses of %s: %w", iface.Name, addrErr))

			continue
		}

		if len(addresses) == 0 {
			continue
		}

		one := link{name: iface.Name, addresses: addresses}

		var probeErr error

		if one.veth, probeErr = isVeth(one.name); probeErr != nil {
			failed = errors.Join(failed, fmt.Errorf("read the driver of %s: %w", iface.Name, probeErr))
		}

		out = append(out, one)
	}

	return out, failed
}

// ipv4Addresses is the IPv4 addresses of one interface, without loopback ones.
func ipv4Addresses(iface net.Interface) ([]netip.Addr, error) {
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, err
	}

	var out []netip.Addr

	for _, addr := range addrs {
		network, ok := addr.(*net.IPNet)
		if !ok || network.IP.To4() == nil || network.IP.IsLoopback() {
			continue
		}

		if address, valid := netip.AddrFromSlice(network.IP.To4()); valid {
			out = append(out, address)
		}
	}

	return out, nil
}

// bridged is onlyBridge with the failure of a probe said aloud. Inside a
// container a probe that failed leaves the address as found, which may be the
// container's own, so the log says the check could not run.
func bridged(log *slog.Logger, inside bool, found []link, probeErr error) bool {
	if probeErr != nil && inside {
		log.Warn("could not tell whether this container is on a bridge network, so the address is offered as found",
			"error", probeErr)
	}

	return onlyBridge(inside, found)
}

// hostAddress is the address offered to a camera, and whether it is one only
// this container reaches.
func hostAddress(log *slog.Logger) (string, bool) {
	found, err := links()

	return firstAddress(), bridged(log, inContainer(), found, err)
}
