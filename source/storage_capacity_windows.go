package main

import "golang.org/x/sys/windows"

// storageCapacity reports the total capacity of the volume containing downloaded music.
func storageCapacity(path string) (int64, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free, total, available uint64
	if err := windows.GetDiskFreeSpaceEx(name, &available, &total, &free); err != nil {
		return 0, err
	}
	return int64(total), nil
}
