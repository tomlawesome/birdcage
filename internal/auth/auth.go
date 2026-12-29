// Package auth puts sign-in in front of birdcage's dashboard API, through
// the shared auth module gauntlet (ADR-0005, ADR-0016).
//
// Open builds the module's stores over birdcage's own database (accounts,
// API tokens and sign-in history, each sealed under the operator's key
// file), its HTTP gate, and the background work that goes with it. Wrap
// puts the gate in front of a handler. Close stops the work.
//
// Only the dashboard API needs a sign-in. The canary side (enrolment and
// ingest) runs on its own listeners and never passes through here.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/blocklist"
	"github.com/tomlawesome/gauntlet/gate"
	"github.com/tomlawesome/gauntlet/geoip"
	"github.com/tomlawesome/gauntlet/oidc"
	"github.com/tomlawesome/gauntlet/passkey"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/logging"
)

// sessionIdle is how long a session may sit unused before it ends
// (ADR-0016 decision 6). It is a variable only so tests can shorten it,
// through export_test.go.
var sessionIdle = gauntlet.MaxSessionIdle

// gateNow is the clock the sign-in gate reads; nil means the real clock.
// It is a variable only so tests can move time on (for example past the
// five-minute enrolment window, #281), through export_test.go.
var gateNow func() time.Time

const (
	// productName is the deployment's name in authenticator-app and
	// passkey prompts, and a word no password may be.
	productName = "birdcage"
	// cookieName is the session cookie. gauntlet adds the __Host- prefix
	// itself while SecureCookie is set.
	cookieName = "birdcage_session"
	// csrfValue is the X-Requested-With value the dashboard's API client
	// sends on every request that changes data.
	csrfValue = "birdcage"

	// loginFailures and loginWindow: failed sign-ins allowed per client
	// address and per account in the window before a 429.
	loginFailures = 5
	loginWindow   = time.Minute

	// sweepInterval is how often API tokens are swept (ADR-0016
	// decision 6): expired and orphaned ones are removed, and the owner
	// of one about to expire is told.
	sweepInterval = 24 * time.Hour

	// The three stores. Each name is both the auth_documents row and the
	// label the document is sealed under.
	storeAccounts = "accounts"
	storeTokens   = "tokens"
	storeSignIns  = "signins"

	// sealFloor is the lowest sealed-format version birdcage accepts
	// (#313). Only releases before 0.2.1 wrote version 1. It is a literal,
	// as gauntlet asks, so a gauntlet upgrade cannot move it.
	sealFloor = 2
)

// storeNames is every store, in the order errors and reports name them.
var storeNames = []string{storeAccounts, storeTokens, storeSignIns}

// Config is everything Open needs. Only Key is required.
type Config struct {
	// Key is the key material every store is sealed under: at least
	// persist.MinKeyBytes (32) bytes, read from BIRDCAGE_AUTH_KEY_FILE.
	Key []byte
	// PublicURL is the address people reach the dashboard on
	// (BIRDCAGE_PUBLIC_URL). Passkeys and SSO are wired from it; empty
	// leaves both off.
	PublicURL string
	// AdminPasskeyOverride is BIRDCAGE_AUTH_ADMIN_PASSKEY: "required",
	// "optional" or empty. See AdminPasskeyRule.
	AdminPasskeyOverride string
	// SecureCookie sets the session cookie's Secure attribute (and its
	// __Host- prefix): true whenever the dashboard serves TLS itself or
	// BIRDCAGE_PUBLIC_URL is https.
	SecureCookie bool
	// TrustedProxies are the peers a forwarding header is believed from
	// (BIRDCAGE_TRUSTED_PROXIES). Empty, the default, means headers are
	// ignored and the client is the connecting peer.
	TrustedProxies []netip.Prefix
	// TrustedHops are the entries skipped in the forwarding chain: explicit
	// BIRDCAGE_TRUSTED_PROXIES addresses and CIDRs, never the private
	// shorthand, so a shorthand covering whole client populations cannot be
	// used by a client to step over its own entry. See ProxyTrust.
	TrustedHops []netip.Prefix
	// TrustUnixSocket trusts a proxy connected over the dashboard's unix
	// socket (the entry "unix" in BIRDCAGE_TRUSTED_PROXIES). A unix peer has
	// no IP address, so no prefix can match it. See ClientIPWith.
	TrustUnixSocket bool
	// ClientIPHeader is the forwarding header read for a trusted peer;
	// empty means X-Forwarded-For. See ClientIPWith.
	ClientIPHeader string

	// DataDir is birdcage's data directory. The common-password list
	// refresher and the country data keep their files beneath it. Empty
	// turns the refresher off (the list built into gauntlet is used) and
	// is refused when a country provider is configured.
	DataDir string
	// PasswordListUpdates turns the common-password list refresher on. False
	// (the default): nothing is fetched, DataDir/passwords is neither made nor
	// read, and the list built into gauntlet is used.
	PasswordListUpdates bool

	// Country lookup runs only when a provider is configured: an IPinfo
	// token, or a MaxMind account ID with its licence key. The values are
	// the secrets themselves, read from files by the caller and never
	// logged.
	IPinfoToken       string
	MaxMindAccountID  string
	MaxMindLicenceKey string

	// SSO runs only when OIDCIssuer is set; the client ID and secret go
	// with it (the secret read from a file by the caller).
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
}

