// Shapes match the JSON the Go API sends -- snake_case field names, same
// convention as internal/api's existing routes (see alertsResponse's
// next_cursor). Defined here once so src/lib/api.ts and every later
// slice (the band, tiles, events) import the same types rather than
// each guessing the shape independently.

/** The server sends the lane as a plain string with no closed set; the four
 * known ones are named so they autocomplete, and any other value is allowed. */
export type Lane = 'lan' | 'srv' | 'iot' | 'guest' | (string & {})
/** internal/agentkind's closed set. */
type AgentKind = 'honeypot' | 'scanner'
/** issue #45's ordered health state -- worst-first: token_conflict,
 * silent, not_delivering, self_test_failed, throttled, rotation_stalled,
 * pending, ok. 'pending' (issue #47 steps 7-9) is
 * provisioned-but-not-yet-registered: not a fault, not health -- #45's
 * own third category, outside both the critical and degraded tiers.
 * 'self_test_failed' (issue #46, health.go's StateTestFailed) ranks
 * between not_delivering and throttled, the slot health.go gives it.
 * 'agent_out_of_date' (issue #54) is in the union below.
 *
 * ADR-0012 Part B (issue #130) adds two more, ranked with the state each
 * is a twin of: 'credential_conflict' ties 'token_conflict' -- one live
 * credential (token or certificate) seen from two places at once, same
 * red severity, never auto-cleared. 'renewal_stalled' ties
 * 'rotation_stalled' -- the certificate past its renewal point that
 * hasn't renewed; it becomes 'not_delivering' once the certificate
 * itself expires. 'token_conflict' itself widens under B4 to also mean a
 * superseded certificate still in use, not tokens alone.
 *
 * ADR-0012 decision 10 (issue #116) adds 'db_stale', ranked between
 * 'self_test_failed' and 'throttled': a scanner's vulnerability database
 * refresh has been failing for over 24 hours, birdcage's own clock
 * deciding, never the agent's. Coloured like the nearest existing
 * warning state (rotation_stalled/renewal_stalled's tier), even though
 * it ranks with the critical states above it.
 *
 * 'hits_merged' (issue #45, owner-ratified 2026-09-25) is a honeypot
 * agent whose heartbeat reports a nonzero cumulative event-id collision
 * count -- two log lines folded into one hit. Ranked straight after
 * 'not_delivering', ahead of 'self_test_failed'.
 *
 * 'opencanary_down' (issue #132) is a honeypot whose agent's own
 * per-heartbeat port probe found OpenCanary -- now a separate container,
 * no longer supervised as the agent's own child process (#69,
 * superseded) -- not answering. Ranked beside 'not_delivering', ahead of
 * 'hits_merged'; this placement is the change's own implementation
 * choice, not a ratified precedence (docs/adr/0013-opencanary-own-container.md).
 *
 * 'agent_out_of_date' (issue #48, this frontend slice shipped by #54)
 * ranks between 'renewal_stalled' and 'pending': birdcage's own
 * comparison of the agent's build (`agent_version`) against its own
 * stamped version (`birdcage_version`) found the agent behind.
 * Degraded ('warn') tier, like rotation/renewal stalled -- nothing is
 * missed by an old build, but a protection has quietly lapsed. Never
 * auto-repairs itself the way a heartbeat clears silence; an operator
 * runs the agent's upgrade command on the box (the canary page says how
 * to get one: `upgrade_available`).
 *
 * 'upgrade_in_progress' (issue #54, owner 2026-09-27) ranks straight
 * before 'agent_out_of_date', same degraded tier: an upgrade token was
 * accepted, and until `upgrade_window_until` the old agent may still
 * heartbeat beside the new one without credential_conflict. Clears by
 * itself when the window ends. */
export type CanaryStatus =
  | 'token_conflict'
  | 'credential_conflict'
  | 'silent'
  | 'not_delivering'
  | 'opencanary_down'
  | 'hits_merged'
  | 'self_test_failed'
  | 'db_stale'
  | 'throttled'
  | 'rotation_stalled'
  | 'renewal_stalled'
  | 'upgrade_in_progress'
  | 'agent_out_of_date'
  | 'pending'
  | 'ok'

