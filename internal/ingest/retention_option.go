package ingest

import "net"

// WithInternalRanges (issue #49) hands the parsed BIRDCAGE_INTERNAL_RANGES
// to the batch handler, which needs them to compute an alert's protected
// mark at insert (store.ProtectedAlert). Without it only private and
// link-local sources count as inside.
func WithInternalRanges(ranges []*net.IPNet) Option {
	return func(h *ingestHandler) { h.internalRanges = ranges }
}
