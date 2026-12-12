//go:build linux

package main

import (
	"fmt"
	"syscall"
)

// diskSizeBytes is the size of the filesystem path is on: f_blocks x f_frsize
// (B38).
func diskSizeBytes(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return diskBytesFromStatfs(uint64(st.Blocks), uint64(st.Frsize), uint64(st.Bsize)), nil //nolint:gosec // statfs fields are non-negative
}