// Service is the sign-in layer: the opened stores, the gate and the
// background loops.
type Service struct {
	gate    *gate.Gate
	users   *gauntlet.Store
	limiter *gauntlet.LoginLimiter
	signIns *gauntlet.SignInHistory
	geo     *geoip.Manager
	log     *slog.Logger

	// publicURL is Config.PublicURL, the origin admin writes must come from.
	publicURL string

	codes *heldCodes

	// audit, clientIP and now are the gate's own, for the one password
	// re-check made here (unlockWithPassword).
	audit    auditor
	clientIP func(*http.Request) string
	now      func() time.Time

	// unlockWarns keeps unlockWithPassword's refusal warning rare.
	unlockWarns warnLimit

	cancel    context.CancelFunc
	loops     sync.WaitGroup
	closeOnce sync.Once
}

// Open builds the sign-in layer over database. When there is no account
// yet gauntlet announces the one-time setup code, and the emergency unlock
// code if one is due; Open holds them and logs nothing until the caller
// runs ReleaseCodes, so an Open that fails, or a later start-up step that
// refuses, logs no code. It refuses a short
// key, a key that cannot open the stored documents, and any setting
// gauntlet refuses.
//
// Before any store opens, all three are read, and one still in the old
// sealed format (version 1, from a release before 0.2.1) makes Open fail,
// naming every such store and writing nothing (#313). Open never rewrites
// old data: only ResealOld does, for `birdcage auth reseal`.
//
// Background work starts only once everything has opened: a daily token
// sweep, the common-password list refresher when DataDir is set, and the
// country data refresh when a provider is configured. Close stops it.
func Open(ctx context.Context, database *db.DB, cfg Config, log *slog.Logger) (*Service, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if err := checkKeyLength(cfg.Key); err != nil {
		return nil, err
	}

	// Unwound if a later step fails, so a refused start leaves nothing running.
	var undo []func()
	fail := func(err error) (*Service, error) {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		return nil, err
	}

	// One keyring seals every store; each store's name is its label.
	// Every store is read before anything opens it, and old-format data is
	// refused there (#313); see resealStores.
	keys, err := flooredKeyring(cfg.Key)
	if err != nil {
		return nil, err
	}
	stores := map[string]*persist.Encrypted{}
	for _, name := range storeNames {
		b, err := sealedStore(database, keys, name)
		if err != nil {
			return nil, err
		}
		stores[name] = b
	}
	if err := resealStores(ctx, stores, log); err != nil {
		return nil, err
	}

	// Common-password list. The refresher fetches a signed update once a
	// day (docs/configuration.md); without a data directory to keep it in,
	// the list built into gauntlet is used and nothing is fetched.
	var refresher *blocklist.Refresher
	var passwordList gauntlet.PasswordList
	if cfg.DataDir != "" && cfg.PasswordListUpdates {
		r, err := blocklist.NewRefresher(blocklist.RefreshConfig{
			Dir: filepath.Join(cfg.DataDir, "passwords"),
			Log: log,
		})
		if err != nil {
			return fail(fmt.Errorf("auth: common-password list: %w", err))
		}
		refresher, passwordList = r, r
	}

	accountsDoc := stores[storeAccounts]
	// The setup and unlock codes are held until the caller runs
	// ReleaseCodes, after its own later start-up steps, so an operator
	// never copies a code from a process that then refused to start.
	codes := &heldCodes{log: log, publicURL: cfg.PublicURL}
	users, err := gauntlet.OpenStore(accountsDoc, gauntlet.Options{
		Log:               log,
		ProductName:       productName,
		OnSetupCode:       gauntlet.SetupCodeFunc(codes.setup),
		OnUnlockCode:      gauntlet.UnlockCodeFunc(codes.unlock),
		PasswordBlocklist: passwordList, // nil: gauntlet's built-in list
		// BreachCheck stays nil: no Have I Been Pwned lookups (ADR-0016 decision 6).
	})
	if err != nil {
		return fail(fmt.Errorf("auth: open accounts: %w", explainSealError(storeAccounts, err)))
	}

	tokensDoc := stores[storeTokens]
	tokens, err := gauntlet.OpenTokenStore(tokensDoc, gauntlet.TokenOptions{
		Log: log,
		// Birdcage issues no ingest tokens: canaries keep their own credentials.
		Kinds: []gauntlet.TokenKind{gauntlet.TokenKindAPI},
	})
	if err != nil {
		return fail(fmt.Errorf("auth: open tokens: %w", explainSealError(storeTokens, err)))
	}

	signInsDoc := stores[storeSignIns]
	signIns, err := gauntlet.OpenSignInHistory(signInsDoc, gauntlet.SignInHistoryOptions{Log: log})
	if err != nil {
		return fail(fmt.Errorf("auth: open sign-in history: %w", explainSealError(storeSignIns, err)))
	}
	undo = append(undo, func() { _ = signIns.Close() })

	limiter, err := gauntlet.NewLoginLimiter(loginFailures, loginWindow)
	if err != nil {
		return fail(fmt.Errorf("auth: login limiter: %w", err))
	}
	sessions := gauntlet.NewSessionStore(sessionIdle, gauntlet.MaxSessionLifetime)

	deps := gate.Deps{Users: users, Sessions: sessions, Tokens: tokens, Limiter: limiter, SignIns: signIns}

	// Passkeys are wired only when there is a public URL to anchor them to;
	// they work only where browsers can make them (an IP address or plain
	// http cannot), which is what the admin passkey rule asks about.
	passkeysWired := false
	if cfg.PublicURL != "" {
		rp, err := passkey.New(passkey.Config{PublicURL: cfg.PublicURL, DisplayName: productName})
		if err != nil {
			return fail(fmt.Errorf("auth: passkeys: %w", err))
		}
		deps.Passkeys = rp
		passkeysWired = rp.Status() == gauntlet.PasskeyStatusReady
		if why := passkeysOffReason(rp); why != "" {
			log.Info("passkeys are off: " + why)
		}
	}
	rule, err := AdminPasskeyRule(cfg.PublicURL, passkeysWired, cfg.AdminPasskeyOverride)
	if err != nil {
		return fail(err)
	}

	// SSO, only when configured, and optional: a configuration mistake
	// refuses to start, but an identity provider that cannot be reached
	// leaves SSO off for this run rather than stopping the dashboard,
	// alerts and listeners with it. Password sign-in still works, and SSO
	// returns on the next start once the provider answers. Its redirect
	// address is built from the configured public URL, never from a request.
	if cfg.OIDCIssuer != "" {
		if cfg.PublicURL == "" {
			return fail(errors.New("auth: SSO needs BIRDCAGE_PUBLIC_URL, which its redirect address is built from"))
		}
		// Policy stays zero: SSO group roles are off (ADR-0016 decision 7).
		// A shared issuer with no tenant pin is a configuration mistake, so
		// it is checked here, before the network, and still refuses.
		policy := oidc.Policy{}
		if err := oidc.AllowIssuerWithPolicy(cfg.OIDCIssuer, policy); err != nil {
			return fail(fmt.Errorf("auth: SSO: %w", err))
		}
		client, err := oidc.New(ctx, oidc.Config{
			IssuerURL:    cfg.OIDCIssuer,
			ClientID:     cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSecret,
			RedirectURL:  trimSlash(cfg.PublicURL) + "/api/auth/oidc/callback",
			Policy:       policy,
		})
		if err != nil {
			log.Error(fmt.Sprintf("SSO is unavailable until the next start: %v", err))
		} else {
			state, err := oidc.NewStateCodec()
			if err != nil {
				return fail(fmt.Errorf("auth: SSO: %w", err))
			}
			deps.OIDC, deps.OIDCState = client, state
			log.Info(fmt.Sprintf("SSO on against %s", cfg.OIDCIssuer))
			if users.Count() > 0 && !users.HasLocalAdmin() {
				log.Warn("no admin has a local password, so SSO is the only way in; if the identity provider is down at start, sign-in needs a restart once it answers; a held SSO sign-in is cleared with \"birdcage auth forget-browsers\"")
			}
		}
	}

	// Country, only when a provider is configured.
	var geo *geoip.Manager
	if gcfg, ok, err := geoConfig(cfg, log); err != nil {
		return fail(err)
	} else if ok {
		if geo, err = geoip.New(gcfg); err != nil {
			return fail(fmt.Errorf("auth: country data: %w", err))
		}
		undo = append(undo, func() { _ = geo.Close() })
	}

	audits := auditor{db: database, log: log}
	clientIP := func(r *http.Request) string {
		return ClientIPWith(r, ProxyTrust{Peers: cfg.TrustedProxies, Hops: cfg.TrustedHops, Unix: cfg.TrustUnixSocket}, cfg.ClientIPHeader)
	}
	gcfg := gate.Config{
		CookieName:      cookieName,
		SecureCookie:    cfg.SecureCookie,
		CSRFHeaderValue: csrfValue,
		ProductName:     productName,
		LoginPath:       "/",
		Log:             log,
		ClientIP:        clientIP,
		AdminPasskey:    rule,
		OnEscapeCode:    escapeCode(log),
		Audit:           audits,
		Now:             gateNow, // nil: the real clock
		// A sign-in from a browser or country the account has not used is
		// held until a passkey proves it, or an admin allows it: ADR-0016
		// decision 9, as amended for #189.
		UnusualSignIns: gate.UnusualSignInPolicy{Action: gate.UnusualSignInProve},
		// PasskeySignIn stays off: ADR-0016 decision 7.
	}
	if geo != nil {
		gcfg.Country = geo.Country
	}
	g, err := gate.New(gcfg, deps)
	if err != nil {
		return fail(fmt.Errorf("auth: %w", err))
	}

	loopCtx, cancel := context.WithCancel(ctx)
	s := &Service{
		gate: g, users: users, limiter: limiter, signIns: signIns, geo: geo, log: log,
		publicURL: cfg.PublicURL, codes: codes, audit: audits, clientIP: clientIP, now: time.Now, cancel: cancel,
	}
	if gateNow != nil {
		s.now = gateNow
	}
	s.loop(func() { sweepTokens(loopCtx, g, log) })
	if refresher != nil {
		s.loop(func() { refresher.Run(loopCtx) })
	}
	if geo != nil {
		s.loop(func() { geo.Run(loopCtx) })
	}
	return s, nil
}

