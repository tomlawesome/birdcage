package phonealert

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Level says how urgent an alert is, and so how the phone shows it.
type Level string

const (
	// LevelCritical is "act now". It is never held back in a burst.
	LevelCritical Level = "critical"
	// LevelWarning is "act today".
	LevelWarning Level = "warning"
	// LevelTest is the test alert, sent by Test alone.
	LevelTest Level = "test"
)

// levels is each level in the words of the two servers.
var levels = map[Level]struct {
	ntfyPriority int
	ntfyTag      string
	appriseType  string
}{
	LevelCritical: {5, "rotating_light", "failure"},
	LevelWarning:  {4, "warning", "warning"},
	LevelTest:     {3, "white_check_mark", "info"},
}

// alertKind names what an alert is about, in its key and in the log.
type alertKind string

const (
	// kindDeployTokenReuse is a deploy token presented to enrolment after
	// it was already used.
	kindDeployTokenReuse = alertKind("deploy-token-reuse")

	// The two messages that are not events. Offer refuses both: the
	// service makes them itself.
	kindSummary = alertKind("held-back-summary")
	kindTest    = alertKind("test")
)

// kinds is the closed table of events that send an alert. Adding one is a
// product change made on an issue, and docs/configuration.md lists them.
var kinds = map[alertKind]bool{
	kindDeployTokenReuse: true,
}

// Longest title and text, in characters. Both are far below the sizes at
// which ntfy refuses a title or turns a message into an attachment.
const (
	maxTitle = 100
	maxText  = 500
)

// dashboardPath is the only page an alert links to so far: birdcage has no
// page that shows one audit record.
const dashboardPath = "/"

// Alert is one message for the phone. It has no exported fields and only
// this package makes one, from fixed templates, so a caller cannot put text
// from outside in it. The subject goes in the key and is never sent.
type Alert struct {
	kind        alertKind
	subject     string
	level       Level
	title, text string
	path        string // appended to the public address; "" for no link
}

// DeployTokenReuse is the alert for a deploy token presented a second time.
// sessionID is the enrolment session it belongs to.
func DeployTokenReuse(sessionID string, at time.Time) Alert {
	return Alert{
		kind:    kindDeployTokenReuse,
		subject: sessionID,
		level:   LevelCritical,
		title:   "Birdcage: a deploy token was used twice",
		text: "A deploy token was presented a second time at " + at.UTC().Format("15:04 UTC on 2 Jan") +
			" and was refused. If you did not paste the command twice, someone has a copy of it." +
			" Check the newest agent on the dashboard; the server log has the details.",
		path: dashboardPath,
	}
}

func summaryAlert(held int) Alert {
	return Alert{
		kind:  kindSummary,
		level: LevelWarning,
		title: "Birdcage: more alerts were held back",
		text:  fmt.Sprintf("%d more alerts were held back. Open the dashboard.", held),
		path:  dashboardPath,
	}
}

func testAlert() Alert {
	return Alert{
		kind:  kindTest,
		level: LevelTest,
		title: "Birdcage: test alert",
		text:  "Test alert from Birdcage. If you can read this, phone alerts work.",
	}
}

// Key is what makes two alerts the same one: a key a channel has accepted is
// not sent there again for an hour.
func (a Alert) Key() string { return string(a.kind) + "/" + a.subject }

// offerable reports whether a is an event of the closed table, at a level an
// event may have.
func (a Alert) offerable() bool {
	return kinds[a.kind] && (a.level == LevelCritical || a.level == LevelWarning)
}

// capped returns a with its title and text cut to their limits.
func (a Alert) capped() Alert {
	a.title, a.text = cut(a.title, maxTitle), cut(a.text, maxText)
	return a
}

// cut returns at most the first limit characters of s.
func cut(s string, limit int) string {
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}

// link is where a points, or "" for no link. base is linkBase's answer.
func (a Alert) link(base string) string {
	if base == "" || a.path == "" {
		return ""
	}
	return base + a.path
}

// linkBase is the configured public address in the form links are built
// from, or "" when it is not a plain https address. It never comes from a
// request, whose Host header an attacker chooses.
func linkBase(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil || u.Scheme != "https" || !plainAddress(u) {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}
