// Command prusa-connect-window puts an icon for the Prusa Connect service in
// the notification area of the Windows taskbar, the system tray, and opens the
// web app in a window of its own, without tabs or an address bar. The Windows
// installer puts it behind the Start menu entry and the desktop icon
// (ADR-20261227-bkh).
//
// The server runs as a service, and a service can show neither an icon nor a
// window. The port of the server is chosen in the setup wizard, and only an
// administrator may read the configuration. So the command asks Windows which
// ports the service listens on, and opens the one that answers as the server.
//
// With -background it shows the icon and opens no window. The installer runs it
// with -sign-in for each person who signs in, which does the same unless the
// person turned that off. With -print it writes the address to standard output
// and shows nothing.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"time"
)

const (
	exitOK      = 0
	exitFailure = 1

	// startWait is how long -print waits for the server.
	startWait  = 20 * time.Second
	retryPause = time.Second
	probeLimit = 3 * time.Second

	// healthLimit bounds the part of a health answer that is read.
	healthLimit = 64 << 10
)

var errNoServer = errors.New("no port of the service answers as Prusa Connect")

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("prusa-connect-window", flag.ContinueOnError)
	flags.SetOutput(stderr)
	printOnly := flags.Bool("print", false, "print the address of the server and show nothing")
	background := flags.Bool("background", false, "show the icon and open no window")
	service := flags.String("service", "", "start, stop or restart the service; needs an administrator")
	signIn := flags.Bool("sign-in", false, "like -background, unless the person turned Start with Windows off")

	if err := flags.Parse(args); err != nil {
		return exitFailure
	}

	var err error

	switch {
	case *printOnly:
		err = printAddress(stdout)
	case *service != "":
		err = runServiceAction(*service)
	case *signIn && !startsWithWindows():
	case *signIn:
		err = showTray(false)
	default:
		err = showTray(!*background)
	}

	if err != nil {
		_, _ = fmt.Fprintln(stderr, err) // nothing is left to report a failed write to.

		return exitFailure
	}

	return exitOK
}

func printAddress(stdout io.Writer) error {
	address, err := waitForServer(context.Background(), startWait, serviceListeners)
	if err != nil {
		return err
	}

	if _, err = fmt.Fprintln(stdout, address); err != nil {
		return fmt.Errorf("print the address: %w", err)
	}

	return nil
}

// waitForServer looks for the server until it answers or the time is over. The
// service starts late at boot, and its port opens some time after that.
func waitForServer(
	ctx context.Context, limit time.Duration, listeners func() ([]netip.AddrPort, error),
) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	client := probeClient()

	for {
		found, err := listeners()
		if err == nil {
			var address string
			if address, err = findServer(ctx, client, found); err == nil {
				return address, nil
			}
		}

		select {
		case <-ctx.Done():
			return "", err
		case <-time.After(retryPause):
		}
	}
}

// findServer returns the address of the first listener that answers as the
// server.
func findServer(ctx context.Context, client *http.Client, listeners []netip.AddrPort) (string, error) {
	for _, listener := range listeners {
		for _, scheme := range []string{"http", "https"} {
			port := strconv.Itoa(int(listener.Port()))
			address := scheme + "://" + net.JoinHostPort(host(listener.Addr()), port) + "/"
			if isServer(ctx, client, address) {
				return address, nil
			}
		}
	}

	return "", errNoServer
}

// host names a listening address the way a browser on this computer opens it.
// The name localhost is used where it reaches the listener, because a browser
// keeps the sign-in for each name apart.
func host(address netip.Addr) string {
	address = address.Unmap()
	if address.IsUnspecified() || address.IsLoopback() {
		return "localhost"
	}

	return address.String()
}

func isServer(ctx context.Context, client *http.Client, address string) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"api/v1/health", http.NoBody)
	if err != nil {
		return false
	}

	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer func() { _ = response.Body.Close() }() // the body is only read.

	var health struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, healthLimit)).Decode(&health); err != nil {
		return false
	}

	return health.Status != "" && health.Version != ""
}

// probeClient asks this computer only, so it uses no proxy. It follows no
// redirect, so the address that is opened is the one that answered.
func probeClient() *http.Client {
	return &http.Client{
		Timeout: probeLimit,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			// A certificate made at home is common here. The probe sends no
			// secret, and the browser checks the certificate itself.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // see above.
		},
	}
}
