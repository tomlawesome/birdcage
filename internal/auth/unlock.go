package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/gate"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/problem"
)

const (
	// maxUnlockBody bounds the JSON body the unlock route reads, as
	// gauntlet bounds those of its own routes.
	maxUnlockBody = 64 << 10

	// unlockWarnEvery and maxUnlockWarnKeys bound the refusal warning: one
	// line per client address in that time, for that many addresses.
	unlockWarnEvery   = time.Minute
	maxUnlockWarnKeys = 1024

	// gauntletProblems is the base of gauntlet's problem types. The two
	// refusals gauntlet has its own answer for are given as it gives them,
	// so the dashboard reads them alike whichever route answered.
	gauntletProblems = "https://github.com/tomlawesome/gauntlet/blob/main/docs/api/errors.md#"
)

// unlockWithPassword asks an admin for their own password before gauntlet
// unlocks another account (#189). Gauntlet's route re-checks only a caller
// unlocking their own account, so without this a stolen session cookie
// alone could undo a lockout that a run of guesses brought on. A try is
// spent from the same per-account budget as every re-check gauntlet makes,
// and only the right password hands it back. StepUp is not used: it also
// asks for a second step, which this route does not.
//
// A body can arrive slowly, so once the password has matched the session
// and the admin role are judged again, against what is stored then.
//
// The caller's own account, and a caller who is not a signed-in admin, go
// to gauntlet with the body unread: it has its own answer to each.
func (s *Service) unlockWithPassword(routes http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller := gate.UserFromContext(r)
		if caller == nil || !caller.Role.AtLeast(gauntlet.RoleAdmin) || caller.ID == r.PathValue("id") {
			routes.ServeHTTP(w, r)
			return
		}
		password, ok := readUnlockPassword(w, r)
		if !ok {
			return
		}
		if !caller.LocalPassword() {
			api.WriteProblemKind(w, http.StatusConflict, "no-local-password", "Set a password on your account to unlock others.", nil)
			return
		}
		now := s.now()
		if !s.limiter.ReserveRecheck(caller.ID, now) {
			if address := s.clientIP(r); s.unlockWarns.allow(address, now) {
				s.log.Warn(fmt.Sprintf("unlock refused: too many password re-checks: account=%q from=%q", caller.Username, address))
			}
			writeGauntletProblem(w, http.StatusTooManyRequests, "rate-limited", "Too many attempts", "too many attempts, try again later")
			return
		}
		if !s.users.PasswordMatches(caller.ID, password) {
			// As gauntlet records a wrong password at its own re-checks.
			s.audit.Record(caller.Username, "user.login_failed", caller.Username,
				fmt.Sprintf("outcome=%s method=%s step=recheck from=%q",
					gauntlet.SignInWrongPassword, gauntlet.SignInMethodPassword, s.clientIP(r)))
			w.Header().Set("WWW-Authenticate", `Bearer realm="gate"`)
			writeGauntletProblem(w, http.StatusUnauthorized, "invalid-credentials", "Invalid credentials", "incorrect password")
			return
		}
		s.limiter.ReleaseRecheck(caller.ID, now)

		// Gauntlet reads no body for another account's unlock; it is given
		// an empty one, not the remains of this one.
		pass := r.WithContext(r.Context())
		pass.Body, pass.ContentLength = http.NoBody, 0
		if s.gate.StillSignedIn(pass) != nil {
			// Protect makes the same decision and writes gauntlet's own answer.
			s.gate.Protect(routes).ServeHTTP(w, pass)
			return
		}
		if fresh, ok := s.users.Get(caller.ID); !ok || !fresh.Role.AtLeast(gauntlet.RoleAdmin) {
			writeGauntletProblem(w, http.StatusForbidden, "forbidden", "Not permitted", "insufficient role")
			return
		}
		routes.ServeHTTP(w, pass)
	})
}

// readUnlockPassword reads exactly {"password": "..."}. It answers anything
// else itself and reports false.
func readUnlockPassword(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		Password string `json:"password"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUnlockBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(&body)
	if err == nil {
		// Nothing may follow the one JSON value.
		if _, err = dec.Token(); errors.Is(err, io.EOF) {
			err = nil
		} else if err == nil {
			err = errors.New("data after the JSON value")
		}
	}
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		api.WriteProblem(w, http.StatusRequestEntityTooLarge, "the request body is too large")
		return "", false
	case err != nil || body.Password == "":
		api.WriteProblem(w, http.StatusBadRequest, `the body must be JSON like {"password": "..."}, with your own password`)
		return "", false
	}
	return body.Password, true
}

// writeGauntletProblem writes the problem document gauntlet itself answers
// with for one of its error classes.
func writeGauntletProblem(w http.ResponseWriter, status int, class, title, detail string) {
	problem.WriteBody(w, status, map[string]any{
		"type": gauntletProblems + class, "title": title, "status": status, "detail": detail,
	})
}

// warnLimit lets one warning through per key per unlockWarnEvery. It holds
// at most maxUnlockWarnKeys keys, plus one that any further keys share. The
// zero value is ready to use.
type warnLimit struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (l *warnLimit) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[string]time.Time{}
	}
	if _, known := l.last[key]; !known && len(l.last) >= maxUnlockWarnKeys {
		for k, at := range l.last {
			if now.Sub(at) >= unlockWarnEvery {
				delete(l.last, k)
			}
		}
		if len(l.last) >= maxUnlockWarnKeys {
			key = "" // no client address is empty
		}
	}
	if at, known := l.last[key]; known && now.Sub(at) < unlockWarnEvery {
		return false
	}
	l.last[key] = now
	return true
}
