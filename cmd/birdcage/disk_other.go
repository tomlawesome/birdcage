//go:build !unix

package main

import "errors"

// diskSizeBytes cannot measure a disk on this platform; the caller falls
// back to the floor.
func diskSizeBytes(string) (int64, error) {
	return 0, errors.New("measuring the disk is not supported on this platform")
}
