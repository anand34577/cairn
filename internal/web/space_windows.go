package web

import "golang.org/x/sys/windows"

// FreeSpace returns how many bytes are free where a folder is.
func FreeSpace(folder string) (int64, error) {
	p, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(p, &free, nil, nil)
	return int64(free), err
}
