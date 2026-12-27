package api

// The keep-for screen's routes (#49 K6-K15). Standard patterns: an admin
// write route behind the existing admin guard, audited; re-authentication
// before a sensitive action (OWASP Authentication Cheat Sheet), using the
// step-up the protected-alert delete already takes, for a save that removes
// something the old period keeps. Order: the kind, the body's shape, the
// host, from against the value in force (K14, compare-and-set), the
// step-up, then one transaction that writes the row only if from is still in
// force, with its audit row.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/store"
)

const (
	// SettingsKeepPath is GET /api/settings/keep, the keep periods in force.
	SettingsKeepPath = "/api/settings/keep"

	// AuditSettingsKeepChanged is the audit action for a saved keep period.
	AuditSettingsKeepChanged = "settings.keep_changed"

	// maxKeepBody bounds PUT keep's body, which may carry a passkey
	// assertion; the same bound as the protected-alert delete.
	maxKeepBody = maxProtectedDeleteBody
)

// AdminOnlyRead reports whether path is a dashboard read only an admin
// session may make (GET /api/settings/keep, /api/settings/phone-alerts and
// /api/settings/sign-in-holds). internal/auth refuses it to a read API token and to any account below admin; the dashboard handler
// itself does no role check.
func AdminOnlyRead(path string) bool {
	return path == "/api/settings" || strings.HasPrefix(path, "/api/settings/")
}

type keepPeriodJSON struct {
	Days     int    `json:"days"`
	Source   string `json:"source"`
	Variable string `json:"variable"`
}

// keepResponse is GET /api/settings/keep's body (K6), also PUT's answer (K13).
type keepResponse struct {
	Alerts     keepPeriodJSON `json:"alerts"`
	Mail       keepPeriodJSON `json:"mail"`
	History    keepPeriodJSON `json:"history"`
	LimitBytes int64          `json:"limit_bytes"`
}

func (h *handler) keepBody(k store.KeepInForce) keepResponse {
	period := func(kind string) keepPeriodJSON {
		kk, _ := store.KeepKindByName(kind)
		p := k.Period(kind)
		return keepPeriodJSON{Days: p.Days, Source: string(p.Source), Variable: kk.Variable}
	}
	return keepResponse{
		Alerts:     period(store.RetentionKindAlerts),
		Mail:       period(store.RetentionKindMail),
		History:    period(store.RetentionKindHistory),
		LimitBytes: h.storage.MaxBytes,
	}
}

// writeKeep answers with the periods in force now.
func (h *handler) writeKeep(w http.ResponseWriter, r *http.Request) {
	keep, err := store.ResolveKeep(r.Context(), h.db, h.storage.Retention)
	if err != nil {
		log.Printf("api: read the keep periods in force: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, h.keepBody(keep))
}

// handleSettingsKeep serves GET /api/settings/keep (K6, K7).
func (h *handler) handleSettingsKeep(w http.ResponseWriter, r *http.Request) {
	h.writeKeep(w, r)
}

// parseKeepPut reads PUT keep's body: an object with days and from, each a
// JSON integer 0 to store.MaxKeepDays, and optionally the step-up proof;
// nothing else.
func parseKeepPut(raw []byte) (days, from int, proof StepUpProof, ok bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return 0, 0, StepUpProof{}, false
	}
	for name := range fields {
		switch name {
		case "days", "from", "password", "code", "assertion":
		default:
			return 0, 0, StepUpProof{}, false
		}
	}
	if days, ok = keepInt(fields["days"]); !ok {
		return 0, 0, StepUpProof{}, false
	}
	if from, ok = keepInt(fields["from"]); !ok {
		return 0, 0, StepUpProof{}, false
	}
	if err := json.Unmarshal(raw, &proof); err != nil {
		return 0, 0, StepUpProof{}, false
	}
	return days, from, proof, true
}

// keepInt reads one JSON integer 0 to store.MaxKeepDays, digits only.
func keepInt(v json.RawMessage) (int, bool) {
	s := string(bytes.TrimSpace(v))
	if s == "" || len(s) > 6 || (len(s) > 1 && s[0] == '0') || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n > store.MaxKeepDays {
		return 0, false
	}
	return n, true
}

// keepDaysText is a period for the audit row: decimal days, or "for good".
func keepDaysText(days int) string {
	if days == 0 {
		return "for good"
	}
	return strconv.Itoa(days)
}

// handleAdminSettingsKeep serves PUT /api/admin/settings/keep/{kind} (K8-K15).
func (h *handler) handleAdminSettingsKeep(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireActor(w, r)
	if !ok {
		return
	}
	kind, known := store.KeepKindByName(r.PathValue("kind"))
	if !known {
		// The same problem+json 404 as a path the admin table does not list.
		WriteProblem(w, http.StatusNotFound, "")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxKeepBody))
	if err != nil {
		WriteProblem(w, http.StatusBadRequest, "invalid days")
		return
	}
	days, from, proof, valid := parseKeepPut(raw)
	if !valid {
		WriteProblem(w, http.StatusBadRequest, "invalid days")
		return
	}

	keep, err := store.ResolveKeep(r.Context(), h.db, h.storage.Retention)
	if err != nil {
		log.Printf("api: read the keep periods in force: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	if keep.Period(kind.Kind).Source == store.KeepSourceHost {
		WriteProblem(w, http.StatusConflict, "set on the host")
		return
	}
	// K14: the save is made from what the screen showed. Every decision
	// below uses from; the transaction then writes only if from is still
	// the period in force, so a step-up decided against from cannot be
	// skipped by a save that lands meanwhile.
	if keep.Period(kind.Kind).Days != from {
		WriteProblem(w, http.StatusConflict, "changed")
		return
	}
	if days == from {
		writeJSON(w, http.StatusOK, h.keepBody(keep))
		return
	}
	// Lowering removes something the period in force keeps (K10). The
	// step-up runs before the transaction: it reads the sign-in tables,
	// which an open write transaction would block on SQLite.
	if days > 0 && (from == 0 || days < from) {
		if h.stepUp == nil {
			WriteProblem(w, http.StatusServiceUnavailable, "lowering a keep period is not available on this server")
			return
		}
		if !h.stepUp(w, r, proof) {
			return
		}
	}

	reason, err := json.Marshal(map[string]string{
		"kind": kind.Kind, "old": keepDaysText(from), "new": keepDaysText(days), "variable": kind.Variable,
	})
	if err != nil {
		log.Printf("api: encode keep audit reason: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	now := h.now().UTC()
	tx, err := h.db.Begin(r.Context())
	if err != nil {
		log.Printf("api: save keep period: begin: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer func() { _ = tx.Rollback() }()
	_, err = store.SaveKeepDays(r.Context(), tx, h.storage.Retention, kind, from, days, now)
	switch {
	case errors.Is(err, store.ErrKeepChanged):
		WriteProblem(w, http.StatusConflict, "changed")
		return
	case errors.Is(err, store.ErrKeepSetOnHost):
		WriteProblem(w, http.StatusConflict, "set on the host")
		return
	case err != nil:
		log.Printf("api: save keep period %s: %v", kind.Key, err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	if _, err := audit.Append(r.Context(), tx, audit.Entry{
		Action: AuditSettingsKeepChanged, Target: kind.Kind, Reason: string(reason), TriggeredBy: actor, CreatedAt: now,
	}); err != nil {
		log.Printf("api: audit keep period %s: %v", kind.Key, err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("api: save keep period %s: commit: %v", kind.Key, err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.writeKeep(w, r)
}
