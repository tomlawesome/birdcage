package main

// diskBytesFromStatfs is the disk size from the statfs fields: f_blocks counts
// in units of f_frsize (the fragment size), falling back to f_bsize when
// f_frsize is 0 (B38). Platforms without a fragment size pass 0.
func diskBytesFromStatfs(blocks, frsize, bsize uint64) int64 {
	unit := frsize
	if unit == 0 {
		unit = bsize
	}
	return int64(blocks * unit) //nolint:gosec // a disk size fits int64
}
