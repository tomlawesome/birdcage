package api

import (
	"context"
	"log"
	"net/http"
	"time"
)

// SettingsSignInHoldsPath is GET /api/settings/sign-in-holds, the accounts
// an admin may need to act on (issue #189).
const SettingsSignInHoldsPath = "/api/settings/sign-in-holds"

// The kinds of hold on an account.
const (
	SignInHoldLocked   = "locked"
	SignInHoldDisabled = "disabled"
	SignInHoldHeld     = "held"
)

// SignInHold is one reason an account cannot sign in as usual. It carries no
// browser text and no country: only whether each was looked at.
type SignInHold struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Kind     string `json:"kind"`
	// Until is when a locked or disabled account's hold lifts itself.
	Until time.Time `json:"until,omitzero"`
	// At is when the held sign-in was stopped.
	At time.Time `json:"at,omitzero"`
	// SSO and Country are for a held sign-in: it came through single
	// sign-on, and a country was looked up for it.
	SSO     bool `json:"sso,omitempty"`
	Country bool `json:"country,omitempty"`
}

type signInHoldsResponse struct {
	Holds []SignInHold `json:"holds"`
}

type signInHoldsKey struct{}

// WithSignInHolds returns ctx carrying the function that lists the holds in
// force now. internal/auth, which owns the account store, sets it on an
// admin's read; this package keeps no accounts of its own.
func WithSignInHolds(ctx context.Context, list func() []SignInHold) context.Context {
	return context.WithValue(ctx, signInHoldsKey{}, list)
}

// handleSettingsSignInHolds serves GET /api/settings/sign-in-holds. It only
// reads.
func (h *handler) handleSettingsSignInHolds(w http.ResponseWriter, r *http.Request) {
	list, ok := r.Context().Value(signInHoldsKey{}).(func() []SignInHold)
	if !ok {
		log.Print("api: list the sign-in holds: no account store in the request context")
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	holds := list()
	if holds == nil {
		holds = []SignInHold{}
	}
	writeJSON(w, http.StatusOK, signInHoldsResponse{Holds: holds})
}
