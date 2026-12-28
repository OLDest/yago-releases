//go:build !linux && !darwin && !windows

package main

import "errors"

// storageCapacity leaves manual limits available when platform capacity reporting is unsupported.
func storageCapacity(string) (int64, error) {
	return 0, errors.New("storage capacity unavailable")
}
