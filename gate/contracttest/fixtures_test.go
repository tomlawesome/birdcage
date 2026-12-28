package contracttest

// The dev fixtures (frontend/src/dev/fixtures, what the frontend draws
// without a server) held to the document: each part of a scene file is a
// response, so it must validate against that route's 200 schema and carry
// no member the document does not name.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const fixturesDir = "../../frontend/src/dev/fixtures"

// fixtureParts maps a scene file's top-level key to the route whose 200
// response it stands for (frontend/src/lib/api.ts, interface Fixture). keyed
// is true where the value is an object of such responses by canary id.
var fixtureParts = map[string]struct {
	op    string
	keyed bool
}{
	"canaries":    {"GET /api/canaries", false},
	"visitors":    {"GET /api/visitors", false},
	"trace":       {"GET /api/trace", false},
	"history":     {"GET /api/history", false},
	"mail":        {"GET /api/mail", false},
	"storage":     {"GET /api/storage", false},
	"phoneAlerts": {"GET /api/settings/phone-alerts", false},
	"canary":      {"GET /api/canaries/{id}", true},
	"runs":        {"GET /api/canaries/{id}/runs", true},
}

// manyScenes names the files that hold several scenes, each under its own
// name, instead of one.
var manyScenes = map[string]bool{"phone-alerts.json": true}

// notAPIResponse names top-level keys that are not an API response, with why.
var notAPIResponse = map[string]string{}

func TestFixturesMatchDocument(t *testing.T) {
	doc := loadDoc(t)
	for key, why := range notAPIResponse {
		if why == "" {
			t.Errorf("notAPIResponse[%q] has no reason", key)
		}
		if _, ok := fixtureParts[key]; ok {
			t.Errorf("%q is in both fixtureParts and notAPIResponse", key)
		}
	}
	schemas := map[string]*openapi3.SchemaRef{}
	for key, part := range fixtureParts {
		method, path, _ := strings.Cut(part.op, " ")
		item := doc.Paths.Find(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("fixtureParts[%q] names %s, which %s does not hold", key, part.op, docPath)
			continue
		}
		resp := item.GetOperation(method).Responses.Status(200)
		if resp == nil || resp.Value == nil || resp.Value.Content.Get("application/json") == nil {
			t.Errorf("%s has no 200 application/json response in %s", part.op, docPath)
			continue
		}
		schemas[key] = resp.Value.Content.Get("application/json").Schema
	}

	files, err := filepath.Glob(filepath.Join(fixturesDir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixture files in %s: %v", fixturesDir, err)
	}
	sort.Strings(files)
	walk := newMemberWalker()
	check := func(file, where string, ref *openapi3.SchemaRef, v any) {
		t.Helper()
		if err := ref.Value.VisitJSON(v, openapi3.MultiErrors(), openapi3.EnableJSONSchema2020()); err != nil {
			t.Errorf("%s, %s: does not match %s: %v", file, where, docPath, err)
		}
		for _, p := range walk.walk(ref, v, "") {
			t.Errorf("%s, %s: %s", file, where, p)
		}
	}
	checkScene := func(file string, scene map[string]json.RawMessage) {
		t.Helper()
		for key, part := range scene {
			if _, ok := notAPIResponse[key]; ok {
				continue
			}
			ref := schemas[key]
			p, mapped := fixtureParts[key]
			if !mapped {
				t.Errorf("%s: top-level key %q is not mapped to a route in fixtureParts and is not named in notAPIResponse", file, key)
				continue
			}
			if ref == nil {
				continue
			}
			if !p.keyed {
				var v any
				if err := json.Unmarshal(part, &v); err != nil {
					t.Errorf("%s, %s: %v", file, key, err)
					continue
				}
				check(file, key, ref, v)
				continue
			}
			var byID map[string]any
			if err := json.Unmarshal(part, &byID); err != nil {
				t.Errorf("%s, %s: not an object keyed by canary id: %v", file, key, err)
				continue
			}
			for id, v := range byID {
				check(file, key+"."+id, ref, v)
			}
		}
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		scenes := map[string]map[string]json.RawMessage{}
		if manyScenes[filepath.Base(file)] {
			err = json.Unmarshal(raw, &scenes)
		} else {
			var scene map[string]json.RawMessage
			err = json.Unmarshal(raw, &scene)
			scenes[""] = scene
		}
		if err != nil {
			t.Errorf("%s: not a JSON object: %v", file, err)
			continue
		}
		for name, scene := range scenes {
			checkScene(strings.TrimSpace(file+" "+name), scene)
		}
	}
}
