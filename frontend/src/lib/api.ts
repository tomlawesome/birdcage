// Typed fetchers for the three dashboard reads (issues #34, #35). Every
// later slice (the band, tiles, events) calls these rather than
// building its own fetch/URLSearchParams boilerplate.
//
// Fixture mode: a dev build (`npm run dev`) with `?scene=quiet|silent|
// night` in the URL returns the matching fixture from src/dev/fixtures
// instead of calling the network -- lets the chrome and every later
// slice render against the round-6 data story without a running Go
// server. Never active in a production build: import.meta.env.DEV is
// inlined to `false` there, so fixtureScene() always returns null and
// loadFixture() is never called -- the fixture JSON still ships as
// unreachable lazy chunks (Vite code-splits every dynamic import
// regardless of reachability), but no production request ever fetches
// them.
import type {
  CanariesResponse,
  CanaryPageResponse,
  HistoryResponse,
  MailStatus,
  PhoneAlertsStatus,
  StorageStatus,
  Range,
  RunsResponse,
  SignInHold,
  SignInHoldsResponse,
  TraceResponse,
  VisitorsResponse,
} from './types'
import type { PhoneTestResult } from './phoneAlerts'

/** A refused or failed request. `status` is the HTTP status. `kind` is
 * the problem document's class -- the text after `#` in its `type`
 * (`invalid-credentials`, `rate-limited`, `bad-request`, ...) -- and
 * `detail` its free text, never branched on. It is shown where the page
 * says a refusal's reason (the sign-in door's cases, and the settings
 * sections for people and keys), and is read for a failure at any status,
 * not only a 400. getJSON and sendJSON read both from the failure's body
 * the same way (failureOf, #217): `detail` falls back to a legacy
 * `{"error": ...}` body's text; both are '' when the body has neither. The
 * message is the method (from sendJSON), the path and the status only: a
 * request body never reaches it. */
export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public kind = '',
    public detail = '',
    /** Problem members beyond type, title, status, detail and instance. */
    public extra: Record<string, unknown> = {},
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

// Sign-in (issue #8, ADR-0016): a 401 from any dashboard read means the
// session ended or timed out. App.svelte registers the one handler that
// shows the door again; with none registered a 401 is only an error.
const noHandler = () => {}
let signedOutHandler: () => void = noHandler

/** Registers the handler a 401 from getJSON or sendJSON calls (the latest wins).
 * Returns the unsubscribe, which removes it if it is still the one
 * registered. */
export function onSignedOut(fn: () => void): () => void {
  signedOutHandler = fn
  return () => {
    if (signedOutHandler === fn) signedOutHandler = noHandler
  }
}

/** For a caller that handles an /api/auth/ refusal itself (sendJSON leaves
 * those to the door) and finds the session gone: the app's one handler. */
export function notifySignedOut(): void {
  signedOutHandler()
}

// gauntlet's CSRF guard: every POST, PUT, PATCH and DELETE must carry
// this header with birdcage's configured value, or it is refused 403.
const CSRF_HEADER = { 'X-Requested-With': 'birdcage' }

/** The problem class and detail of a failed response (RFC 9457,
 * docs/api/errors.md): kind from the text after `#` in `type`, detail from
 * `detail`, or from a legacy `{"error": ...}` body's text; '' for either
 * the body does not carry. */
async function problemOf(res: Response): Promise<{ kind: string; detail: string; extra: Record<string, unknown> }> {
  try {
    const body = (await res.json()) as { type?: unknown; detail?: unknown; error?: unknown }
    const extra: Record<string, unknown> = {}
    if (body && typeof body === 'object' && !Array.isArray(body)) {
      for (const [k, v] of Object.entries(body)) if (!['type', 'title', 'status', 'detail', 'instance'].includes(k)) extra[k] = v
    }
    const type = typeof body?.type === 'string' ? body.type : ''
    const hash = type.indexOf('#')
    const detail = typeof body?.detail === 'string' ? body.detail : typeof body?.error === 'string' ? body.error : ''
    return { kind: hash >= 0 ? type.slice(hash + 1) : '', detail, extra }
  } catch {
    return { kind: '', detail: '', extra: {} }
  }
}

