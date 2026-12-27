package main

import (
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func answering(t *testing.T, start func(http.Handler) *httptest.Server, body string) netip.AddrPort {
	t.Helper()

	server := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/health" {
			http.NotFound(w, r)

			return
		}
		_, _ = w.Write([]byte(body)) // a failed write fails the test at the client.
	}))
	t.Cleanup(server.Close)

	return netip.MustParseAddrPort(server.Listener.Addr().String())
}

func TestFindServerOpensThePortThatAnswersAsTheServer(t *testing.T) {
	t.Parallel()

	const health = `{"status":"ok","version":"0.1.0"}`

	other := answering(t, httptest.NewServer, `<html></html>`)
	plain := answering(t, httptest.NewServer, health)
	encrypted := answering(t, httptest.NewTLSServer, health)

	for name, test := range map[string]struct {
		listeners []netip.AddrPort
		scheme    string
		want      netip.AddrPort
	}{
		"over HTTP, behind another port": {[]netip.AddrPort{other, plain}, "http", plain},
		"over HTTPS":                     {[]netip.AddrPort{encrypted}, "https", encrypted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := findServer(t.Context(), probeClient(), test.listeners)
			if err != nil {
				t.Fatal(err)
			}

			_, port, _ := strings.Cut(test.want.String(), ":")
			if want := test.scheme + "://localhost:" + port + "/"; got != want {
				t.Errorf("found %s, want %s", got, want)
			}
		})
	}

	if got, err := findServer(t.Context(), probeClient(), []netip.AddrPort{other}); !errors.Is(err, errNoServer) {
		t.Errorf("a port of another program gave %q, %v; want errNoServer", got, err)
	}
}

func TestWaitForServerReportsWhyItGaveUp(t *testing.T) {
	t.Parallel()

	stopped := errors.New("stopped")

	_, err := waitForServer(t.Context(), time.Millisecond, func() ([]netip.AddrPort, error) { return nil, stopped })
	if !errors.Is(err, stopped) {
		t.Errorf("got %v, want the error of the last look", err)
	}
}

func TestHostNamesTheAddressABrowserOpens(t *testing.T) {
	t.Parallel()

	for address, want := range map[string]string{
		"0.0.0.0":      "localhost",
		"::":           "localhost",
		"127.0.0.1":    "localhost",
		"::1":          "localhost",
		"192.168.1.50": "192.168.1.50",
	} {
		if got := host(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s opens as %s, want %s", address, got, want)
		}
	}
}

func TestParseListenersReturnsThePortsOfOneProcess(t *testing.T) {
	t.Parallel()

	const pid = 4242

	for name, test := range map[string]struct {
		layout row
		ipv6   bool
		want   string
	}{
		"IPv4": {rowIPv4, false, "0.0.0.0:8471"},
		"IPv6": {rowIPv6, true, "[::]:8471"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			table := binary.LittleEndian.AppendUint32(nil, 2)
			for owner, port := range map[uint32]uint16{pid: 8471, pid + 1: 80} {
				entry := make([]byte, test.layout.size)
				binary.BigEndian.PutUint16(entry[test.layout.port:], port)
				binary.LittleEndian.PutUint32(entry[test.layout.pid:], owner)
				table = append(table, entry...)
			}

			want := []netip.AddrPort{netip.MustParseAddrPort(test.want)}
			if got := parseListeners(table, test.ipv6, pid); !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}

			// A table cut short gives the rows it holds in full.
			if got := parseListeners(table[:tableHeader+1], test.ipv6, pid); len(got) != 0 {
				t.Errorf("a cut table gave %v", got)
			}
		})
	}
}
