package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// SelfReport is the agent's heartbeat body (#48 item 6, #32 item 6):
// queue depth, log-read status, last event seen, and the agent's own
// version -- what #45's "silent" and "not delivering" canary states
// stand on, since birdcage never connects to the agent to check on it
// directly.
//
// Dropped, Rejected, EventIDCollisions and PositionFound (#48's
// process-composition note, gap 3) are plain values, not pointers: a
// running agent always knows these -- MemQueue.Dropped(),
// RejectedCount() and the collision count are cumulative counters that
// start at zero, and PositionFound comes from every tailer resume -- so
// there is never a "the agent has no opinion yet" case to represent on
// this side. The nil-vs-zero distinction those fields need lives on the
// wire (wireHeartbeat below) and in storage, for the benefit of an agent
// built before this change, which never populates a SelfReport at all.
type SelfReport struct {
	QueueDepth        int
	LogReadOK         bool
	LastEventID       string
	AgentVersion      string
	Dropped           int64
	Rejected          int64
	EventIDCollisions int64
	PositionFound     bool

	// PoisonerNames is the bait names this canary is asking for, comma
	// separated (#86 slice D) -- the agent's own record of what it settled
	// on, which may be the operator's list from enrolment or names it
	// derived from its own hostname. Empty when the poisoner road is off,
	// which is an ordinary state and is why the wire field below is
	// omitempty rather than a zero value birdcage would store.
	PoisonerNames string

	// OpenCanaryUp is issue #132's own addition: the result of this
	// agent's own per-heartbeat port probe of OpenCanary
	// (internal/agent/readiness), now that OpenCanary runs in its own
	// container and the agent no longer supervises it as a child process
	// that would tell it when it died (#69, superseded). Unlike the
	// fields above, this genuinely can have "no opinion yet": *bool, nil
	// when the probe could not even be attempted -- OpenCanary's own
	// configuration could not be read, or it names no port at all -- and
	// non-nil otherwise, true only when every configured module answered.
	OpenCanaryUp *bool

	// SMBLureUp and SNMPUp (#243): whether the SMB lure answers a bare
	// connection to 445, and whether the SNMP listener is active. nil
	// means that listener is configured off on this agent (the SMB audit
	// path unset, the SNMP road off); false means configured but not
	// answering.
	SMBLureUp *bool
	SNMPUp    *bool

	// SNMPPort (#235) is the UDP port the SNMP listener really bound, so
	// birdcage's self-test and canary page stop assuming 161. nil when
	// there is none (SNMP off, or the bind failed); the wire field is
	// then left out, never sent as 0.
	SNMPPort *int

	// SettingsHash is issue #124's own addition: SettingsHash's own
	// digest of this agent's currently-effective per-canary settings
	// (cmd/mockingbird's own record of what it last validated and
	// applied from a birdcage push, or nothing at all if birdcage has
	// never pushed one). Empty until this canary has an effective
	// setting to hash, which is an ordinary state for a canary running
	// on its environment variables alone -- see
	// handleHoneypotHeartbeat's own comment on why an empty hash is
	// never treated as "settings differ".
	SettingsHash string
}

// wireHeartbeat mirrors internal/ingest/heartbeat.go's ingestHeartbeat
// field-for-field -- deliberately, since this package must never import
// internal/ingest. CanaryID is not carried here: identity comes from the
// token on every route on this submux (#32: "the canary is the token's,
// whatever the body says"), so there is nothing for this client to name.
//
// Dropped, Rejected, EventIDCollisions and PositionFound are pointers so
// that, if some future caller ever leaves a SelfReport's new fields at
// their Go zero value because it genuinely doesn't know them, the wire
// body can still omit them rather than claim zero -- the same
// omitempty-on-a-nil-pointer test in heartbeat_test.go's old-shape case
// proves the ingest side accepts. SendHeartbeat below always sends
// non-nil pointers for a real SelfReport.
type wireHeartbeat struct {
	QueueDepth        int    `json:"queue_depth"`
	LogReadOK         bool   `json:"log_read_ok"`
	LastEventID       string `json:"last_event_id,omitempty"`
	AgentVersion      string `json:"agent_version,omitempty"`
	Dropped           *int64 `json:"dropped,omitempty"`
	Rejected          *int64 `json:"rejected,omitempty"`
	EventIDCollisions *int64 `json:"event_id_collisions,omitempty"`
	PositionFound     *bool  `json:"position_found,omitempty"`
	PoisonerNames     string `json:"poisoner_names,omitempty"`
	SettingsHash      string `json:"settings_hash,omitempty"`
	OpenCanaryUp      *bool  `json:"opencanary_up,omitempty"`
	SMBLureUp         *bool  `json:"smb_lure_up,omitempty"`
	SNMPUp            *bool  `json:"snmp_up,omitempty"`
	SNMPPort          *int   `json:"snmp_port,omitempty"`
}