/** The ApiError for a failed response, shared by getJSON and sendJSON
 * (#217). Reads a clone, so the caller may still read res. */
async function failureOf(res: Response, label: string): Promise<ApiError> {
  const { kind, detail, extra } = await problemOf(res.clone())
  return new ApiError(`${label}: ${res.status}`, res.status, kind, detail, extra)
}

/** Every request that changes something goes through here: the CSRF
 * header always, the JSON body (and its content type) when one is given,
 * nothing in the URL beyond the path. Returns the parsed JSON of a 2xx;
 * otherwise throws ApiError with the status, the problem's kind and its
 * detail. The reply's type is the caller's to name; unnamed, it is
 * any, as res.json() is. */
export async function sendJSON<T = any>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { ...CSRF_HEADER }
  const init: RequestInit = { method, headers, credentials: 'same-origin' }
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  const res = await fetch(path, init)
  if (!res.ok) {
    // The door handles its own /api/auth/ refusals.
    // The one route outside /api/auth/ that checks a typed password: its wrong-password 401 is a refusal, not an ended session.
    const err = await failureOf(res, `${method} ${path}`)
    if (!path.startsWith('/api/auth/') && ((res.status === 401 && !(method === 'POST' && path === '/api/tokens' && err.kind === 'invalid-credentials')) || (res.status === 403 && (await isGate(res.clone()))))) signedOutHandler()
    throw err
  }
  const text = await res.text()
  return (text ? JSON.parse(text) : null) as T
}

interface Fixture {
  canaries: CanariesResponse
  visitors: VisitorsResponse
  trace: TraceResponse
  /** Only the 'history' scene carries one (issue #56): the older scenes
   * predate the endpoint, and a scene without history reads as a fleet
   * with nothing recorded yet, which is a state the section draws. */
  history?: HistoryResponse
  /** Only the round-7 canary scenes carry one (issue #118): the canary
   * page is reached from a tile, and a scene without the block is a
   * fleet scene that has no canary page to draw. Keyed by canary id, so
   * one scene can answer for whichever tile was opened. */
  canary?: Record<string, CanaryPageResponse>
  /** ADR-0012 (issue #116): a scanner's own scan-run history, keyed by
   * canary id, present only for a scene that has one. None of the
   * existing scenes are a scanner, so this is always absent today. */
  runs?: Record<string, RunsResponse>
  /** Every scene carries one (issue #55). Mail is off in all of them
   * except 'alerts', which is the scene where something has gone wrong
   * and is therefore where a broken mailer is worth showing. A scene
   * without the block reads as mail being off, the same as an instance
   * that never configured it. */
  mail?: MailStatus
  /** #49 slice 3c-1: a scene without the block reads as plenty of room. */
  storage?: StorageStatus
  /** #60 slice 3: a scene without the block reads as both phone alert channels off. */
  phoneAlerts?: PhoneAlertsStatus
}

