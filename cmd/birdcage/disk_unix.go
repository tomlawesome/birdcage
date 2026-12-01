//go:build unix

package main

import (
	"fmt"
	"syscall"
)

// diskSizeBytes is the size of the filesystem path is on.
func diskSizeBytes(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return int64(st.Blocks) * int64(st.Bsize), nil //nolint:gosec // a disk size fits int64
}