// checkKeyLength refuses a key shorter than gauntlet accepts.
func checkKeyLength(key []byte) error {
	if len(key) < persist.MinKeyBytes {
		return fmt.Errorf("auth: the sign-in key is %d bytes; it must be at least %d (BIRDCAGE_AUTH_KEY_FILE)", len(key), persist.MinKeyBytes)
	}
	return nil
}

// flooredKeyring is the keyring every sign-in store is opened with: key,
// refusing any document below sealFloor before the key is tried (#313).
func flooredKeyring(key []byte) (*persist.Keyring, error) {
	keys, err := persist.NewKeyring(key)
	if err != nil {
		return nil, fmt.Errorf("auth: sign-in key: %w", err)
	}
	floored, err := keys.RequireSealVersion(sealFloor)
	if err != nil {
		return nil, fmt.Errorf("auth: sign-in key: %w", err)
	}
	return floored, nil
}

// sealedStore wraps the named auth_documents row in gauntlet's encryption
// under keys, with the store's name as its label.
func sealedStore(database db.Conn, keys *persist.Keyring, name string) (*persist.Encrypted, error) {
	b, err := persist.EncryptWithKeys(authstore.NewBackend(database, name), keys, persist.EncryptOptions{Label: name})
	if err != nil {
		return nil, fmt.Errorf("auth: seal %s: %w", name, err)
	}
	return b, nil
}