type SceneName =
  | 'quiet'
  | 'silent'
  | 'night'
  | 'alerts'
  | 'history'
  // Issue #118's four round-7 canary scenes. Named for what the page
  // says, not for the fleet state, since that is what the scene is of:
  // one canary, quiet and answering; deaf on telnet; silent for the
  // third time this week; and the sweep night seen from this canary.
  | 'canary-quiet'
  | 'canary-failed'
  | 'canary-silent'
  | 'canary-night'
  // #227: the silent canary in admin maintenance -- the scene for the
  // canary page's maintenance row, the tile's "◌ maintenance" line and
  // the dropped-out row's "end maintenance" pill.
  | 'canary-silent-maintenance'
  // Issue #45's own gap: a scanner mid-proof, its ordered run open at
  // db_refreshed -- no fixture scene covered 'pending' before this. Not
  // wired into scripts/canary-compare.mjs's pixel gate: that would need
  // a captured baseline (docs/design/concepts/round-7/shots), which
  // nothing has judged by eye yet.
  | 'canary-pending'
  // Issue #54: an agent behind birdcage, and the same canary during the
  // upgrade window an accepted upgrade token opened. Not in the pixel
  // gate either, for the same reason as canary-pending.
  | 'canary-agent-out-of-date'
  | 'canary-upgrade-in-progress'
  // Issue #86 slice D's own scene: one poisoner answered a bait query.
  // Its own scene rather than a poisoner added to an existing one, so no
  // reference image that has already been reviewed moves.
  | 'poisoner'
  // #257 (ADR-0020): the visitors page's pixel-gate scenes, round 20 AR --
  // the sweep night at 14 d, the cage's whole life at 90 d, the quiet day.
  | 'visitors-sweep'
  | 'visitors-ninety'
  | 'visitors-quiet'
  // #276: the change-password sheet's pixel-gate scene (round 25, AX): the
  // sweep night behind it, avery (admin) signed in as every scene has it.
  | 'ax-password'
  // The same, with the authenticator app off, for round 28's set-up sheet.
  | 'ax-totp-off'
  // The same, with two passkeys and the app on, for round 28's passkey-remove and auth-off-kept.
  | 'ax-passkeys'
  // #49: a burst of 1,500 ssh knocks in a minute, folded to five lines and
  // a count, and an ordinary inside row beside it (round 25).
  | 'repeat-line'
  // #60 (round 32): the phone alerts screen's scenes, the sweep night with the status each state of the drawing
  // needs (dev/fixtures/phone-alerts.json holds the blocks, and the storage answer for the two with a storage band).
  | 'phone-off'
  | 'phone-new'
  | 'phone-ok'
  | 'phone-failing'
  | 'phone-one-of-two'
  | 'phone-both'
  | 'phone-with-storage'
  | 'phone-with-storage-over'
  | 'phone-test-moved'
  | 'phone-test-failed'

const SCENES: SceneName[] = [
  'quiet',
  'silent',
  'night',
  'alerts',
  'history',
  'canary-quiet',
  'canary-failed',
  'canary-silent',
  'canary-night',
  'canary-silent-maintenance',
  'canary-pending',
  'canary-agent-out-of-date',
  'canary-upgrade-in-progress',
  'poisoner',
  'visitors-sweep',
  'visitors-ninety',
  'visitors-quiet',
  'ax-password',
  'ax-totp-off',
  'ax-passkeys',
  'repeat-line',
  'phone-off',
  'phone-new',
  'phone-ok',
  'phone-failing',
  'phone-one-of-two',
  'phone-both',
  'phone-with-storage',
  'phone-with-storage-over',
  'phone-test-moved',
  'phone-test-failed',
]

