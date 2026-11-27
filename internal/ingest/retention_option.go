package ingest

import "net"

// WithInternalRanges (issue #49) hands the parsed BIRDCAGE_INTERNAL_RANGES
// to the batch handler, which needs them to compute an alert's protected
// mark at insert. Compile stub: no behaviour yet.
func WithInternalRanges(ranges []*net.IPNet) Option {
	return func(h *ingestHandler) {}
}
