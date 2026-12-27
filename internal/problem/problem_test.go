package problem

import (
	"os"
	"strings"
	"testing"
)

// TestEveryProblemTypeIsDocumented: each anchor a type points to has a
// section in docs/api/errors.md, so a new status cannot ship undocumented.
func TestEveryProblemTypeIsDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/api/errors.md")
	if err != nil {
		t.Fatalf("read errors.md: %v", err)
	}
	for _, a := range Anchors() {
		if !strings.Contains(string(doc), "\n## "+a+"\n") {
			t.Errorf("docs/api/errors.md has no section %q", "## "+a)
		}
	}
}
