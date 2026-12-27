//go:build !windows

package main

import (
	"errors"
	"net/netip"
)

var errOnlyWindows = errors.New("prusa-connect-window runs on Windows only")

func serviceListeners() ([]netip.AddrPort, error) { return nil, errOnlyWindows }

func showTray(bool) error { return errOnlyWindows }

func runServiceAction(string) error { return errOnlyWindows }

func startsWithWindows() bool { return false }