// resealStores refuses old-format data and otherwise makes sure each
// store's document is sealed under the current key (#313), through
// gauntlet's Reseal, which writes against the version it read. A store
// already current, or never written, is left alone and not logged; with
// one key and the floor on stores, that is every store. A failure names
// the store and stops start-up; Reseal writes nothing for a document it
// cannot open.
//
// Every store is read before the first is rewritten, so a store sealed
// under another key stops start-up with nothing written to any of them
// (#350), and one error names every store in the old format. The wrong key
// is reported first. Any other read failure is left for Reseal to report.
func resealStores(ctx context.Context, stores map[string]*persist.Encrypted, log *slog.Logger) error {
	var tooOld oldSealError
	for _, name := range storeNames {
		snap, err := stores[name].Load(ctx)
		switch {
		case errors.Is(err, persist.ErrUnknownKey):
			return fmt.Errorf("auth: open the %s store: %w", name, explainSealError(name, err))
		case errors.Is(err, persist.ErrSealTooOld):
			tooOld.stores = append(tooOld.stores, name)
			tooOld.err = err
		case err == nil && snap.Exists:
			tooOld.mixed = true
		}
	}
	if len(tooOld.stores) > 0 {
		return fmt.Errorf("auth: %w", &tooOld)
	}
	for _, name := range storeNames {
		resealed, err := stores[name].Reseal(ctx)
		if err != nil {
			return fmt.Errorf("auth: re-seal the %s store: %w", name, explainSealError(name, err))
		}
		if resealed {
			log.Info(fmt.Sprintf("re-sealed the %s store in the current format", name))
		}
	}
	return nil
}