// Static imports (not a dynamic fetch of the JSON file) so a production
// build's tree-shaking can drop them entirely once the import.meta.env.DEV
// check above is compiled out.
async function loadFixture(scene: SceneName): Promise<Fixture> {
  switch (scene) {
    case 'quiet':
      return (await import('../dev/fixtures/quiet.json')) as unknown as Fixture
    case 'silent':
      return (await import('../dev/fixtures/silent.json')) as unknown as Fixture
    case 'night':
      return (await import('../dev/fixtures/night.json')) as unknown as Fixture
    case 'alerts':
      return (await import('../dev/fixtures/alerts.json')) as unknown as Fixture
    case 'history':
      return (await import('../dev/fixtures/history.json')) as unknown as Fixture
    case 'poisoner':
      return (await import('../dev/fixtures/poisoner.json')) as unknown as Fixture
    case 'visitors-sweep':
      return (await import('../dev/fixtures/night.json')) as unknown as Fixture
    case 'visitors-ninety':
      return (await import('../dev/fixtures/visitors-ninety.json')) as unknown as Fixture
    case 'ax-password':
    case 'ax-totp-off':
    case 'ax-passkeys':
      return (await import('../dev/fixtures/night.json')) as unknown as Fixture
    case 'visitors-quiet':
      return (await import('../dev/fixtures/quiet.json')) as unknown as Fixture
    case 'repeat-line':
      return (await import('../dev/fixtures/repeat-line.json')) as unknown as Fixture
    case 'phone-off':
    case 'phone-new':
    case 'phone-ok':
    case 'phone-failing':
    case 'phone-one-of-two':
    case 'phone-both':
    case 'phone-with-storage':
    case 'phone-with-storage-over':
    case 'phone-test-moved':
    case 'phone-test-failed': {
      const [night, blocks] = await Promise.all([import('../dev/fixtures/night.json'), import('../dev/fixtures/phone-alerts.json')])
      return { ...(night as unknown as Fixture), ...(blocks.default as unknown as Record<string, Partial<Fixture>>)[scene] }
    }
    case 'canary-quiet':
      return (await import('../dev/fixtures/canary-quiet.json')) as unknown as Fixture
    case 'canary-failed':
      return (await import('../dev/fixtures/canary-failed.json')) as unknown as Fixture
    case 'canary-silent':
      return (await import('../dev/fixtures/canary-silent.json')) as unknown as Fixture
    case 'canary-silent-maintenance':
      return (await import('../dev/fixtures/canary-silent-maintenance.json')) as unknown as Fixture
    case 'canary-night':
      return (await import('../dev/fixtures/canary-night.json')) as unknown as Fixture
    case 'canary-pending':
      return (await import('../dev/fixtures/canary-pending.json')) as unknown as Fixture
    case 'canary-agent-out-of-date':
      return (await import('../dev/fixtures/canary-agent-out-of-date.json')) as unknown as Fixture
    case 'canary-upgrade-in-progress':
      return (await import('../dev/fixtures/canary-upgrade-in-progress.json')) as unknown as Fixture
  }
}

function sceneFromLocation(): SceneName | null {
  if (typeof location === 'undefined') return null
  const scene = new URLSearchParams(location.search).get('scene')
  return SCENES.includes(scene as SceneName) ? (scene as SceneName) : null
}

/** Fixture mode is dev-only: never fetched, never bundled, in a real build. */
function fixtureScene(): SceneName | null {
  if (!import.meta.env.DEV) return null
  return sceneFromLocation()
}

/** True when the page is answering from a fixture rather than a server.
 * The one thing outside this file that must know is App.svelte's event
 * stream: a fixture has no server to stream from, and an EventSource
 * opened anyway 502s through vite's proxy and logs a console error --
 * which the pixel gates treat as a failure. */
export function inFixtureMode(): boolean {
  return fixtureScene() !== null
}

/** True for the fixture scene whose signed-in account has no authenticator app. */
export function fixtureTotpOff(): boolean {
  return fixtureScene() === 'ax-totp-off'
}

/** How many passkeys the fixture scene's signed-in account holds. */
export function fixturePasskeys(): number {
  return fixtureScene() === 'ax-passkeys' ? 2 : 0
}

/** The range a fixture scene is drawn at, when it is not the default 14 d:
 * the fixture answers the same whatever range is asked for, so a scene of
 * the 90 d view has to open with that chip on (#257's ninety-day scene). */
export function fixtureRange(): Range | null {
  return fixtureScene() === 'visitors-ninety' ? '90d' : null
}

// gauntlet's Protect gates (v0.4.9 docs/api/auth.yaml): a signed-in
// session that must finish a step first is refused 403 with the gate
// named in the X-Auth-Gate header and in the problem type's fragment.
const GATES = ['must-change-password', 'must-enrol-factor', 'must-enrol-passkey']

/** True when a 403 is one of gauntlet's Protect gates rather than a
 * plain refusal. Reads the body only when the header does not say. */
async function isGate(res: Response): Promise<boolean> {
  if (GATES.includes(res.headers.get('X-Auth-Gate') ?? '')) return true
  try {
    const body = (await res.json()) as { type?: unknown }
    const type = typeof body?.type === 'string' ? body.type : ''
    return GATES.some((g) => type.endsWith(`errors.md#${g}`))
  } catch {
    return false
  }
}

