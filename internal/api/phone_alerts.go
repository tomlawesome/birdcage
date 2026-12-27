package api

import (
	"errors"
	"net/http"

	"github.com/tomlawesome/birdcage/internal/phonealert"
)

// SettingsPhoneAlertsPath is GET /api/settings/phone-alerts, the state of both
// phone alert channels (issue #60).
const SettingsPhoneAlertsPath = "/api/settings/phone-alerts"

// testAlertRetryAfter is phonealert's limit between two test alerts, in
// seconds, for the Retry-After header.
const testAlertRetryAfter = "10"

// handleSettingsPhoneAlerts serves GET /api/settings/phone-alerts. It holds no
// secret: the host and the topic are the only settings in it.
func (h *handler) handleSettingsPhoneAlerts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.alerts.Status(h.now()))
}

// handleAdminPhoneAlertTest serves POST /api/admin/phone-alerts/test: it sends
// the test alert on every channel that is set up and answers with what each
// server said. It takes no body and reads none. The service writes the audit
// row and holds the limit of one test every 10 seconds.
func (h *handler) handleAdminPhoneAlertTest(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireActor(w, r)
	if !ok {
		return
	}
	result, err := h.alerts.Test(r.Context(), h.db, actor)
	switch {
	case errors.Is(err, phonealert.ErrTooSoon):
		w.Header().Set("Retry-After", testAlertRetryAfter)
		WriteProblemKind(w, http.StatusTooManyRequests, "test-alert-too-soon", "wait a few seconds", nil)
	case err != nil:
		h.adminFailed(w, "test the phone alerts", err)
	default:
		writeJSON(w, http.StatusOK, result)
	}
}