// wrongKeyError replaces the text of a persist.ErrUnknownKey failure, whose
// own advice (add the key to the keyring) names something birdcage has no
// setting for (#350). It still unwraps to the original error.
type wrongKeyError struct{ err error }

func (e *wrongKeyError) Error() string {
	return "the sign-in data was sealed under a different key from the one BIRDCAGE_AUTH_KEY_FILE holds now. " +
		"Put the original key file back. If nobody changed the key, the stored sign-in data has been replaced or damaged: " +
		"restore the whole database from a backup together with the key file it was made with, " +
		"and check who can write to the database. See \"The key file\" in docs/configuration.md"
}

func (e *wrongKeyError) Unwrap() error { return e.err }

// oldSealError replaces the text of a persist.ErrSealTooOld failure, whose
// own advice (take the floor off, call Reseal) names nothing an operator
// can do in birdcage (#313). It still unwraps to the original error.
type oldSealError struct {
	// stores are the stores in the old format, in storeNames order.
	stores []string
	// mixed is whether another store is already in the current format,
	// which only a release from 0.2.1 on can have written.
	mixed bool
	err   error
}

func (e *oldSealError) Error() string {
	text := "the stored sign-in data (" + strings.Join(e.stores, ", ") + ") is in the old sealed format, which this release refuses; nothing was changed. "
	if e.mixed {
		return text + "The rest is already in the current format, so release 0.2.1 or later has rewritten this database before: " +
			"either a rewrite was interrupted, or an old copy has been put back since. " +
			"Run `birdcage auth reseal` only if you put that copy back yourself or a rewrite was interrupted. " +
			"Otherwise do not run it: restore the whole database from your newest backup, " +
			"and check who can write to the database. See \"Sign-in data in the old format\" in docs/configuration.md"
	}
	return text + "If you have just upgraded from a release before 0.2.1, or you put back a backup made by one, " +
		"stop birdcage and run `birdcage auth reseal` once, then start again. " +
		"If you did neither, someone else has put an old copy back: do not run it, " +
		"restore the whole database from your newest backup, " +
		"and check who can write to the database. See \"Sign-in data in the old format\" in docs/configuration.md"
}

func (e *oldSealError) Unwrap() error { return e.err }

// explainSealError gives err birdcage's own wording when the named sign-in
// store was sealed under another key or in the old format, and returns any
// other error as it is.
func explainSealError(name string, err error) error {
	switch {
	case errors.Is(err, persist.ErrUnknownKey):
		return &wrongKeyError{err}
	case errors.Is(err, persist.ErrSealTooOld):
		return &oldSealError{stores: []string{name}, err: err}
	}
	return err
}

// passkeysOffReason says, for the start-up log, why passkeys are off for
// the public address, or "" when they work. PasskeyStatusUnset gives ""
// too: the address is empty, or one start-up has already refused. Nothing
// from the address but its host name is included.
func passkeysOffReason(rp *passkey.RelyingParty) string {
	switch rp.Status() {
	case gauntlet.PasskeyStatusHostRefused:
		return fmt.Sprintf("the host name in BIRDCAGE_PUBLIC_URL cannot be used for passkeys; they need a full domain name, such as birdcage.example.com (%s)", rp.StatusReason())
	case gauntlet.PasskeyStatusIP:
		return "BIRDCAGE_PUBLIC_URL is an IP address, and browsers do not allow passkeys on one; they need a domain name"
	case gauntlet.PasskeyStatusInsecure:
		return "BIRDCAGE_PUBLIC_URL is not an https address, and passkeys need one"
	}
	return ""
}

// ReleaseCodes writes the setup and unlock codes Open held, in the order
// gauntlet announced them, and lets later ones through. The caller runs it
// once every start-up step that can refuse has passed, so an operator never
// copies a code from a process that then refused to start. Until it runs no
// code reaches the log. Safe to call more than once.
func (s *Service) ReleaseCodes() {
	s.codes.release()
}

// heldCodes keeps the one-time setup and unlock codes gauntlet announces
// while the accounts store opens, and writes them to the log only when
// Service.ReleaseCodes runs, in the words gauntlet's own default log line
// uses. If Open fails, or start-up refuses before ReleaseCodes, they are
// never written. After release, a code
// gauntlet announces later (it re-issues the setup code if a reload finds
// no accounts) is logged at once.
type heldCodes struct {
	log *slog.Logger
	// publicURL is Config.PublicURL; with it the setup-code line also
	// carries <public>/setup#code=<code> (#324). The code rides in the
	// fragment, which a browser never sends, so no request log holds it.
	publicURL string

	mu       sync.Mutex
	released bool
	held     []func()
}