/** ADR-0012 decision 9 (issue #116): the ordered vocabulary a scan run's
 * stage moves through, forward only. Who sets each one is in the ADR's
 * own table; the frontend only ever reads and labels it (stage.ts). */
export type RunStage = 'ordered' | 'collected' | 'mounts_checked' | 'db_refreshed' | 'scanning' | 'answered'

/** Who asked for the run: 'proof' is the scanner's own first-contact
 * proof or a silent scanner's 30-minute retry; 'manual' is an admin's
 * "scan now" (ADR-0012 decision 7, MR 2, not built by this slice). */
type RunTrigger = 'proof' | 'manual'

/** How an ordered run ended (ADR-0012 decision 4): 'pass' settles
 * pending for a proof run, 'fail' is a snapshot that answered but did
 * not pass, 'expired' is the 30-minute cap reached with no answer. */
type RunVerdict = 'pass' | 'fail' | 'expired'

/** On a canary (fleet list and canary page), present only while a scan
 * run is open (ADR-0012 decisions 6 and 9). Never carries the run id --
 * that never appears in any /api response (research, Fleet's
 * order_key oracle). */
export interface CanaryRun {
  trigger: RunTrigger
  stage: RunStage
  stage_at: string
  issued_at: string
}

/** On a canary, the most recently completed run (ADR-0012 decision 6),
 * whether or not it is what made `status` self_test_failed -- a scanner
 * that has since scanned cleanly still shows its history here. */
export interface CanaryLastRun {
  verdict: RunVerdict
  last_stage: RunStage
  /** Left out when there is none. */
  reason?: string
  ended_at: string
}

/** On a canary, present only while the vulnerability database refresh
 * is failing (ADR-0012 decision 10). `failing_since` is birdcage's own
 * clock, not the agent's. */
export interface CanaryDbRefresh {
  failing_since: string
  last_error: string
}
export type VisitorKind = 'sweep' | 'repeat' | 'inside' | 'touch'
export type Range = '15m' | '1h' | '24h' | '14d' | '90d'

/** ADR-0012 Part B (#130), internal/store.CredentialConflict's JSON
 * twin: the two source addresses and/or the two agent build versions
 * seen presenting one live credential within the detection window.
 * Each list is omitted rather than sent empty. */
export interface CredentialConflict {
  addresses?: string[]
  versions?: string[]
}

