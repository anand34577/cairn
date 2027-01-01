//go:build !windows

package autostart

import "os"

// Set switches starting with the computer on or off.
func Set(program string, on bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return setFile(home, program, on)
}

// On reports whether it is switched on.
func On(program string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	path, _ := entry(home, program)
	_, err = os.Stat(path)
	return err == nil
}
