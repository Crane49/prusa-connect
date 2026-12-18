package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
)

// Only a container whose every interface is a veth link with private addresses
// is on bridge networks. Everything else keeps the address it found.
func TestOnlyVethLinksInAContainerAreBridges(t *testing.T) {
	t.Parallel()

	private := []netip.Addr{netip.MustParseAddr("172.19.0.2")}
	public := []netip.Addr{netip.MustParseAddr("203.0.113.7")}
	other := []netip.Addr{netip.MustParseAddr("172.20.0.3")}
	lan := []netip.Addr{netip.MustParseAddr("192.168.1.5")}

	for name, tc := range map[string]struct {
		container bool
		links     []link
		want      bool
	}{
		"bridge container":              {true, []link{{"eth0", private, true}}, true},
		"not in a container":            {false, []link{{"eth0", private, true}}, false},
		"host network, one NIC":         {true, []link{{"enp3s0", lan, false}}, false},
		"macvlan or ipvlan":             {true, []link{{"eth0", lan, false}}, false},
		"two bridge networks":           {true, []link{{"eth0", private, true}, {"eth1", other, true}}, true},
		"a bridge and a macvlan":        {true, []link{{"eth0", private, true}, {"eth1", lan, false}}, false},
		"host network, several links":   {true, []link{{"enp3s0", lan, false}, {"docker0", private, false}}, false},
		"veth with a public address":    {true, []link{{"eth0", public, true}}, false},
		"no link at all":                {true, nil, false},
		"a link with no address to use": {true, []link{{"eth0", nil, true}}, false},
	} {
		if got := onlyBridge(tc.container, tc.links); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// A container whose probe failed says so, and keeps the address it found. A
// machine outside a container, where the check does not apply, says nothing.
func TestAFailedProbeInAContainerIsLogged(t *testing.T) {
	t.Parallel()

	failure := errors.New("ioctl refused")

	var out bytes.Buffer

	log := slog.New(slog.NewTextHandler(&out, nil))

	if bridged(log, true, []link{{"eth0", nil, false}}, failure) {
		t.Fatal("a failed probe made the address a bridge one")
	}

	if !strings.Contains(out.String(), "ioctl refused") {
		t.Fatalf("a failed probe in a container left no trace: %q", out.String())
	}

	out.Reset()
	bridged(log, false, nil, failure)
	bridged(log, true, nil, nil)

	if out.Len() != 0 {
		t.Fatalf("logged with nothing to say: %q", out.String())
	}
}