/** GET /api/canaries' per-canary shape (issue #34, widened by #45). */
export interface Canary {
  id: string
  name: string
  /** The agent kind (internal/agentkind). */
  kind: AgentKind
  /** #227: end of an admin-set maintenance window; always sent, null when
   * not in maintenance. A flag over the state, never a replacement for
   * it: `status` keeps saying what is true. */
  maintenance_until: string | null
  /** #141: the lure persona (nas or server); always sent. */
  persona: string
  lane: Lane
  ports: string
  /** #257: when this canary was enrolled (RFC3339, UTC) -- the same value
   * GET /api/canary's facts carry. The visitors page's "the cage goes up"
   * is the earliest of these. Always sent. */
  enrolled_at: string
  status: CanaryStatus
  /** Issue #54: every state currently active on this canary, worst
   * first (internal/store.Canary's ActiveStates -- already on the wire,
   * newly modelled here). `status` alone only ever names the worst one;
   * a worse fault (e.g. 'silent') can hold `status` while a milder one
   * like 'agent_out_of_date' is still true underneath it, which is why
   * a reader that cares about one specific state checks this list, not
   * just `status`. */
  active_states?: CanaryStatus[]
  last_heartbeat_at: string | null
  /** Present only when status is 'silent'. */
  silent_for_s?: number
  beats_missed?: number
  /** issue #45: each of these can be set independently of which state
   * `status` reports -- "one state on the tile, the worst; the rest in
   * its detail." */
  not_delivering?: boolean
  /** issue #45, owner-ratified 2026-09-25: the honeypot agent's own
   * cumulative event-id collision count (store.AgentEventIDCollisions).
   * Present only when the agent's most recent heartbeat carried it;
   * nonzero is what drives `status` to 'hits_merged'. */
  event_id_collisions?: number
  throttled_for_s?: number
  rotation_stalled?: boolean
  rotation_stalled_for_s?: number
  rotation_stalled_escalated?: boolean
  token_conflict_for_s?: number
  /** ADR-0012 Part B (issue #130): the certificate twin of
   * rotation_stalled/rotation_stalled_for_s/rotation_stalled_escalated
   * -- past its renewal point, not yet renewed. */
  renewal_stalled?: boolean
  renewal_stalled_for_s?: number
  /** ADR-0012 Part B: says why `not_delivering` is on when the agent's
   * own log-read report did not say so -- the certificate it was using
   * has expired (internal/store's CertificateExpired). */
  certificate_expired?: boolean
  /** Issue #54: the agent's own reported build (already on the wire,
   * internal/store.Canary's AgentVersion -- e.g. "0.1.0+2ea21b94", or
   * "dev" for an unstamped build), carried here so the tile can compare
   * it against `birdcage_version` without a facts fetch. The same value
   * appears on the canary page as `facts.agent_version`. */
  agent_version?: string
  /** Issue #54: birdcage's own stamped version (scripts/release-version.sh's
   * shape, e.g. "0.1.1+edc3691a") -- what `agent_version` is compared
   * against to decide `agent_out_of_date`. Always sent. */
  birdcage_version: string
  /** Issue #54, canary page only: true when the agent is behind and this
   * birdcage can print its upgrade command. The command itself is never
   * on the page -- each one carries a freshly minted single-use token,
   * and the dashboard API mints nothing while it is read-only (#8); the
   * operator gets it from `birdcage agent upgrade-command <id>` on the
   * birdcage host. False: nothing to run, or no command this server could
   * print. The fleet list never sends it; the canary page always does
   * (see CanaryPageResponse). */
  upgrade_available?: boolean
  /** Issue #54: when this canary's open upgrade window ends (RFC 3339),
   * present only while 'upgrade_in_progress' holds. */
  upgrade_window_until?: string
  /** ADR-0012 Part B: one live credential seen from two places at once
   * (#130's credential_conflict) -- the two source addresses and/or the
   * two agent build versions seen presenting it within the detection
   * window (internal/store's CredentialConflict). Each list holds
   * exactly two values or is omitted; the object itself is present only
   * while the state holds. */
  credential_conflict?: CredentialConflict
  /** issue #46: the most recently *completed* self-test run, or
   * absent when none has ever completed (store/canary.go's
   * LastSelfTestAt/LastSelfTestPassed; never sent as null). SelfTestFailedServices names the
   * targets that never matched, populated only when
   * last_self_test_passed is false. */
  last_self_test_at?: string
  last_self_test_passed?: boolean
  self_test_failed_services?: string[]
  /** issue #46 slice 2: the most recently completed run's per-service
   * breakdown, absent entirely when no run has ever completed. The
   * canary page's ledger (#118) draws one card per entry. */
  self_test?: SelfTestServiceResult[]
  /** ADR-0012 (issue #116): a scanner's own ordered-scan proof. `run` is
   * present only while a run is open; `last_run` is the most recently
   * completed one, independent of `run`; `db_refresh` is present only
   * while the vulnerability database refresh is failing. None of these
   * ever carry a run id. */
  run?: CanaryRun
  last_run?: CanaryLastRun
  db_refresh?: CanaryDbRefresh
  hits: number
}

/** How strong a passing self-test target's evidence is (#46's three
 * grades of proof, internal/store/selftest_grade.go). A service the run
 * never probed has no entry at all -- absence is how "untested" is
 * carried, which is why there is no third value here. */
type SelfTestGrade = 'marked' | 'challenge_marked' | 'attributed'

/** One service's outcome in a canary's most recently completed self-test
 * run (GET /api/canaries' and GET /api/canary's `self_test` array). */
export interface SelfTestServiceResult {
  service: string
  grade: SelfTestGrade
  passed: boolean
}

