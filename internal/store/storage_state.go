package store

// Issue #49 slice 3c-1: the one display state the dashboard's top-bar item
// and band draw, derived from the stored facts by a single pure function (C12,
// C13), so the screen cannot drift from the store.

// The storage and protected ids of GET /api/storage (round 29's state ids).
const (
	StorageRoom       = "room"
	StorageClose      = "close"
	StorageRemoved    = "removed"
	StorageKeepBroken = "keep-broken"
	StorageOver       = "over"
	StorageNoLimit    = "no-limit"

	ProtectedOK   = "ok"
	ProtectedNear = "protected"
	ProtectedFull = "protected-full"
)

// StorageState is what the route reports: Show is the one state drawn ("" =
// nothing, null on the wire), Storage and Protected the two it is chosen from.
type StorageState struct {
	Show      string
	Storage   string
	Protected string
}

// atLeast80 reports used*10 >= limit*8 without overflow.
func atLeast80(used, limit int64) bool {
	return used >= limit/5*4+(limit%5*4+4)/5
}

// DeriveStorageState is C12 and C13. used and limit are st.Totals.Bytes() and
// st.MaxBytes; the protected pair is st.Totals.ProtectedBytes() and
// st.ProtectedMaxBytes, judged live as the protected-store check judges them.
func DeriveStorageState(st AlertBudgetStatus) StorageState {
	used, limit := st.Totals.Bytes(), st.MaxBytes
	var out StorageState
	switch {
	case limit <= 0:
		out.Storage = StorageNoLimit
	case st.State == BudgetStateOver && used > limit:
		out.Storage = StorageOver
	case !st.EpisodeStartedAt.IsZero() && atLeast80(used, limit):
		out.Storage = StorageRemoved
		if st.EpisodeMaxStep >= 4 {
			out.Storage = StorageKeepBroken
		}
	case atLeast80(used, limit):
		out.Storage = StorageClose
	default:
		out.Storage = StorageRoom
	}
	switch protectedLevelFor(st.Totals.ProtectedBytes(), st.ProtectedMaxBytes) {
	case 100:
		out.Protected = ProtectedFull
	case 80:
		out.Protected = ProtectedNear
	default:
		out.Protected = ProtectedOK
	}
	switch {
	case out.Storage != StorageRoom && out.Storage != StorageNoLimit:
		out.Show = out.Storage
	case out.Protected != ProtectedOK:
		out.Show = out.Protected
	}
	return out
}
