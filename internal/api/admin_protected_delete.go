package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// The protected-alert delete (#49 slice 2b). Standard pattern: step-up
// before a sensitive action (OWASP ASVS 4.3.3 / 3.7.1), through the sign-in
// library's own hook for application routes; then validate, act, all or
// nothing for ids. Order: the request's shape, then the step-up, then the
// rows, so nothing about which alerts exist reaches a caller who has not
// passed the step-up.

const (
	maxProtectedDeleteBody = 64 << 10
	maxProtectedDeleteIDs  = 1000
	maxRefusalIDs          = 50
	protectedMinAge        = 24 * time.Hour
)

// StepUpProof is the proof half of the request body: the admin's password
// and one of a code or a passkey assertion. Field names match the sign-in
// library's own; internal/auth maps it onto that library's type, so this
// package does not import it.
type StepUpProof struct {
	Password  string          `json:"password"`
	Code      string          `json:"code,omitempty"`
	Assertion json.RawMessage `json:"assertion,omitempty"`
}

// StepUpFunc re-checks the signed-in caller. It writes every refusal itself
// and reports whether the request may go ahead.
type StepUpFunc func(w http.ResponseWriter, r *http.Request, proof StepUpProof) bool

func (h *handler) handleAdminProtectedDelete(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireActor(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxProtectedDeleteBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			WriteProblem(w, http.StatusRequestEntityTooLarge, "the request body is too large")
			return
		}
		WriteProblem(w, http.StatusBadRequest, "the request body could not be read")
		return
	}
	var body struct {
		StepUpProof
		IDs    *[]json.RawMessage `json:"ids"`
		Before *string            `json:"before"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		WriteProblem(w, http.StatusBadRequest, `the body must be JSON like {"before": "2026-01-02T15:04:05Z", "password": "...", "code": "..."}`)
		return
	}
	now := h.now().UTC()
	req := store.ProtectedDelete{Actor: actor}
	switch {
	case (body.IDs == nil) == (body.Before == nil):
		WriteProblem(w, http.StatusBadRequest, "give exactly one of ids and before")
		return
	case body.IDs != nil:
		ids, detail := parseAlertIDs(*body.IDs)
		if detail != "" {
			WriteProblem(w, http.StatusBadRequest, detail)
			return
		}
		req.IDs = ids
	default:
		t, err := time.Parse(time.RFC3339, *body.Before)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "before must be an RFC3339 timestamp, e.g. 2026-01-02T15:04:05Z")
			return
		}
		if t.After(now.Add(-protectedMinAge)) {
			WriteProblem(w, http.StatusBadRequest, "before must be at least 24 hours ago")
			return
		}
		req.Before = t.UTC()
	}

	if h.stepUp == nil {
		WriteProblem(w, http.StatusServiceUnavailable, "deleting protected alerts is not available on this server")
		return
	}
	if !h.stepUp(w, r, body.StepUpProof) {
		return
	}

	res, err := store.DeleteProtectedAlerts(r.Context(), h.db, req, now)
	var ref *store.ProtectedDeleteRefusal
	switch {
	case errors.As(err, &ref):
		writeProtectedRefusal(w, ref)
	case err != nil:
		log.Printf("api: delete protected alerts: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "")
	default:
		writeJSON(w, http.StatusOK, map[string]int{"deleted": res.Deleted})
	}
}

// parseAlertIDs checks 1 to 1000 positive integers (JSON numbers only).
func parseAlertIDs(in []json.RawMessage) ([]int64, string) {
	if len(in) == 0 || len(in) > maxProtectedDeleteIDs {
		return nil, "ids must hold between 1 and 1000 alert ids"
	}
	ids := make([]int64, 0, len(in))
	for _, v := range in {
		s := strings.TrimSpace(string(v))
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id < 1 {
			return nil, "every id must be a positive whole number"
		}
		ids = append(ids, id)
	}
	return ids, ""
}

type refusalGroup struct {
	Count int     `json:"count"`
	IDs   []int64 `json:"ids"`
}

func refusalOf(ids []int64) refusalGroup {
	g := refusalGroup{Count: len(ids), IDs: []int64{}}
	if len(ids) > maxRefusalIDs {
		ids = ids[:maxRefusalIDs]
	}
	g.IDs = append(g.IDs, ids...)
	return g
}

func writeProtectedRefusal(w http.ResponseWriter, ref *store.ProtectedDeleteRefusal) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusConflict)
	if err := json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(http.StatusConflict), "status": http.StatusConflict,
		"detail":        "nothing was deleted: some of these alerts cannot be deleted",
		"missing":       refusalOf(ref.Missing),
		"not_protected": refusalOf(ref.NotProtected),
		"too_young":     refusalOf(ref.TooYoung),
	}); err != nil {
		log.Printf("api: write problem: %v", err)
	}
}