export interface CanariesResponse {
  canaries: Canary[]
}

/** One touched canary within a GET /api/visitors entry. */
interface VisitorCanaryHits {
  id: string
  hits: number
}

/** GET /api/visitors' per-visitor shape (issue #35). */
export interface Visitor {
  source_ip: string
  kind: VisitorKind
  first_at: string
  last_at: string
  hits: number
  canaries: VisitorCanaryHits[]
  services: string[]
  tried: string[]
  /** What this visitor's HTTP/SSH hits said they were (#143: USERAGENT /
   * REMOTEVERSION) -- deduped, empties skipped, first four in time order,
   * the same shape as tried. Empty for a visitor with no http or ssh hits. */
  clients: string[]
  /** The newest hit's client; "" if none. Unlike clients, not capped. */
  latest_client: string
  /** Present only for a visitor with a poisoner hit (#86 slice D): what it
   * claimed to be, over which of the three bait protocols, and its hardware
   * address if the canary's neighbour table had one. Absent for every other
   * visitor, so test presence rather than comparing empty strings. */
  poisoner?: { name: string; protocol: string; mac: string }
  /** Present only for a visitor with a folded burst in range (#49): its
   * largest, as the canary and service it hit, how many events it was, and
   * when the last of them arrived. */
  burst?: { hits: number; canary: string; service: string; until: string }
  still_arriving: boolean
}

export interface VisitorsResponse {
  visitors: Visitor[]
  /** Cursor for the next page, passed back as ?cursor=; null on the last
   *  page (docs/api/paging.md). */
  next_cursor: string | null
  /** Number of addresses in the range, whatever the cursor and limit.
   *  The page still counts the rows if a reply lacks it. */
  total: number
  /** @deprecated The old cursor (the last visitor's last_at, for ?before=);
   *  use next_cursor. Always sent, null on the last page. */
  next_before: string | null
}

/** One hit inside GET /api/trace's per-canary hit list (issue #35). */
export interface TraceHit {
  at: string
  visitor: string
  kind: VisitorKind
  service: string
  tried: string
  /** What this one hit said it was (#143: USERAGENT / REMOTEVERSION), or
   * "" for a service with no client field, or an absent/odd/sentinel value. */
  client: string
  /** How many events this row stands for (#49); 1 or more, always sent. */
  repeats: number
  /** When the last event this row stands for arrived; only with repeats above 1. */
  last_received_at?: string
}

/** GET /api/trace's per-canary shape (issue #35). */
export interface TraceCanary {
  id: string
  /** The canary's name; the hit label shows it (issue #336). */
  name: string
  lane: Lane
  status: CanaryStatus
  last_heartbeat_at: string | null
  /** Heartbeats inside the last 15 minutes only. */
  beats: string[]
  hits: TraceHit[]
}

/** The single newest alert ever recorded, independent of range -- null
 * when the alerts table has never held a row (issue #39). Drives the
 * quiet-day story (lib/sentence/quietStory.ts) once a real API sits
 * behind /api/trace, since a range-scoped trace can't answer "quiet
 * since when" once that touch falls outside every range. */
export interface LastHit {
  at: string
  visitor: string
  canary: string
  port: number
  service: string
  kind: VisitorKind
}

export interface TraceResponse {
  now: string
  range: Range
  canaries: TraceCanary[]
  last_hit: LastHit | null
}

/** What a canary's history remembers: CanaryStatus's unhealthy states,
 * plus 'pending' (issue #47: provisioned but not yet registered -- not a
 * fault, not health, internal/history records every ActiveStates entry
 * so a pending stretch shows too) and 'unobserved' -- birdcage itself
 * was not watching, which is neither a fault of the canary's nor a clean
 * bill of health. */
export type HistoryState =
  | 'token_conflict'
  | 'credential_conflict'
  | 'silent'
  | 'not_delivering'
  | 'opencanary_down'
  | 'hits_merged'
  | 'self_test_failed'
  | 'db_stale'
  | 'throttled'
  | 'rotation_stalled'
  | 'renewal_stalled'
  | 'upgrade_in_progress'
  | 'agent_out_of_date'
  | 'pending'
  | 'unobserved'

