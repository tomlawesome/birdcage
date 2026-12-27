package api

import (
	"log"
	"net/http"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// storageResponse is GET /api/storage's body (issue #49 slice 3c, C11): the
// one state the top-bar item and band draw, the two it is chosen from, and
// the figures their words need. Every field is always present. No setting
// source, path, host or log text is returned. RemovedStep is the highest
// clean-up step reached in the open episode (store EpisodeMaxStep, 1 to 6);
// like Removed and RemovedSince it is null exactly when no episode is open
// (P-F4, #292).
type storageResponse struct {
	Show                *string `json:"show"`
	Storage             string  `json:"storage"`
	Protected           string  `json:"protected"`
	UsedBytes           int64   `json:"used_bytes"`
	LimitBytes          int64   `json:"limit_bytes"`
	ProtectedUsedBytes  int64   `json:"protected_used_bytes"`
	ProtectedLimitBytes int64   `json:"protected_limit_bytes"`
	KeepDays            int     `json:"keep_days"`
	Removed             *int64  `json:"removed"`
	RemovedSince        *string `json:"removed_since"`
	RemovedStep         *int    `json:"removed_step"`
}

// handleStorage serves GET /api/storage: a read model polled by the client,
// as GET /api/mail is. Any reader the sign-in layer admits may read it (C10).
// The totals and the stored state come from one store call; the state is
// derived by store.DeriveStorageState alone (C12, C13).
func (h *handler) handleStorage(w http.ResponseWriter, r *http.Request) {
	st, err := store.GetAlertBudgetStatus(r.Context(), h.db, store.DiskBudgetPolicy{
		MaxBytes: h.storage.MaxBytes, ProtectedMaxBytes: h.storage.ProtectedMaxBytes,
	})
	if err != nil {
		log.Printf("api: get alert storage status: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	keep, err := store.ResolveKeep(r.Context(), h.db, h.storage.Retention)
	if err != nil {
		log.Printf("api: read the keep periods in force: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	state := store.DeriveStorageState(st)
	body := storageResponse{
		Storage:             state.Storage,
		Protected:           state.Protected,
		UsedBytes:           st.Totals.Bytes(),
		LimitBytes:          st.MaxBytes,
		ProtectedUsedBytes:  st.Totals.ProtectedBytes(),
		ProtectedLimitBytes: st.ProtectedMaxBytes,
		KeepDays:            keep.Alerts.Days,
	}
	if state.Show != "" {
		body.Show = &state.Show
	}
	if !st.EpisodeStartedAt.IsZero() {
		removed := st.EpisodeRemoved
		since := st.EpisodeStartedAt.UTC().Format(time.RFC3339)
		step := st.EpisodeMaxStep
		body.Removed, body.RemovedSince, body.RemovedStep = &removed, &since, &step
	}
	writeJSON(w, http.StatusOK, body)
}