/** GET a JSON read. A 401, or a 403 from one of gauntlet's gates, also
 * calls the onSignedOut handler (the session has ended, or the door has
 * a step to show), then throws as every other failure does. */
export async function getJSON<T = any>(path: string, background = false): Promise<T> {
  // #190: a read the page makes by itself (the poll, a pushed event's
  // refresh) is marked, so the server does not count it as activity.
  const res = await fetch(path, background ? { headers: { 'X-Birdcage-Background': '1' } } : undefined)
  if (!res.ok) {
    const err = await failureOf(res, path)
    if (res.status === 401 || (res.status === 403 && (await isGate(res)))) signedOutHandler()
    throw err
  }
  return (await res.json()) as T
}

export async function fetchCanaries(range: Range = '14d', background = false): Promise<CanariesResponse> {
  const scene = fixtureScene()
  if (scene) return (await loadFixture(scene)).canaries
  return getJSON<CanariesResponse>(`/api/canaries?range=${range}`, background)
}

export async function fetchVisitors(range: Range = '14d', background = false, cursor?: string, limit?: number): Promise<VisitorsResponse> {
  const scene = fixtureScene()
  // A fixture is one page: asked for the page after it, it has none; it
  // ignores the limit. The empty page has no total on purpose: the page counts rows.
  if (scene) return cursor ? ({ visitors: [], next_cursor: null, next_before: null } as unknown as VisitorsResponse) : (await loadFixture(scene)).visitors
  // #220: `cursor` is a previous page's next_cursor (docs/api/paging.md).
  // #235: `limit` is the size of the one window the visitors page holds;
  // left out, the server's default page applies.
  const page = cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''
  const size = limit ? `&limit=${limit}` : ''
  return getJSON<VisitorsResponse>(`/api/visitors?range=${range}${page}${size}`, background)
}

export async function fetchTrace(range: Range = '14d', background = false): Promise<TraceResponse> {
  const scene = fixtureScene()
  if (scene) return (await loadFixture(scene)).trace
  return getJSON<TraceResponse>(`/api/trace?range=${range}`, background)
}

/** GET /api/history (issue #56), optionally narrowed to one canary. Takes
 * the dashboard's own Range straight through -- the endpoint used to
 * keep a separate, smaller set of windows, which let the range picker
 * and the history section disagree about what was on screen (issue #56
 * follow-up). A scene fixture without a history block answers as a
 * fleet with nothing recorded yet rather than failing the section. */
export async function fetchHistory(range: Range = '14d', canary?: string, background = false): Promise<HistoryResponse> {
  const scene = fixtureScene()
  if (scene) {
    const fixture = await loadFixture(scene)
    return fixture.history ?? { range, since: fixture.trace.now, until: fixture.trace.now, periods: [], summary: [] }
  }
  const canaryParam = canary ? `&canary=${encodeURIComponent(canary)}` : ''
  return getJSON<HistoryResponse>(`/api/history?range=${range}${canaryParam}`, background)
}

/** GET /api/mail (issue #55). Range-free, unlike every other read here:
 * "is the thing that wakes me up working" is not a question about a
 * window. A scene fixture without a mail block answers as an instance
 * with mail switched off. */
export async function fetchMail(background = false): Promise<MailStatus> {
  const scene = fixtureScene()
  if (scene) {
    const fixture = await loadFixture(scene)
    return (
      fixture.mail ?? {
        configured: false,
        last_sent_at: null,
        failing_since: null,
        last_error: null,
        pending: 0,
        suppressed: 0,
      }
    )
  }
  return getJSON<MailStatus>('/api/mail', background)
}

/** GET /api/storage (#49 slice 3c-1): the alert storage item and band.
 * Range-free, as mail is. A scene fixture without a storage block answers
 * as an instance with plenty of room, which draws nothing. */
