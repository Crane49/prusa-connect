//go:build windows

package main

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

const (
	settingsKey = `Software\Prusa Connect`
	// startupChoice is 0 for a person who turned the icon off at sign-in.
	startupChoice = "StartWithWindows"
)

// startsWithWindows tells whether the icon comes up when this person signs in.
// The installer starts this program for everybody, so that the icon is there
// after a restart of the computer. The choice against it is kept for one person
// alone, because only an administrator may change what the installer wrote.
func startsWithWindows() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, settingsKey, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer func() { _ = key.Close() }() // the key was only read from.

	value, _, err := key.GetIntegerValue(startupChoice)

	return err != nil || value != 0
}

func setStartsWithWindows(on bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, settingsKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open the settings of this person: %w", err)
	}
	defer func() { _ = key.Close() }() // SetDWordValue has written the value.

	value := uint32(0)
	if on {
		value = 1
	}

	if err = key.SetDWordValue(startupChoice, value); err != nil {
		return fmt.Errorf("save the choice to start with Windows: %w", err)
	}

	return nil
}
