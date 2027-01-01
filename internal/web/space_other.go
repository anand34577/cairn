//go:build !windows

package web

import "golang.org/x/sys/unix"

// FreeSpace returns how many bytes are free where a folder is.
func FreeSpace(folder string) (int64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(folder, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}
