//go:build unix && !linux

package main

import (
	"fmt"
	"syscall"
)

// diskSizeBytes is the size of the filesystem path is on (no fragment size
// field here: the block size is used).
func diskSizeBytes(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return diskBytesFromStatfs(uint64(st.Blocks), 0, uint64(st.Bsize)), nil //nolint:gosec // statfs fields are non-negative
}