func (h *heldCodes) setup(code string) {
	h.announce(func() {
		line := fmt.Sprintf("no account exists yet -- create the first admin with setup code %s (valid until an account exists or this process restarts)", code)
		if h.publicURL != "" {
			line += fmt.Sprintf(" -- or open %s/setup#code=%s", trimSlash(h.publicURL), code)
		}
		announceCode(h.log, line)
	})
}

func (h *heldCodes) unlock(username, code string) {
	h.announce(func() {
		announceCode(h.log, fmt.Sprintf("sign-in for the admin account %q is disabled after %d failed attempts in a row, and no other admin can unlock it -- "+
			"lift the disable with unlock code %s (valid until the account is unlocked or this process restarts; "+
			"the admin then signs in with their existing password and second factor). "+
			"Without it the disable lifts itself %s after it began",
			username, gauntlet.MaxConsecutiveLoginFailures, code, gauntlet.LoginDisableDuration))
	})
}

// announceCode writes a one-time code's line at Warn, whatever
// BIRDCAGE_LOG_LEVEL says (issue #164): the log is the only channel a code
// reaches, so a raised threshold would leave the operator no way in. Every
// other line keeps following the threshold.
func announceCode(log *slog.Logger, msg string) {
	log.Log(logging.Always(context.Background()), slog.LevelWarn, msg)
}

// escapeCode writes gauntlet's escape code (gate.Config.OnEscapeCode) in
// the words of gauntlet's own default line, through announceCode, so it
// too survives a raised log level.
func escapeCode(log *slog.Logger) gate.EscapeCodeFunc {
	return func(username, address, code string) {
		announceCode(log, fmt.Sprintf("sign-in for the admin account %q from %s was stopped by the unusual-sign-in policy (refused, or held for a code or passkey), and no other admin can act -- "+
			"let that attempt through with escape code %s (valid %d minutes, in the browser that was refused; "+
			"it then signs in with the password and second factor it already proved)",
			username, address, code, int(gate.EscapeCodeLifetime/time.Minute)))
	}
}