export async function fetchStorage(background = false): Promise<StorageStatus> {
  const scene = fixtureScene()
  if (scene) {
    const fixture = await loadFixture(scene)
    return (
      fixture.storage ?? {
        show: null,
        storage: 'room',
        protected: 'ok',
        used_bytes: 0,
        limit_bytes: 0,
        protected_used_bytes: 0,
        protected_limit_bytes: 0,
        keep_days: 0,
        removed: null,
        removed_since: null,
        removed_step: null,
      }
    )
  }
  return getJSON<StorageStatus>('/api/storage', background)
}

/** GET /api/settings/phone-alerts (#60 slice 3): whether each phone alert channel is on and how its sending goes.
 * Admins only. A scene fixture without a `phoneAlerts` block answers as both channels off. */
export async function fetchPhoneAlerts(background = false): Promise<PhoneAlertsStatus> {
  const scene = fixtureScene()
  if (scene) {
    const off = { configured: false, host: null, topic: null, last_success_at: null, last_failure_at: null, failing_since: null, reason: null, status: null, dropped_24h: 0 }
    return (await loadFixture(scene)).phoneAlerts ?? { ntfy: off, apprise: off }
  }
  const r = await getJSON<PhoneAlertsStatus>('/api/settings/phone-alerts', background)
  // An answer without both channels is a failed read, not a status.
  if (!r || typeof r.ntfy !== 'object' || !r.ntfy || typeof r.apprise !== 'object' || !r.apprise) throw new Error('phone alerts: unexpected answer')
  return r
}

/** GET /api/settings/sign-in-holds (#189): the accounts that are locked out or disabled now, or have a held sign-in.
 * Admins only. No fixture scene has any. */
export async function fetchSignInHolds(background = false): Promise<SignInHold[]> {
  if (fixtureScene()) return []
  const r = await getJSON<SignInHoldsResponse | null>('/api/settings/sign-in-holds', background)
  // An answer without the list is a failed read, not an empty list.
  if (!Array.isArray(r?.holds)) throw new Error('sign-in holds: unexpected answer')
  return r.holds
}

/** POST /api/admin/phone-alerts/test (#60): sends a test alert on every channel that is on, at the same time.
 * No body. Rejects with the ApiError sendJSON throws (429 `test-alert-too-soon`, 403 `admin-writes-off`, ...). */
export function sendPhoneAlertsTest(): Promise<PhoneTestResult> {
  return sendJSON<PhoneTestResult>('POST', '/api/admin/phone-alerts/test')
}

/** GET /api/canaries/{id} (issues #118, #221): one canary's own page -- the canary as
 * the fleet read already reports it, its standing facts, and every
 * self-test run in the window. A fixture scene without a `canary` block,
 * or without this canary in it, throws the same ApiError a real 404
 * would, so the page draws its not-found line either way. */
export async function fetchCanary(id: string, range: Range = '14d', background = false): Promise<CanaryPageResponse> {
  const scene = fixtureScene()
  if (scene) {
    const page = (await loadFixture(scene)).canary?.[id]
    if (!page) throw new ApiError(`/api/canaries/${id}: 404`, 404)
    return page
  }
  return getJSON<CanaryPageResponse>(`/api/canaries/${encodeURIComponent(id)}?range=${range}`, background)
}

/** GET /api/canaries/{id}/runs (ADR-0012 decision 11): a scanner's own
 * scan-run history -- proof and manual, newest first. A fixture scene
 * without a `runs` block, or without this canary in it, answers as a
 * canary with no run history rather than failing the section: every
 * existing scene predates this endpoint. */
export async function fetchCanaryRuns(id: string, background = false): Promise<RunsResponse> {
  const scene = fixtureScene()
  if (scene) {
    const runs = (await loadFixture(scene)).runs?.[id]
    return runs ?? { runs: [], next_cursor: null }
  }
  return getJSON<RunsResponse>(`/api/canaries/${encodeURIComponent(id)}/runs`, background)
}
