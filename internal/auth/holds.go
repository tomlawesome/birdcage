package auth

import (
	"cmp"
	"slices"

	"github.com/tomlawesome/gauntlet"

	"github.com/tomlawesome/birdcage/internal/api"
)

// signInHolds lists every account that is locked out, disabled or has a held
// sign-in now, for GET /api/settings/sign-in-holds (issue #189). It reads the
// account store and changes nothing. A disabled account is not also listed as
// locked: the disabling is what keeps it out.
func (s *Service) signInHolds() []api.SignInHold {
	now := s.now()
	holds := []api.SignInHold{}
	for _, u := range s.users.List() {
		hold := api.SignInHold{ID: u.ID, Username: u.Username}
		switch {
		case u.LoginDisabled(now):
			hold.Kind = api.SignInHoldDisabled
			hold.Until = u.LoginDisabledAt.Add(gauntlet.LoginDisableDuration).UTC()
			holds = append(holds, hold)
		case now.Before(u.LoginLockedUntil):
			hold.Kind = api.SignInHoldLocked
			hold.Until = u.LoginLockedUntil.UTC()
			holds = append(holds, hold)
		}
		if u.HeldSignIn != nil {
			holds = append(holds, api.SignInHold{
				ID: u.ID, Username: u.Username, Kind: api.SignInHoldHeld,
				At: u.HeldSignIn.At.UTC(),
				// gauntlet does not record how the held sign-in was made. An
				// account linked to single sign-on with no password here can
				// only have come that way.
				SSO:     u.OIDCIssuer != "" && !u.LocalPassword(),
				Country: u.HeldSignIn.Country != "",
			})
		}
	}
	rank := map[string]int{api.SignInHoldDisabled: 0, api.SignInHoldHeld: 1, api.SignInHoldLocked: 2}
	slices.SortFunc(holds, func(a, b api.SignInHold) int {
		return cmp.Or(cmp.Compare(rank[a.Kind], rank[b.Kind]), cmp.Compare(a.Username, b.Username))
	})
	return holds
}