func (h *heldCodes) announce(write func()) {
	h.mu.Lock()
	if !h.released {
		h.held = append(h.held, write)
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	write()
}

// release writes every held code, in the order announced, and lets later
// ones through.
func (h *heldCodes) release() {
	h.mu.Lock()
	h.released = true
	held := h.held
	h.held = nil
	h.mu.Unlock()
	for _, write := range held {
		write()
	}
}

// loop runs fn in the background until Close.
func (s *Service) loop(fn func()) {
	s.loops.Add(1)
	go func() {
		defer s.loops.Done()
		fn()
	}()
}

// Close stops the background work and saves the sign-in history. Safe to
// call more than once. It does not close the database.
func (s *Service) Close() {
	s.closeOnce.Do(func() {
		s.cancel()
		s.loops.Wait()
		_ = s.geo.Close() // after Run has returned; a nil Manager is fine
		if err := s.signIns.Close(); err != nil {
			s.log.Warn(fmt.Sprintf("save sign-in history: %v", err))
		}
	})
}

// CountryLookupEnabled reports whether a country provider is configured,
// so country is recorded with each sign-in.
func (s *Service) CountryLookupEnabled() bool { return s.geo != nil }

// Wrap puts sign-in in front of dashboard, the dashboard API handler.
// Everything under /api/ needs a signed-in session, or a read API token
// as a bearer; gauntlet's own routes (/api/auth/ and /api/tokens) are
// served beside it. Everything outside /api/ -- the frontend, whose
// sign-in screen must load without a session -- passes straight to
// dashboard.
//
// A bearer token of kind api is answered by dashboard itself, so it
// reaches exactly the read-only dashboard routes and never gauntlet's
// account or token routes. Call Wrap once, before serving.
//
// Each request dashboard receives carries api.WithCredentialCheck: a
// function that asks again whether the request's credential is still
// valid, so a long-lived response (the event stream) can end after
// sign-out or a token revoke. The answer comes from gauntlet itself:
// the check calls (*gate.Gate).StillSignedIn, which applies every rule
// the gate applies at the door (session expiry, ended sessions, revoked
// or expired tokens, a forced password change) and so nothing is
// duplicated here. Unlike a request through the gate, it changes
// nothing: it does not extend the session's idle expiry, so an open
// stream idles its session out like any other client (#190).
func (s *Service) Wrap(dashboard http.Handler) http.Handler {
	return s.wrap(dashboard, nil)
}

// WrapWithAdmin is Wrap with the admin write routes (#227) mounted under
// /api/admin/. They are on the session side only (the inner mux), so a
// bearer token, which Wrap answers from dashboard, finds nothing there and
// gets dashboard's 404. admin is guarded here, not by itself: a token in
// the request context is 403, the account must be an admin, the request
// must carry X-Requested-With, and an Origin matching Config.PublicURL --
// or, with no Origin, Sec-Fetch-Site: same-origin (with no PublicURL every
// admin write is refused, and one warning is logged here) (OWASP CSRF Prevention
// Cheat Sheet, verifying origin with standard headers). Refusals are RFC
// 9457 problem+json. The signed-in username reaches admin through
// api.WithActor. Call it once instead of Wrap, before serving.
func (s *Service) WrapWithAdmin(dashboard, admin http.Handler) http.Handler {
	if originOf(s.publicURL) == "" {
		s.log.Warn("BIRDCAGE_PUBLIC_URL is not set (or is not an http(s) address): the admin actions on the canary page (run a self-test, maintenance, delete protected alerts) and sending a test phone alert are refused until it is")
	}
	return s.wrap(dashboard, admin)
}

// BackgroundHeader marks a request the dashboard made by itself, not one a
// person caused. A client that marks every request only times itself out sooner.
const BackgroundHeader = "X-Birdcage-Background"

func (s *Service) wrap(dashboard, admin http.Handler) http.Handler {
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check := func() bool { return s.gate.StillSignedIn(r) == nil }
		dashboard.ServeHTTP(w, r.WithContext(api.WithCredentialCheck(r.Context(), check)))
	})
	// A read API token never reaches an admin-only read (#49 K6): it gets
	// the 404 a token gets on every admin route.
	s.gate.Handle(gauntlet.TokenKindAPI, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if api.AdminOnlyRead(r.URL.Path) {
			api.WriteProblem(w, http.StatusNotFound, "")
			return
		}
		guarded.ServeHTTP(w, r)
	}))

	routes := s.gate.Routes()
	inner := http.NewServeMux()
	inner.Handle("/api/auth/", routes)
	// The same pattern gauntlet's own mux has, on the same kind of mux: a
	// request that would match its unlock route matches this one first.
	inner.Handle("POST /api/auth/users/{id}/unlock", s.unlockWithPassword(routes))
	inner.Handle("/api/tokens", routes)
	inner.Handle("/api/tokens/", routes)
	if admin != nil {
		inner.Handle("/api/admin/", s.adminGuard(admin))
	}
	inner.Handle("/api/settings/", s.adminReadGuard(guarded))
	inner.Handle("/api/", guarded)
	counted := s.gate.Protect(inner)
	background := s.gate.ProtectBackground(inner)
	// The dashboard marks the requests it makes by itself (the 30 s poll, the
	// refresh a pushed event triggers); those apply Protect's rules but do not
	// move the session's idle expiry (#190). Everything else counts as activity.
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An EventSource cannot send the mark and reconnects on its own, so
		// the stream is always background. The mark counts only on a GET with
		// no Authorization header (#258 SEC-8): the dashboard's own polls are
		// cookie GETs, and a marked Bearer request or a marked write must
		// still record its use and move the idle expiry.
		marked := r.Header.Get(BackgroundHeader) == "1" && r.Method == http.MethodGet && r.Header.Get("Authorization") == ""
		if marked || (r.Method == http.MethodGet && r.URL.Path == "/api/stream") {
			background.ServeHTTP(w, r)
			return
		}
		counted.ServeHTTP(w, r)
	})

	outer := http.NewServeMux()
	outer.Handle("/api/", protected)
	outer.Handle("/", dashboard)
	return outer
}

// adminGuard is the checks in front of the admin write routes. Only the
// session path reaches it (see WrapWithAdmin), so the token and user it
// finds in the context are the gate's own.
func (s *Service) adminGuard(admin http.Handler) http.Handler {
	origin := originOf(s.publicURL)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func(why, detail string) {
			s.log.Warn(fmt.Sprintf("admin route refused: %s: %q %q", why, r.Method, r.URL.Path))
			api.WriteProblem(w, http.StatusForbidden, detail)
		}
		if gate.TokenFromContext(r) != nil {
			refuse("token in context", "an API token cannot use this route")
			return
		}
		user := gate.UserFromContext(r)
		if user == nil || !user.Role.AtLeast(gauntlet.RoleAdmin) {
			refuse("not an admin", "this route needs an admin account")
			return
		}
		if r.Header.Get("X-Requested-With") != csrfValue {
			refuse("no X-Requested-With", "the X-Requested-With header is missing or wrong")
			return
		}
		if origin == "" {
			s.log.Warn(fmt.Sprintf("admin route refused: no public URL: %q %q", r.Method, r.URL.Path))
			api.WriteProblemKind(w, http.StatusForbidden, "admin-writes-off", "admin changes are off until BIRDCAGE_PUBLIC_URL is set", nil)
			return
		}
		if !sameOrigin(r, origin) {
			s.log.Warn(fmt.Sprintf("admin route refused: origin: %q %q", r.Method, r.URL.Path))
			api.WriteProblemKind(w, http.StatusForbidden, "wrong-address", "the request did not come from this dashboard", map[string]any{"public_url": origin})
			return
		}
		admin.ServeHTTP(w, r.WithContext(api.WithActor(r.Context(), user.Username)))
	})
}

