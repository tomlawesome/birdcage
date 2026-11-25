package enrol

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// #141 slice 1: the persona travels in the enrolment session, and POST
// /enrol/hello hands it to the agent as "persona" in its JSON response,
// so the agent's own enrol can print the right conf.
func TestHelloCarriesThePersonaToTheAgent(t *testing.T) {
	for _, name := range []string{"nas", "server"} {
		t.Run(name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				setAddresses(t, database)
				mintedAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
				raw, _, err := store.MintEnrolmentSessionWithPersona(context.Background(), database, "canary-a", "lane-a", agentkind.Honeypot, name, "", "", nil, "", "", mintedAt)
				if err != nil {
					t.Fatalf("MintEnrolmentSessionWithPersona: %v", err)
				}
				now := mintedAt.Add(time.Minute)
				h := NewHandler(database, newTestCA(t), "https://192.0.2.10:8443", func() time.Time { return now }, nil)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/enrol/hello", helloRequestBody(raw)))
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
				}
				var resp map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if resp["persona"] != name {
					t.Errorf(`hello "persona" = %v, want %q`, resp["persona"], name)
				}
			})
		})
	}
}
