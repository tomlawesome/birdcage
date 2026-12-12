package ingest

import (
	"testing"

	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49, the repeat line, R-constant: the "5" of a burst is one shared
// constant. This test names store.FoldWhole, which the builder creates; the
// fold here and the burst count in the store must read the same value.
func TestRepeatLineConstant_FoldAndBurstShareTheFiveWhole(t *testing.T) {
	if foldWhole != store.FoldWhole {
		t.Errorf("ingest foldWhole = %d, store.FoldWhole = %d, want one shared value", foldWhole, store.FoldWhole)
	}
	if store.FoldWhole != 5 {
		t.Errorf("store.FoldWhole = %d, want 5", store.FoldWhole)
	}
}
