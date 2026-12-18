//go:build !linux

package main

// isVeth is false off Linux: containers run in a Linux VM there, and the
// process in them is the Linux build.
func isVeth(string) (bool, error) { return false, nil }