/** Why a period ended: the state cleared, a quiet period covered it, or
 * birdcage stopped watching. null while the period is still open. */
type HistoryEndReason = 'cleared' | 'quiet_period' | 'unobserved'

/** One unbroken run of a state (issue #56). `ended_at` null means the
 * period is still open and runs to the response's `until`; flap_count
 * above 1 counts re-entries within ten minutes, collapsed into this one
 * span rather than drawn as a row of slivers. */
export interface HistoryPeriod {
  canary_id: string
  canary_name: string
  state: HistoryState
  started_at: string
  ended_at: string | null
  flap_count: number
  end_reason: HistoryEndReason | null
}

/** Per canary and state, the window's totals -- a row's one-line summary
 * is written from these, never counted off the periods (a period clipped
 * by the window edge would otherwise be counted at the wrong length). */
export interface HistorySummary {
  canary_id: string
  canary_name: string
  state: HistoryState
  count: number
  longest_s: number
  total_s: number
}

/** GET /api/mail (issue #55): whether outbound mail is configured, and
 * how the sending itself is going. Nothing here is a credential or
 * derived from one -- no host, no username, no address.
 *
 * `failing_since` is the created_at of the oldest message still owed
 * that has actually been tried, and `last_error` is that same message's
 * error, so the two always describe one failure. `suppressed` is how
 * many alerts birdcage's own rate limits deliberately did not send;
 * they are reported on the next message that does go out, never
 * dropped. */
export interface MailStatus {
  configured: boolean
  last_sent_at: string | null
  failing_since: string | null
  last_error: string | null
  pending: number
  suppressed: number
}

export interface HistoryResponse {
  range: Range
  since: string
  until: string
  periods: HistoryPeriod[]
  summary: HistorySummary[]
}

/** The standing facts about one canary (GET /api/canary's `facts`,
 * issue #118) -- what the canary page's right-hand column names and no
 * fleet read carries. Who enrolled it is deliberately not here: birdcage
 * has no operator identity yet (issue #8), so the API does not claim
 * one. */
interface CanaryFacts {
  kind: 'honeypot' | 'scanner'
  /** #141: the lure persona chosen at enrol (nas or server). */
  persona: string
  lane: string
  ports: string
  /** The peer address the canary's heartbeats arrive from, absent until
   * one has. */
  address?: string
  heartbeat_interval_s: number
  self_test_enabled: boolean
  /** 24-hour UTC "HH:MM" -- the schedule that actually applies, whether
   * that is the self-test's own or the rotation one it follows. */
  self_test_schedule: string
  enrolled_at: string
  registered_at?: string
  agent_version?: string
  /** The bait names the poisoner detector is asking for (#86 slice D),
   * comma-separated, as the agent last reported them. Absent for a canary
   * that reports none: the detector off, an older agent, or a kind that is
   * not a honeypot. */
  poisoner_names?: string
  token_rotated_at?: string
  token_rotates_at?: string
  /** Issue #124's per-canary settings: every canary_settings row for
   * this canary, each with whether the agent's own last-reported
   * heartbeat confirms it is actually running with that value. Absent
   * for a canary nothing has ever been pushed to (no enrolment flag, no
   * dashboard write yet). */
  settings?: CanarySettingFact[]
}

/** One canary_settings row (issue #124), as the facts column draws it.
 * `confirmed` is whole-canary, not per-key: the wire protocol carries one
 * settings hash covering every row, not a per-key acknowledgement, so it
 * reads true only when the agent's most recently reported hash matches
 * every row shown here, this one included. */
interface CanarySettingFact {
  key: 'segment_profile' | 'bait_names' | 'pace_floor' | 'pace_ceiling' | 'working_hours'
  value: string
  version: number
  updated_at: string
  confirmed: boolean
}

/** One past self-test run, as the canary page's line draws it: a hollow
 * tick under the line per run, filled with words above when it failed.
 * `passed` is absent while a run is still inside its deadline. */
export interface SelfTestRunSummary {
  issued_at: string
  completed_at?: string
  passed?: boolean
  failed_services?: string[]
}