// heartbeatResponse is POST /ingest/heartbeat's response body (issue
// #124): `ok` alone, unchanged from before this issue, or `ok` beside a
// `settings` object naming birdcage's full current per-canary settings
// for this agent -- sent only when it differs from the SettingsHash this
// heartbeat reported. Settings is nil, not an empty map, when birdcage
// has nothing to push, which is the ordinary case for a canary nobody
// has ever set a setting for.
type heartbeatResponse struct {
	OK       bool              `json:"ok"`
	Settings map[string]string `json:"settings,omitempty"`
}

// SendHeartbeat posts report to POST /ingest/heartbeat on token,
// returning the settings birdcage pushed back (issue #124), if any --
// nil when birdcage sent none, which is the ordinary case whenever
// report.SettingsHash already matches what birdcage has stored, or
// birdcage has nothing stored for this canary at all.
//
// A non-nil error is ErrUnauthorized or a *RetryableError (429, 5xx, a
// malformed response, or any status this package does not otherwise
// recognize -- including 404, "unknown canary": a live token naming a
// canary birdcage has no row for is a real but unusual state
// (internal/ingest/heartbeat.go's own comment on ErrCanaryNotFound), and
// there is nothing more useful for this package to do about it than let
// the caller's normal heartbeat cadence try again). #32's fail-closed
// rule -- "invalid heartbeat body -> 4xx, recorded; the canary's
// last-seen does NOT advance" -- is enforced entirely on birdcage's
// side; this function just reports whichever status came back. A
// malformed response body on an otherwise-200 response is treated the
// same as no settings pushed -- the heartbeat itself still succeeded,
// and the next heartbeat's hash mismatch will ask again.
func (c *Client) SendHeartbeat(ctx context.Context, token string, report SelfReport) (map[string]string, error) {
	body, err := json.Marshal(wireHeartbeat{
		QueueDepth:        report.QueueDepth,
		LogReadOK:         report.LogReadOK,
		LastEventID:       report.LastEventID,
		AgentVersion:      report.AgentVersion,
		Dropped:           &report.Dropped,
		Rejected:          &report.Rejected,
		EventIDCollisions: &report.EventIDCollisions,
		PositionFound:     &report.PositionFound,
		PoisonerNames:     report.PoisonerNames,
		SettingsHash:      report.SettingsHash,
		OpenCanaryUp:      report.OpenCanaryUp,
		SMBLureUp:         report.SMBLureUp,
		SNMPUp:            report.SNMPUp,
		SNMPPort:          report.SNMPPort,
	})
	if err != nil {
		return nil, fmt.Errorf("client: encode heartbeat: %w", err)
	}

	resp, doErr := c.post(ctx, "/ingest/heartbeat", token, body)
	if doErr != nil {
		return nil, doErr
	}
	defer closeBody(resp)

	switch resp.StatusCode {
	case http.StatusOK:
		var out heartbeatResponse
		// decodeBounded, not a raw json.Decoder: every other response
		// this package reads is capped at maxResponseBytes (#48: "no
		// unbounded reads"), and this was the one decode site that
		// skipped it.
		if err := decodeBounded(resp.Body, &out); err != nil {
			return nil, nil
		}
		return out.Settings, nil
	case http.StatusUnauthorized:
		return nil, ErrUnauthorized
	default:
		return nil, retryable(fmt.Errorf("client: heartbeat: unexpected status %d (%s)", resp.StatusCode, errorMessage(resp)))
	}
}

