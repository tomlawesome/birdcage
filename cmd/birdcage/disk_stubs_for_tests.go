package main

// Compile-only stand-in for issue #49 slice 3b addendum B38: the disk size as
// a pure function of the statfs fields. This stub still uses Bsize only (the
// old arithmetic); the builder replaces it so Linux uses f_blocks x f_frsize,
// falling back to bsize when frsize is 0, and deletes this file.
func diskBytesFromStatfs(blocks, frsize, bsize uint64) int64 {
	return int64(blocks) * int64(bsize) //nolint:gosec // a disk size fits int64
}
