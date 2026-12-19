//go:build linux || darwin

package main

import "golang.org/x/sys/unix"

// storageCapacity reports the total capacity of the filesystem containing downloaded music.
func storageCapacity(path string) (int64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return int64(stat.Blocks) * int64(stat.Bsize), nil
}