// CommonHeartbeat is the heartbeat body every agent kind can send (issue
// #106, ADR-0009's own promise: "the small common part -- agent version,
// last contact -- is shared; the rest belongs to the kind"). A kind with
// a richer self-report -- Honeypot's SelfReport, above -- sends that
// instead; this is for a kind with nothing more honest to say, Nightjar
// today (cmd/nightjar has no log tailer, no queue, nothing SelfReport's
// other fields could report truthfully).
type CommonHeartbeat struct {
	AgentVersion string

	// Run is ADR-0012 decision 9: the scanner's own report of where an
	// ordered scan (a `scan` command's run_id) currently stands. Sent
	// immediately on every stage change, outside the ordinary heartbeat
	// tick, and repeated on every ordinary tick until the run is
	// answered. Nil on every heartbeat that is not reporting a run --
	// which is every heartbeat a timer scan or an idle scanner sends.
	Run *RunReport

	// DBRefresh is ADR-0012 decision 10: present on every heartbeat
	// while the vulnerability database refresh has been failing since
	// its last success, omitted entirely once healthy again -- so
	// birdcage learns of a failing refresh within one heartbeat
	// interval, never waiting on a 24-hour poll.
	DBRefresh *DBRefreshReport
}

// RunReport is CommonHeartbeat's per-stage report of one ordered scan.
type RunReport struct {
	RunID string
	Stage string
}

// DBRefreshReport is CommonHeartbeat's report of a failing vulnerability
// database refresh. LastOKAt is the zero time when no refresh has ever
// succeeded; FailingSince is never zero when this struct is sent at all
// (dbRefreshReportIfFailing in cmd/nightjar only builds one once a
// failure has been recorded).
type DBRefreshReport struct {
	LastOKAt     time.Time
	FailingSince time.Time
	LastError    string
}

// wireCommonHeartbeat mirrors internal/ingest/heartbeat.go's own
// ingestCommonHeartbeat field-for-field -- deliberately, matching
// wireHeartbeat's own stance on never importing internal/ingest.
// CanaryID is not carried here for the same reason wireHeartbeat omits
// it: identity comes from the token on every route on this submux.
type wireCommonHeartbeat struct {
	AgentVersion string               `json:"agent_version,omitempty"`
	Run          *wireRunReport       `json:"run,omitempty"`
	DBRefresh    *wireDBRefreshReport `json:"db_refresh,omitempty"`
}

type wireRunReport struct {
	RunID string `json:"run_id"`
	Stage string `json:"stage"`
}

// wireDBRefreshReport carries last_ok_at and failing_since as explicit
// nulls when unknown/zero, matching the wire contract's own
// "<RFC3339>|null" shape -- unlike most of this package's optional
// fields, these are never simply omitted, since their presence (even as
// null) is what tells birdcage this object is the real db_refresh
// report and not absent.
type wireDBRefreshReport struct {
	LastOKAt     *string `json:"last_ok_at"`
	FailingSince *string `json:"failing_since"`
	LastError    string  `json:"last_error"`
}

// rfc3339OrNil renders t as an RFC3339 string pointer, or nil when t is
// the zero time -- the wire shape wireDBRefreshReport's own fields need.
func rfc3339OrNil(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// SendCommonHeartbeat posts report to POST /ingest/heartbeat on token,
// in the common-only shape internal/ingest's handler requires of every
// kind but Honeypot -- DisallowUnknownFields there refuses a body
// carrying any of SelfReport's own fields, so this function must never
// be used to send one. Same status handling as SendHeartbeat.
func (c *Client) SendCommonHeartbeat(ctx context.Context, token string, report CommonHeartbeat) error {
	wire := wireCommonHeartbeat{AgentVersion: report.AgentVersion}
	if report.Run != nil {
		wire.Run = &wireRunReport{RunID: report.Run.RunID, Stage: report.Run.Stage}
	}
	if report.DBRefresh != nil {
		wire.DBRefresh = &wireDBRefreshReport{
			LastOKAt:     rfc3339OrNil(report.DBRefresh.LastOKAt),
			FailingSince: rfc3339OrNil(report.DBRefresh.FailingSince),
			LastError:    report.DBRefresh.LastError,
		}
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return fmt.Errorf("client: encode common heartbeat: %w", err)
	}

	resp, doErr := c.post(ctx, "/ingest/heartbeat", token, body)
	if doErr != nil {
		return doErr
	}
	defer closeBody(resp)

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return ErrUnauthorized
	default:
		return retryable(fmt.Errorf("client: common heartbeat: unexpected status %d (%s)", resp.StatusCode, errorMessage(resp)))
	}
}
