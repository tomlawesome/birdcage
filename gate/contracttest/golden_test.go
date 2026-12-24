package contracttest

// The document's schemas as JSON, checked in at frontend/src/test, so the
// frontend's type test can read them without a YAML parser. This test fails
// when the file differs from the document; -update rewrites it.

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"testing"
)

const schemasGolden = "../../frontend/src/test/dashboard-schemas.json"

var update = flag.Bool("update", false, "rewrite "+schemasGolden+" from the document")

func TestSchemasGolden(t *testing.T) {
	doc := loadDoc(t)
	want, err := json.MarshalIndent(doc.Components.Schemas, "", "  ")
	if err != nil {
		t.Fatalf("marshal the schemas: %v", err)
	}
	want = append(want, '\n')
	if *update {
		if err := os.WriteFile(schemasGolden, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(schemasGolden)
	if err != nil {
		t.Fatalf("reading %s: %v\nregenerate it: cd gate/contracttest && go test -run TestSchemasGolden -update .", schemasGolden, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the schemas in %s\nregenerate it: cd gate/contracttest && go test -run TestSchemasGolden -update .", schemasGolden, docPath)
	}
}
