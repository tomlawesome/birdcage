package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/store"
)

// phoneAlertDrain is how long shutdown gives the alerts still queued.
const phoneAlertDrain = 5 * time.Second

var (
	errAlertsUsage     = errors.New("usage: birdcage alerts test")
	errAlertsNotSetUp  = errors.New(`phone alerts are not set up; see docs/configuration.md, "Phone alerts"`)
	errAlertsTooSoon   = errors.New("wait a few seconds")
	errAlertsNotPassed = errors.New("the test alert was not accepted on every channel that is set up")
)

// loadPhoneAlertConfig is the start-up half of the phone alerts (issue #60):
// the settings are checked before the database opens, so a mistake stops
// birdcage here with the setting named. It touches no network: a server that
// is down is no reason not to start.
func loadPhoneAlertConfig(log *slog.Logger) (phonealert.Config, bool) {
	loaded, err := phonealert.Load(os.Getenv)
	if err != nil {
		log.Error(err.Error())
		os.Exit(1)
	}
	for _, warning := range loaded.Warnings {
		log.Warn(warning)
	}
	if !loaded.Enabled {
		log.Info(fmt.Sprintf("neither %s nor %s is set; phone alerts are off", phonealert.EnvNtfyURL, phonealert.EnvAppriseURL))
		return phonealert.Config{}, false
	}
	// Names, addresses and file paths only. The token, the password and the
	// Apprise key are secrets: neither they nor their lengths are logged.
	cfg := loaded.Config
	roots := "system roots"
	if cfg.CAFile != "" {
		roots = phonealert.EnvCAFile + "=" + cfg.CAFile
	}
	if n := cfg.Ntfy; n != nil {
		log.Info(fmt.Sprintf("phone alerts go to ntfy: %s=%s %s=%s %s=%s, certificates checked against %s",
			phonealert.EnvNtfyURL, n.URL, phonealert.EnvNtfyTopic, n.Topic, phonealert.EnvNtfyTokenFile, n.TokenFile, roots))
	}
	if a := cfg.Apprise; a != nil {
		line := fmt.Sprintf("phone alerts go to Apprise: %s=%s", phonealert.EnvAppriseURL, a.URL)
		for _, optional := range []struct{ name, value string }{
			{phonealert.EnvAppriseTag, a.Tag},
			{phonealert.EnvAppriseUser, a.User},
			{phonealert.EnvApprisePasswordFile, a.PasswordFile},
		} {
			if optional.value != "" {
				line += " " + optional.name + "=" + optional.value
			}
		}
		log.Info(line + ", certificates checked against " + roots)
	}
	return cfg, true
}

// startPhoneAlerts builds and starts the one service the server shares, or
// returns nil, which is safe to use, when no channel is set up.
func startPhoneAlerts(cfg phonealert.Config, enabled bool, database *db.DB, publicURL string, log *slog.Logger) *phonealert.Service {
	if !enabled {
		return nil
	}
	service := phonealert.New(cfg, phonealert.Options{Log: log, PublicURL: publicURL, Store: store.NewPhoneAlerts(database)})
	service.Start()
	return service
}

// stopPhoneAlerts gives the queued alerts phoneAlertDrain to go out and logs
// how many did not. It uses a context of its own: the signal that ends
// birdcage has already cancelled main's.
func stopPhoneAlerts(service *phonealert.Service, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), phoneAlertDrain)
	defer cancel()
	if dropped := service.Stop(ctx); dropped > 0 {
		log.Warn(fmt.Sprintf("dropped %d queued phone alerts at shutdown", dropped))
	}
}

// runAlerts implements `birdcage alerts test`: the same checks as start-up,
// then one test alert on each channel, with the audit row, the 10-second limit
// and the stored state all in the database the server uses. It prints one line
// for each channel; the error says why the exit code is not 0.
func runAlerts(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) != 1 || args[0] != "test" {
		return errAlertsUsage
	}
	loaded, err := phonealert.Load(getenv)
	if err != nil {
		return err
	}
	for _, warning := range loaded.Warnings {
		_, _ = fmt.Fprintln(stderr, "warning: "+warning)
	}
	if !loaded.Enabled {
		return errAlertsNotSetUp
	}

	database, err := openCanaryDB()
	if err != nil {
		return err
	}
	defer closeCanaryDB(database)
	service := phonealert.New(loaded.Config, phonealert.Options{
		// Standard output is for the result lines.
		Log:   slog.New(slog.NewTextHandler(stderr, nil)),
		Store: store.NewPhoneAlerts(database),
	})
	defer service.Stop(context.Background())

	result, err := service.Test(context.Background(), database, "cli")
	if errors.Is(err, phonealert.ErrTooSoon) {
		return errAlertsTooSoon
	}
	if err != nil && result.Ntfy.Result == "" {
		return err // nothing was sent
	}
	_, _ = fmt.Fprintf(stdout, "ntfy: %s\napprise: %s\n",
		alertResultText(result.Ntfy, "the token was refused, or may not write to this topic"),
		alertResultText(result.Apprise, "the user name or password was refused"))
	if err != nil {
		return err
	}
	for _, r := range []phonealert.ChannelResult{result.Ntfy, result.Apprise} {
		if r.Reason != nil && *r.Reason != string(phonealert.ReasonNotSetUp) {
			return errAlertsNotPassed
		}
	}
	return nil
}

// alertReasonText is each fixed reason as a sentence. The two that differ by
// channel or by status are in alertResultText.
var alertReasonText = map[phonealert.Reason]string{
	phonealert.ReasonNotSetUp:      "not set up",
	phonealert.ReasonNameNotFound:  "the server's name was not found",
	phonealert.ReasonCannotConnect: "could not connect to the server",
	phonealert.ReasonTimedOut:      "the server did not answer in 10 seconds",
	phonealert.ReasonCertificate:   "the server's certificate is not trusted",
	phonealert.ReasonRedirected:    "the server redirected; set its final address",
	phonealert.ReasonNotFound:      "the server has nothing at this address",
	phonealert.ReasonRateLimited:   "the server is limiting how often birdcage may send",
	phonealert.ReasonServerError:   "the server had an error",
	phonealert.ReasonServiceFailed: "Apprise reported a failed service, or no service has the tag",
}

// alertResultText is what a test came to on one channel. credential is the
// channel's own sentence for a refused token or password.
func alertResultText(r phonealert.ChannelResult, credential string) string {
	if r.Reason == nil {
		return "Accepted by the server; check your phone."
	}
	reason := phonealert.Reason(*r.Reason)
	switch {
	case reason == phonealert.ReasonCredential:
		return credential
	case reason == phonealert.ReasonRefusedStatus && r.Status != nil:
		return fmt.Sprintf("the server refused with status %d", *r.Status)
	}
	if text, ok := alertReasonText[reason]; ok {
		return text
	}
	return *r.Reason
}
