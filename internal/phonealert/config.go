// Package phonealert sends an alert to the operator's phone for the few
// events that cannot wait until the next sign-in (issue #60): one HTTP POST
// to the operator's own ntfy server, to their Apprise API server, or both.
//
// Delivery is best effort. The event is recorded first, by whoever offers
// the alert; the alert is an extra signal and never the record. Service has
// one bounded queue and one worker for each channel, retries with backoff
// and jitter, and limits repeats.
//
// The ntfy token, the Apprise password and the Apprise key are secrets. The
// key is part of the request path, so no request address and no net/http
// error is ever logged or returned: a failure is one of the fixed Reasons.
package phonealert

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/tomlawesome/birdcage/internal/startcheck"
)

// The environment variables cmd/birdcage reads for phone alerts, named here
// next to the rules that check them so a refusal can say which to fix.
const (
	// EnvNtfyURL is the base address of the ntfy server. No path.
	EnvNtfyURL = "BIRDCAGE_ALERTS_NTFY_URL"
	// EnvNtfyTopic is the one topic alerts are published to.
	EnvNtfyTopic = "BIRDCAGE_ALERTS_NTFY_TOPIC"
	// EnvNtfyTokenFile names the file holding the access token. There is
	// no variable for the token itself: the environment is visible in
	// /proc and inherited by child processes.
	EnvNtfyTokenFile = "BIRDCAGE_ALERTS_NTFY_TOKEN_FILE"
	// EnvAppriseURL is the base address of the Apprise API server. A path
	// prefix is allowed, for one behind a reverse proxy.
	EnvAppriseURL = "BIRDCAGE_ALERTS_APPRISE_URL"
	// EnvAppriseKey is the saved configuration's ID on that server.
	// Whoever has it can send through it, so it is kept out of logs.
	EnvAppriseKey = "BIRDCAGE_ALERTS_APPRISE_KEY"
	// EnvAppriseTag optionally picks the services that get the alert.
	EnvAppriseTag = "BIRDCAGE_ALERTS_APPRISE_TAG"
	// EnvAppriseUser is the optional Basic Auth user.
	EnvAppriseUser = "BIRDCAGE_ALERTS_APPRISE_USER"
	// EnvApprisePasswordFile names the file holding that user's password.
	EnvApprisePasswordFile = "BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE"
	// EnvCAFile optionally names a PEM bundle to check both servers'
	// certificates against instead of the system roots. There is no
	// setting that skips the check.
	EnvCAFile = "BIRDCAGE_ALERTS_CA_FILE"
	// EnvAllowHTTP is "true" to allow an http address, which sends the
	// token and the password unprotected.
	EnvAllowHTTP = "BIRDCAGE_ALERTS_ALLOW_HTTP"
)