// adminReadGuard is the check in front of a dashboard read only an admin
// may make (api.AdminOnlyRead): no token in the context, an admin account.
// A read changes nothing, so the write routes' header and origin checks do
// not apply. It also hands the read the accounts' holds, which only this
// package can list (issue #189).
func (s *Service) adminReadGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gate.TokenFromContext(r) != nil {
			s.log.Warn(fmt.Sprintf("admin read refused: token in context: %q %q", r.Method, r.URL.Path))
			api.WriteProblem(w, http.StatusForbidden, "an API token cannot use this route")
			return
		}
		if user := gate.UserFromContext(r); user == nil || !user.Role.AtLeast(gauntlet.RoleAdmin) {
			s.log.Warn(fmt.Sprintf("admin read refused: not an admin: %q %q", r.Method, r.URL.Path))
			api.WriteProblem(w, http.StatusForbidden, "this route needs an admin account")
			return
		}
		next.ServeHTTP(w, r.WithContext(api.WithSignInHolds(r.Context(), s.signInHolds)))
	})
}

// sameOrigin is the Origin / Fetch Metadata check: a present Origin must
// equal the dashboard's own (origin, from BIRDCAGE_PUBLIC_URL); with none,
// the browser must say Sec-Fetch-Site: same-origin. With no public URL
// configured there is nothing to check against and no fallback is taken
// on trust: every request is refused.
func sameOrigin(r *http.Request, origin string) bool {
	if origin == "" {
		return false
	}
	if got := r.Header.Get("Origin"); got != "" {
		return originOf(got) == origin
	}
	return r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

// originOf reduces a URL to its lower-case scheme://host[:port] origin,
// with a default port dropped, or "" if it is not an absolute http(s) URL.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	defaultPort := (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443")
	if port != "" && !defaultPort {
		host += ":" + port
	}
	return strings.ToLower(u.Scheme) + "://" + host
}

// geoConfig builds the country-data settings, or reports false when no
// provider is configured.
func geoConfig(cfg Config, log *slog.Logger) (geoip.Config, bool, error) {
	gcfg := geoip.Config{Log: log}
	switch {
	case cfg.IPinfoToken != "" && (cfg.MaxMindAccountID != "" || cfg.MaxMindLicenceKey != ""):
		return geoip.Config{}, false, errors.New("auth: configure one country provider, IPinfo or MaxMind, not both")
	case cfg.IPinfoToken != "":
		gcfg.Source = geoip.SourceIPinfo
		gcfg.IPinfo = geoip.IPinfoKey{Token: cfg.IPinfoToken}
	case cfg.MaxMindAccountID != "" || cfg.MaxMindLicenceKey != "":
		gcfg.Source = geoip.SourceMaxMind
		gcfg.MaxMind = geoip.MaxMindKey{AccountID: cfg.MaxMindAccountID, LicenceKey: cfg.MaxMindLicenceKey}
	default:
		return geoip.Config{}, false, nil
	}
	if cfg.DataDir == "" {
		return geoip.Config{}, false, errors.New("auth: country data needs a data directory to keep its file in")
	}
	// Provider data, downloaded again on demand: kept out of backups.
	gcfg.Dir = filepath.Join(cfg.DataDir, "geoip")
	return gcfg, true, nil
}

// sweepTokens runs the token maintenance pass at once and then daily,
// until ctx ends.
func sweepTokens(ctx context.Context, g *gate.Gate, log *slog.Logger) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		res, err := g.SweepTokens(ctx, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn(fmt.Sprintf("sweep API tokens: %v", err))
		case res.Removed+res.Warned+res.Orphaned > 0:
			log.Info(fmt.Sprintf("swept API tokens: %d removed, %d warned of expiry, %d orphaned", res.Removed, res.Warned, res.Orphaned))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// StepUp re-checks the signed-in admin's password and a second step before
// a sensitive action (#49), through the sign-in library's own hook for
// application routes (gauntlet ADR-0017). It writes every refusal itself.
// It maps api.StepUpProof onto the library's type so internal/api need not
// import the library.
func (s *Service) StepUp(w http.ResponseWriter, r *http.Request, proof api.StepUpProof) bool {
	return s.gate.StepUp(w, r, gate.StepUpProof{Password: proof.Password, Code: proof.Code, Assertion: proof.Assertion})
}