/** GET /api/canaries/{id}?range= (issues #118, #221): one canary's own page. The
 * canary itself is exactly the shape /api/canaries sends for it, so the
 * page and its tile can never disagree about a status. */
export interface CanaryPageResponse {
  /** upgrade_available is always sent here, unlike on the fleet list. */
  canary: Canary & { upgrade_available: boolean }
  facts: CanaryFacts
  self_test_runs: SelfTestRunSummary[]
}

/** One row of GET /api/canaries/{id}/runs (ADR-0012 decision 11): a
 * scanner's proof and manual scan history, ordered runs only -- never
 * the run id. Only completed runs are listed, so `ended_at` and
 * `verdict` are always present. */
export interface RunRecord {
  trigger: RunTrigger
  issued_at: string
  ended_at: string
  verdict: RunVerdict
  last_stage: RunStage
  /** Omitted when empty. */
  reason?: string
  /** The snapshot that settled the run; omitted when no snapshot is linked to the run. */
  snapshot_id?: number
}

/** GET /api/canaries/{id}/runs, newest first. */
export interface RunsResponse {
  runs: RunRecord[]
  /** Cursor for the next page (docs/api/paging.md); the page reads only
   *  the first. */
  next_cursor: string | null
}

/** GET /api/storage (#49 slice 3c-1): the one state the top-bar item and
 * the band draw (`show`, null draws nothing), the two it is chosen from,
 * and the figures their words need. `removed`, `removed_since` and
 * `removed_step` are null while no clean-up episode is open. `removed_step`
 * is the highest clean-up step (1 to 6) reached in the open episode; the
 * keep-broken band words what is still kept from it (P-F4, #292). */
export interface StorageStatus {
  show: 'close' | 'removed' | 'keep-broken' | 'over' | 'protected' | 'protected-full' | null
  storage: 'room' | 'close' | 'removed' | 'keep-broken' | 'over' | 'no-limit'
  protected: 'ok' | 'protected' | 'protected-full'
  used_bytes: number
  limit_bytes: number
  protected_used_bytes: number
  protected_limit_bytes: number
  keep_days: number
  removed: number | null
  removed_since: string | null
  removed_step: number | null
}

/** One period as GET /api/settings/keep answers it (K6). `days` 0 is kept for good. */
interface KeepPeriod {
  days: number
  source: 'host' | 'saved' | 'default'
  variable: string
}
export interface KeepStatus {
  alerts: KeepPeriod
  mail: KeepPeriod
  history: KeepPeriod
  /** The alert budget in force, 0 for no limit. */
  limit_bytes: number
}

/** One phone alert channel as GET /api/settings/phone-alerts answers it (#60). */
export interface PhoneAlertChannel {
  configured: boolean
  host: string | null
  /** The ntfy topic; always null for Apprise. */
  topic: string | null
  last_success_at: string | null
  last_failure_at: string | null
  /** The first failure since the last success. Only this says sending fails
   * now: `reason` and `status` stay after a success. */
  failing_since: string | null
  reason:
    | 'name-not-found'
    | 'cannot-connect'
    | 'timed-out'
    | 'certificate-not-trusted'
    | 'redirected'
    | 'token-refused'
    | 'not-found'
    | 'rate-limited'
    | 'server-error'
    | 'service-failed'
    | 'refused-status'
    | null
  status: number | null
  dropped_24h: number
}
export interface PhoneAlertsStatus {
  ntfy: PhoneAlertChannel
  apprise: PhoneAlertChannel
}

/** One entry of GET /api/settings/sign-in-holds (#189): why an account cannot sign in as usual. */
export interface SignInHold {
  id: string
  username: string
  kind: 'locked' | 'disabled' | 'held'
  /** Locked or disabled: when it lifts itself. */
  until?: string
  /** Held: when the sign-in was stopped. */
  at?: string
  /** Held: it came through single sign-on. */
  sso?: boolean
  /** Held: a country was looked up for it. */
  country?: boolean
}
export interface SignInHoldsResponse {
  holds: SignInHold[]
}