var (
	ntfyEnvNames    = []string{EnvNtfyURL, EnvNtfyTopic, EnvNtfyTokenFile}
	appriseEnvNames = []string{EnvAppriseURL, EnvAppriseKey, EnvAppriseTag, EnvAppriseUser, EnvApprisePasswordFile}

	topicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// keyPattern is Apprise API's own rule for a configuration's ID
	// (CONFIG_KEY_MAX_LENGTH in apprise_api/api/utils.py, v2.4.0).
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// Config is a validated set of settings, built by Load. Its zero value has
// no channel. The secrets are in unexported fields; do not print a Config.
type Config struct {
	// Ntfy and Apprise are nil when that channel is not set up.
	Ntfy    *NtfyConfig
	Apprise *AppriseConfig
	// RootCAs is what certificates are checked against, nil for the
	// system roots, and CAFile the path it was read from.
	RootCAs *x509.CertPool
	CAFile  string
}

// NtfyConfig is the ntfy channel's settings.
type NtfyConfig struct {
	URL       string // no trailing slash
	Topic     string
	TokenFile string
	host      string // for the log and the status
	token     string
}

// AppriseConfig is the Apprise channel's settings.
type AppriseConfig struct {
	URL          string // no trailing slash
	Tag          string
	User         string
	PasswordFile string
	host         string // for the log and the status
	key          string
	password     string
}

// Loaded is Load's result. Enabled is false when no channel is set up.
// Warnings are for the start-up log and hold no secret.
type Loaded struct {
	Config   Config
	Enabled  bool
	Warnings []string
}

// Load reads and checks every setting without touching the network. A
// channel has all of its settings or none: anything between is an error, so
// a mistake shows at start-up and not when an alert is due.
//
// No error quotes a value: an address may hold a password, and the key is a
// secret.
func Load(getenv func(string) string) (Loaded, error) {
	env := map[string]string{}
	for _, names := range [][]string{ntfyEnvNames, appriseEnvNames, {EnvCAFile, EnvAllowHTTP}} {
		for _, name := range names {
			env[name] = strings.TrimSpace(getenv(name))
			if strings.ContainsFunc(env[name], unicode.IsControl) {
				return Loaded{}, fmt.Errorf("phone alerts: %s contains a control character or a line break", name)
			}
		}
	}

	allowHTTP := false
	switch env[EnvAllowHTTP] {
	case "", "false":
	case "true":
		allowHTTP = true
	default:
		return Loaded{}, fmt.Errorf("phone alerts: %s must be true or false", EnvAllowHTTP)
	}

	var loaded Loaded
	var err error
	if loaded.Config.Ntfy, err = loadNtfy(env, allowHTTP); err != nil {
		return Loaded{}, err
	}
	if loaded.Config.Apprise, err = loadApprise(env, allowHTTP); err != nil {
		return Loaded{}, err
	}
	loaded.Enabled = loaded.Config.Ntfy != nil || loaded.Config.Apprise != nil

	if !loaded.Enabled {
		if allowHTTP {
			loaded.Warnings = append(loaded.Warnings, noChannel(EnvAllowHTTP))
		}
		if env[EnvCAFile] != "" {
			loaded.Warnings = append(loaded.Warnings, noChannel(EnvCAFile))
		}
		return loaded, nil
	}

	if path := env[EnvCAFile]; path != "" {
		if loaded.Config.RootCAs, err = loadCAFile(path); err != nil {
			return Loaded{}, err
		}
		loaded.Config.CAFile = path
	}
	if plain := plainHTTP(loaded.Config); len(plain) > 0 {
		loaded.Warnings = append(loaded.Warnings, fmt.Sprintf(
			"%s is true and %s is an http address: the token or password, and every alert, cross the network unprotected",
			EnvAllowHTTP, strings.Join(plain, " and ")))
	}
	return loaded, nil
}

func loadNtfy(env map[string]string, allowHTTP bool) (*NtfyConfig, error) {
	if on, err := channelOn(env, ntfyEnvNames, ntfyEnvNames); !on {
		return nil, err
	}
	u, err := checkURL(EnvNtfyURL, env[EnvNtfyURL], allowHTTP)
	if err != nil {
		return nil, err
	}
	if u.Path != "" && u.Path != "/" {
		return nil, fmt.Errorf("phone alerts: %s must have no path; the topic goes in %s", EnvNtfyURL, EnvNtfyTopic)
	}
	if !topicPattern.MatchString(env[EnvNtfyTopic]) {
		return nil, fmt.Errorf("phone alerts: %s must be 1 to 64 letters, digits, _ or -", EnvNtfyTopic)
	}
	token, err := secretFile(EnvNtfyTokenFile, env[EnvNtfyTokenFile])
	if err != nil {
		return nil, err
	}
	if strings.ContainsFunc(token, unicode.IsSpace) {
		return nil, fmt.Errorf("phone alerts: the token read from %s contains a space", EnvNtfyTokenFile)
	}
	return &NtfyConfig{
		URL:       strings.TrimRight(u.String(), "/"),
		Topic:     env[EnvNtfyTopic],
		TokenFile: env[EnvNtfyTokenFile],
		host:      u.Host,
		token:     token,
	}, nil
}

func loadApprise(env map[string]string, allowHTTP bool) (*AppriseConfig, error) {
	if on, err := channelOn(env, appriseEnvNames, []string{EnvAppriseURL, EnvAppriseKey}); !on {
		return nil, err
	}
	u, err := checkURL(EnvAppriseURL, env[EnvAppriseURL], allowHTTP)
	if err != nil {
		return nil, err
	}
	if !keyPattern.MatchString(env[EnvAppriseKey]) {
		return nil, fmt.Errorf("phone alerts: %s must be 1 to 128 letters, digits, _ or -", EnvAppriseKey)
	}
	cfg := &AppriseConfig{
		URL:          strings.TrimRight(u.String(), "/"),
		Tag:          env[EnvAppriseTag],
		User:         env[EnvAppriseUser],
		PasswordFile: env[EnvApprisePasswordFile],
		host:         u.Host,
		key:          env[EnvAppriseKey],
	}
	// Basic Auth ends the user name at the first colon (RFC 7617), so the
	// rest would be read as the password.
	if strings.Contains(cfg.User, ":") {
		return nil, fmt.Errorf("phone alerts: %s must not contain a colon", EnvAppriseUser)
	}
	if cfg.PasswordFile == "" {
		return cfg, nil
	}
	if cfg.User == "" {
		return nil, fmt.Errorf("phone alerts: %s is set but %s is not", EnvApprisePasswordFile, EnvAppriseUser)
	}
	cfg.password, err = secretFile(EnvApprisePasswordFile, cfg.PasswordFile)
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

// channelOn reports whether a channel is set up. With only some of what it
// needs it returns an error that names what is missing.
func channelOn(env map[string]string, names, required []string) (bool, error) {
	var set, missing []string
	for _, name := range names {
		if env[name] != "" {
			set = append(set, name)
		}
	}
	for _, name := range required {
		if env[name] == "" {
			missing = append(missing, name)
		}
	}
	if len(set) == 0 {
		return false, nil
	}
	if len(missing) > 0 {
		return false, fmt.Errorf("phone alerts: %s is set but %s is not; set %s, or none of them",
			set[0], strings.Join(missing, " and "), strings.Join(required, ", "))
	}
	return true, nil
}

// checkURL applies the rules both servers' addresses share. url.Parse's own
// error is dropped because it quotes the address.
func checkURL(name, value string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(value)
	switch {
	case err != nil:
		return nil, fmt.Errorf("phone alerts: %s is not a valid address", name)
	case u.Scheme == "http" && !allowHTTP:
		return nil, fmt.Errorf("phone alerts: %s must start with https://; to send over http, unprotected, set %s=true", name, EnvAllowHTTP)
	case u.Scheme != "https" && u.Scheme != "http":
		return nil, fmt.Errorf("phone alerts: %s must start with https://", name)
	case !plainAddress(u):
		return nil, fmt.Errorf("phone alerts: %s must name a host and have no user name, password, query or fragment", name)
	}
	return u, nil
}

// plainAddress reports whether u is a host and at most a path.
func plainAddress(u *url.URL) bool {
	return u.Hostname() != "" && u.User == nil &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

// secretFile reads the secret file a setting names. Its errors leave out the
// path startcheck.SecretFile gives: the secret itself may have been put there
// by mistake.
func secretFile(name, path string) (string, error) {
	secret, err := startcheck.SecretFile(path)
	if err != nil {
		if file, ok := errors.AsType[*os.PathError](err); ok {
			return "", fmt.Errorf("phone alerts: the file %s names cannot be read by uid %d: %w", name, os.Getuid(), file.Err)
		}
		return "", fmt.Errorf("phone alerts: the file %s names is empty", name)
	}
	if strings.ContainsFunc(secret, unicode.IsControl) {
		return "", fmt.Errorf("phone alerts: the secret read from %s contains a control character or a line break", name)
	}
	return secret, nil
}

// loadCAFile refuses a file with no certificate: an empty pool would trust
// nothing and still read as set up.
func loadCAFile(path string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("phone alerts: %s: %w", EnvCAFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("phone alerts: the file " + EnvCAFile + " names holds no PEM certificate")
	}
	return pool, nil
}

// plainHTTP names the settings that hold an http address.
func plainHTTP(cfg Config) []string {
	var out []string
	if cfg.Ntfy != nil && strings.HasPrefix(cfg.Ntfy.URL, "http:") {
		out = append(out, EnvNtfyURL)
	}
	if cfg.Apprise != nil && strings.HasPrefix(cfg.Apprise.URL, "http:") {
		out = append(out, EnvAppriseURL)
	}
	return out
}

func noChannel(name string) string {
	return name + " is set but no phone alert channel is, so it does nothing"
}
