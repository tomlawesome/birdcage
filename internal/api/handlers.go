package api

import (
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// alertsResponse is GET /api/alerts' body. NextCursor is the paging
// cursor (docs/api/paging.md): a string to pass back as ?cursor=, or nil
// on the last page.
type alertsResponse struct {
	Alerts     []store.Alert `json:"alerts"`
	NextCursor *string       `json:"next_cursor"`
	// NextBefore is the old cursor (#220): the id of the last alert on
	// the page, for ?before=, nil on the last page. Deprecated; goes in
	// the next minor release.
	NextBefore *int64 `json:"next_before"`
}

// handleAlerts serves GET /api/alerts, translating query parameters
// into a store.AlertFilter. Every parse failure is reported as the
// specific thing that was wrong, since these are caller-supplied values
// (unlike a database failure, which is never shown verbatim -- see
// WriteProblem's doc comment).
//
// Alerts come newest first by id (store.ListAlerts: id order is receipt
// order), so the cursor carries the last id shown.
func (h *handler) handleAlerts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	canary, ok := canaryFilter(w, q, "/api/alerts", "instance")
	if !ok {
		return
	}
	filter := store.AlertFilter{
		InstanceID: canary,
		SourceIP:   q.Get("source_ip"),
		Service:    q.Get("service"),
	}

	if v := q.Get("since"); v != "" {
		t, err := parseTimeFilter(v)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "since must be an RFC3339 timestamp, e.g. 2026-01-02T15:04:05Z")
			return
		}
		filter.Since = t
	}
	if v := q.Get("until"); v != "" {
		t, err := parseTimeFilter(v)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "until must be an RFC3339 timestamp, e.g. 2026-01-02T15:04:05Z")
			return
		}
		filter.Until = t
	}
	limit, cursor, ok := readPage(w, q, pageRouteAlerts, alertsPageLimits)
	if !ok {
		return
	}
	filter.Limit = limit
	filter.LookAhead = true
	if cursor != nil {
		if cursor.I < 1 {
			WriteProblem(w, http.StatusBadRequest, errBadCursor.Error())
			return
		}
		filter.Before = cursor.I
	}
	// ?before=<id> is the old cursor (#220), accepted for one release.
	// TODO(next minor release): remove ?before= and next_before.
	if v := q.Get("before"); v != "" {
		if cursor != nil {
			WriteProblem(w, http.StatusBadRequest, "send cursor or before, not both")
			return
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "before must be an integer alert id")
			return
		}
		filter.Before = n
	}

	alerts, err := store.ListAlerts(r.Context(), h.db, filter)
	if err != nil {
		log.Printf("api: list alerts: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}

	more := len(alerts) > limit
	if more {
		alerts = alerts[:limit]
	}
	resp := alertsResponse{Alerts: alerts}
	resp.NextCursor = nextCursor(more, func() pageCursor {
		return pageCursor{R: pageRouteAlerts, I: alerts[len(alerts)-1].ID}
	})
	if more {
		next := alerts[len(alerts)-1].ID
		resp.NextBefore = &next
	}
	writeJSON(w, http.StatusOK, resp)
}

// instancesResponse is GET /api/instances' body.
type instancesResponse struct {
	Instances []store.Instance `json:"instances"`
}

func (h *handler) handleInstances(w http.ResponseWriter, r *http.Request) {
	instances, err := store.ListInstances(r.Context(), h.db)
	if err != nil {
		log.Printf("api: list instances: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, instancesResponse{Instances: instances})
}

// handleStats serves GET /api/stats. h.now, not time.Now directly, is
// what lets TestHandleStatsUsesInjectedNow pin "now" without depending
// on wall-clock time.
func (h *handler) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := store.GetStats(r.Context(), h.db, h.now())
	if err != nil {
		log.Printf("api: get stats: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// canaryWithSelfTest extends store.Canary with #46 slice 2's per-service
// self-test breakdown (item 4: "the API can say, per service,
// pass-at-grade / failed / untested"). store.Canary (internal/store/
// canary.go, slice 1's file, not this slice's to change) already carries
// the run-level summary -- LastSelfTestAt, LastSelfTestPassed,
// SelfTestFailedServices; this adds the per-service grade breakdown
// alongside it without touching that type. The embedded field's own
// fields are promoted to the top level by encoding/json, so the wire
// shape is store.Canary's fields plus one more, "self_test".
type canaryWithSelfTest struct {
	store.Canary
	SelfTest []store.SelfTestServiceResult `json:"self_test,omitempty"`
	// EnrolledAt (#257, ADR-0020 amendment): when the canary was enrolled,
	// the same value and wire shape GET /api/canary already returns
	// (canaryFacts.EnrolledAt). store.Canary keeps its own field out of
	// JSON; this outer field shadows it, so the list carries it read-only.
	// The visitors page hatches the days before the earliest of these.
	EnrolledAt time.Time `json:"enrolled_at"`
}

// canariesResponse is GET /api/canaries' body.
type canariesResponse struct {
	Canaries []canaryWithSelfTest `json:"canaries"`
}

// handleCanaries serves GET /api/canaries?range=<Range>, defaulting to
// store.DefaultRange when range is omitted and rejecting any other
// unrecognized value with 400 (issue #34).
func (h *handler) handleCanaries(w http.ResponseWriter, r *http.Request) {
	window, err := store.ParseRange(r.URL.Query().Get("range"))
	if err != nil {
		WriteProblem(w, http.StatusBadRequest, "range must be one of 15m, 1h, 24h, 14d, 90d")
		return
	}

	canaries, err := store.ListCanaries(r.Context(), h.db, h.now(), window, h.birdcageVersion)
	if err != nil {
		log.Printf("api: list canaries: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}

	out := make([]canaryWithSelfTest, len(canaries))
	for i, c := range canaries {
		out[i] = canaryWithSelfTest{Canary: c, EnrolledAt: c.EnrolledAt}
		// One lookup per canary, the same shape ListCanaries' own
		// applySelfTestState call already makes per canary for the
		// run-level summary -- fleets this build targets are small
		// enough (#46's own module survey: "~50 canaries") that this
		// costs nothing worth a join.
		results, ok, err := store.SelfTestServiceResults(r.Context(), h.db, c.ID)
		if err != nil {
			// A failed lookup is a store fault, not an absent self-test:
			// answering 200 without self_test would look like "never
			// ran" to the page (#224). Fail the whole response instead.
			log.Printf("api: self-test service results for %s: %v", c.ID, err)
			WriteProblem(w, http.StatusInternalServerError, "internal error")
			return
		}
		if ok {
			out[i].SelfTest = results
		}
	}
	writeJSON(w, http.StatusOK, canariesResponse{Canaries: out})
}

// scansResponse is GET /api/scans' body, paged by cursor
// (docs/api/paging.md).
type scansResponse struct {
	Scans      []store.ScanSnapshot `json:"scans"`
	NextCursor *string              `json:"next_cursor"`
	// Truncated is the old "more exist" flag (issue #219), true exactly
	// when NextCursor is set. Deprecated; goes in the next minor release.
	Truncated bool `json:"truncated"`
}

// handleScans serves GET /api/scans[?limit=&cursor=] (#108 slice 1): the
// read-back of recorded Nightjar scan receipts, newest first (by id,
// which is receipt order), same auth posture as GET /api/alerts (the
// sign-in gate, issue #8). ?limit= defaults to 1000 and is clamped to
// 5000 (issue #219, CWE-770).
func (h *handler) handleScans(w http.ResponseWriter, r *http.Request) {
	limit, cursor, ok := readPage(w, r.URL.Query(), pageRouteScans, scansPageLimits)
	if !ok {
		return
	}
	var before int64
	if cursor != nil {
		if cursor.I < 1 {
			WriteProblem(w, http.StatusBadRequest, errBadCursor.Error())
			return
		}
		before = cursor.I
	}
	scans, err := store.ListScanSnapshotsBefore(r.Context(), h.db, before, limit+1) // one more than shown says whether more exist
	if err != nil {
		log.Printf("api: list scan snapshots: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	more := len(scans) > limit
	if more {
		scans = scans[:limit]
	}
	next := nextCursor(more, func() pageCursor {
		return pageCursor{R: pageRouteScans, I: scans[len(scans)-1].ID}
	})
	writeJSON(w, http.StatusOK, scansResponse{Scans: scans, NextCursor: next, Truncated: more})
}

// findingsResponse is GET /api/findings' body. Agents carries one
// store.AgentScanStatus per agent represented (keyed by agent id) --
// issue #109's "marked stale" bullet: a dropped or failed scan leaves
// the previous snapshot (and every finding under it) in place, but with
// nothing fresher standing behind it. Unfiltered, every agent that has
// ever posted a scan appears here, not only ones with open findings
// right now, since staleness is a fact about the agent's last attempt,
// not about any one finding.
type findingsResponse struct {
	Findings   []store.Finding                  `json:"findings"`
	Agents     map[string]store.AgentScanStatus `json:"agents"`
	NextCursor *string                          `json:"next_cursor"`
	// Truncated is the old "more exist" flag (issue #213), true exactly
	// when NextCursor is set. Deprecated; goes in the next minor release.
	Truncated bool `json:"truncated"`
}

// handleFindings serves GET /api/findings[?canary=], issue #109's
// read-back of the findings store. Read-only, same auth posture as every
// other dashboard route (the sign-in gate, #8); there is no write route
// here -- acceptance is the store method and CLI `birdcage findings
// accept` (cmd/birdcage/finding.go), not an API call, per the
// dashboard's read-only rule (dashboardRouteSpecs' own comment).
//
// ?canary= (old name ?agent_id=, one release) narrows to one canary.
// ?state= picks which findings (issue #213): unset, the standing ones
// (open and accepted, what ADR-0010 decision 4 says the table is for);
// "fixed" only resolved ones; "all" every state. Paged by cursor
// (docs/api/paging.md), newest last_seen first, id descending among
// equal last_seen; ?limit= defaults to 1000, clamped to 5000.
func (h *handler) handleFindings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	agentID, ok := canaryFilter(w, q, "/api/findings", "agent_id")
	if !ok {
		return
	}
	filter := store.FindingFilter{AgentID: agentID}
	switch q.Get("state") {
	case "":
		filter.States = []store.FindingState{store.FindingOpen, store.FindingAccepted}
	case "fixed":
		filter.States = []store.FindingState{store.FindingFixed}
	case "all":
	default:
		WriteProblem(w, http.StatusBadRequest, `state must be "fixed" or "all"`)
		return
	}
	limit, cursor, ok := readPage(w, q, pageRouteFindings, findingsPageLimits)
	if !ok {
		return
	}
	if cursor != nil {
		seen, err := cursor.cursorTime()
		if err != nil || cursor.I < 1 {
			WriteProblem(w, http.StatusBadRequest, errBadCursor.Error())
			return
		}
		filter.BeforeSeen, filter.BeforeID = seen, cursor.I
	}
	filter.Limit = limit + 1 // one more than shown says whether more exist
	findings, err := store.ListFindings(r.Context(), h.db, filter)
	if err != nil {
		log.Printf("api: list findings: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	agents, err := store.FindingsStaleness(r.Context(), h.db, agentID)
	if err != nil {
		log.Printf("api: findings staleness: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	more := len(findings) > limit
	if more {
		findings = findings[:limit]
	}
	next := nextCursor(more, func() pageCursor {
		last := findings[len(findings)-1]
		return pageCursor{R: pageRouteFindings, T: last.LastSeen.UTC().Format(time.RFC3339Nano), I: last.ID}
	})
	writeJSON(w, http.StatusOK, findingsResponse{Findings: findings, Agents: agents, NextCursor: next, Truncated: more})
}

// visitorsResponse is GET /api/visitors' body, paged by cursor
// (docs/api/paging.md).
type visitorsResponse struct {
	Visitors []store.Visitor `json:"visitors"`
	// Total is the number of addresses in the range, whatever the cursor
	// and the limit.
	Total      int     `json:"total"`
	NextCursor *string `json:"next_cursor"`
	// NextBefore is the old cursor: the last visitor's last_at, for
	// ?before=, nil on the last page. It cannot split visitors last seen
	// at the same instant; next_cursor can. Deprecated; goes in the next
	// minor release.
	NextBefore *string `json:"next_before"`
}

// handleVisitors serves GET /api/visitors?range=<Range>, defaulting and
// rejecting an unrecognized range exactly like handleCanaries. Visitors
// come newest last_at first, source_ip descending among equal last_at;
// the cursor carries both.
func (h *handler) handleVisitors(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	window, err := store.ParseRange(q.Get("range"))
	if err != nil {
		WriteProblem(w, http.StatusBadRequest, "range must be one of 15m, 1h, 24h, 14d, 90d")
		return
	}

	now := h.now().UTC()
	filter := store.VisitorFilter{Since: now.Add(-window), Until: now}

	limit, cursor, ok := readPage(w, q, pageRouteVisitors, visitorsPageLimits)
	if !ok {
		return
	}
	filter.Limit = limit
	filter.LookAhead = true
	if cursor != nil {
		last, err := cursor.cursorTime()
		if err != nil || cursor.K == "" {
			WriteProblem(w, http.StatusBadRequest, errBadCursor.Error())
			return
		}
		filter.Before, filter.BeforeIP = last, cursor.K
	}
	// ?before=<RFC3339Nano> is the old cursor (#220), accepted for one
	// release. TODO(next minor release): remove ?before= and next_before.
	if v := q.Get("before"); v != "" {
		if cursor != nil {
			WriteProblem(w, http.StatusBadRequest, "send cursor or before, not both")
			return
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "before must be an RFC3339 timestamp, e.g. 2026-01-02T15:04:05Z")
			return
		}
		filter.Before = t
	}

	page, err := store.ListVisitorsPage(r.Context(), h.db, now, filter, h.internalRanges)
	if err != nil {
		log.Printf("api: list visitors: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}

	visitors := page.Visitors
	more := len(visitors) > limit
	if more {
		visitors = visitors[:limit]
	}
	resp := visitorsResponse{Visitors: visitors, Total: page.Total}
	resp.NextCursor = nextCursor(more, func() pageCursor {
		last := visitors[len(visitors)-1]
		return pageCursor{R: pageRouteVisitors, T: last.LastAt.UTC().Format(time.RFC3339Nano), K: last.SourceIP}
	})
	if more {
		next := visitors[len(visitors)-1].LastAt.Format(time.RFC3339Nano)
		resp.NextBefore = &next
	}
	writeJSON(w, http.StatusOK, resp)
}

// historyResponse is GET /api/history's body (issue #56): the window it
// was asked for, every state period overlapping that window, and the
// per-canary per-state totals over it. store.StatePeriod and
// store.StateSummary already carry their own JSON shapes, so this
// envelope adds only the window they all refer to -- without which
// "total_s: 1500" says nothing.
type historyResponse struct {
	Range   string               `json:"range"`
	Since   time.Time            `json:"since"`
	Until   time.Time            `json:"until"`
	Periods []store.StatePeriod  `json:"periods"`
	Summary []store.StateSummary `json:"summary"`
}

// handleHistory serves GET /api/history?range=<Range>&canary=<id>,
// defaulting to store.DefaultRange when range is omitted and rejecting
// any other value with 400, exactly like handleCanaries -- the same
// five ranges the dashboard's picker offers, not a separate set: the
// section used to keep its own 24h/7d/30d list, which meant it could
// show a different window than the range chip said (issue #56 follow-up).
// An unknown canary id is not an error: it matches no periods, the
// same as a canary that has nothing to report.
//
// Canary names travel through this handler as plain JSON strings. They
// are attacker-influenced text -- whoever names a canary chooses them --
// and encoding/json escapes them for transport; making them safe to
// *display* is the frontend's job at the point it renders them
// (SECURITY.md, "Output escaping"), not this handler's to pre-empt by
// stripping or rewriting what an operator typed.
func (h *handler) handleHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rangeParam := q.Get("range")
	window, err := store.ParseRange(rangeParam)
	if err != nil {
		WriteProblem(w, http.StatusBadRequest, "range must be one of 15m, 1h, 24h, 14d, 90d")
		return
	}
	if rangeParam == "" {
		rangeParam = store.DefaultRange
	}

	until := h.now().UTC()
	since := until.Add(-window)

	periods, err := store.ListStatePeriods(r.Context(), h.db, since, until, q.Get("canary"))
	if err != nil {
		log.Printf("api: list state periods: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, historyResponse{
		Range:   rangeParam,
		Since:   since,
		Until:   until,
		Periods: periods,
		Summary: store.SummarizeStatePeriods(periods, since, until),
	})
}

// mailResponse is GET /api/mail's body (issue #55): whether outbound
// mail is configured at all, and how the sending itself is going.
// store.MailStatus already carries its own JSON shape, so this envelope
// adds only the one fact that is not in the database -- an empty outbox
// looks the same whether mail is switched off or has simply had nothing
// to say, and the dashboard needs to tell "mail off" from "mail ok".
//
// Nothing here is a credential or derived from one: no host, no
// username, no address. An operator can see that mail is configured and
// whether it is working; they read their own configuration for the
// rest.
type mailResponse struct {
	Configured bool `json:"configured"`
	store.MailStatus
}

// handleMail serves GET /api/mail. It reports the state of the outbox
// whether or not mail is currently configured: rows left behind by a
// configuration that has since been removed are still owed, and hiding
// them would make a disabled mailer look like a drained one.
//
// last_error is the stored text for the oldest failing message, which
// internal/mail has already scrubbed of the credential before writing
// it (Sender.scrub). It is the one field on this endpoint that carries
// text birdcage did not compose entirely itself -- an SMTP server's own
// rejection -- so the frontend renders it through Svelte's text
// interpolation like every other value (SECURITY.md, "Output
// escaping").
func (h *handler) handleMail(w http.ResponseWriter, r *http.Request) {
	status, err := store.GetMailStatus(r.Context(), h.db)
	if err != nil {
		log.Printf("api: get mail status: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, mailResponse{Configured: h.mailConfigured, MailStatus: status})
}

// handleTrace serves GET /api/trace?range=<Range>. store.Trace already
// carries exactly TraceResponse's shape (frontend/src/lib/types.ts), so
// there is no wrapper struct to build here, unlike handleVisitors'
// pagination envelope.
func (h *handler) handleTrace(w http.ResponseWriter, r *http.Request) {
	rangeParam := r.URL.Query().Get("range")
	window, err := store.ParseRange(rangeParam)
	if err != nil {
		WriteProblem(w, http.StatusBadRequest, "range must be one of 15m, 1h, 24h, 14d, 90d")
		return
	}
	if rangeParam == "" {
		rangeParam = store.DefaultRange
	}

	trace, err := store.ListTrace(r.Context(), h.db, h.now(), rangeParam, window, h.internalRanges, h.birdcageVersion)
	if err != nil {
		log.Printf("api: list trace: %v", err)
		WriteProblem(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, trace)
}
