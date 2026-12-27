//go:build !windows

package main

import (
	"context"
	"errors"
	"net/netip"
)

var errOnlyWindows = errors.New("prusa-connect-window runs on Windows only")

func serviceListeners() ([]netip.AddrPort, error) { return nil, errOnlyWindows }

func openWindow(context.Context, string) error { return errOnlyWindows }

func askRetry(string) bool { return false }
