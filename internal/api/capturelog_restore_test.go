package api

import (
	"log"
	"testing"
)

// Tgo-F1 (#235): after a test that used captureLog has ended, the standard
// logger writes where it wrote before the call.
func TestCaptureLogRestoresStandardLogger(t *testing.T) {
	before := log.Writer()
	t.Run("uses captureLog", func(t *testing.T) {
		buf := captureLog(t)
		if log.Writer() != buf {
			t.Fatal("captureLog did not point the standard logger at its buffer")
		}
	})
	if got := log.Writer(); got != before {
		t.Errorf("standard logger writer after the subtest = %v, want the one noted before it (%v)", got, before)
	}
}
