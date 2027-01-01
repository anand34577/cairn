package autostart

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const place = `Software\Microsoft\Windows\CurrentVersion\Run`

// Set switches starting with the computer on or off.
func Set(program string, on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, place, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue("Cairn", `"`+program+`" serve`)
	}
	if err := k.DeleteValue("Cairn"); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// On reports whether it is switched on for this program.
func On(program string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, place, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("Cairn")
	return err == nil && v == `"`+program+`" serve`
}
