<script lang="ts">
  // Issue #36: the chrome -- wordmark, range chips, status, the
  // sideways rail (#168 S2: the cage, then one entry per canary), the footer sentence slot, the "i" button. Issue #38
  // fills the status pill, the footer sentence and the hero/sub sentence
  // with the real rules (frontend/src/lib/sentence), and adds the tiles
  // and events that render below the chrome. Issue #39: this is the one
  // place that fetches -- the three reads together (Promise.all),
  // whenever activeRange changes and every 30 s -- and lib/loader.ts's
  // pure state machine decides loading/error/ready/stale from the
  // outcome; Band, Tiles and Events take their data as props and fetch
  // nothing themselves. Issue #56 adds the state history on the same
  // tick, alongside those three rather than inside their Promise.all --
  // see the `history` state below for why.
  //
  // Issue #118 adds the app's second page: one canary's own view, at
  // #/canaries/<id>. The chrome below is shared -- only <main> and the
  // footer sentence change -- and the page's own read joins the same
  // tick as the four above, so a canary page refreshes exactly as the
  // cage does.
  //
  // Issue #8 (slice B, ADR-0017): sign-in. The session is read before
  // anything else; until it says the account is in with nothing owed,
  // the door shows and no dashboard route is requested. A 401 from any
  // read later brings the door back -- over the dimmed dashboard when the
  // session can be resumed, the full sign-in otherwise.
  import { fetchCanaries, fetchCanary, fetchCanaryRuns, fetchHistory, fetchMail, fetchPhoneAlerts, fetchSignInHolds, fetchStorage, fetchTrace, fetchVisitors, fixtureRange, inFixtureMode, onSignedOut, sendJSON, ApiError } from './lib/api'
  import { onMount, tick, untrack } from 'svelte'
  import AuthApp from './account/AuthApp.svelte'
  import ChangePassword from './account/ChangePassword.svelte'
  import Passkeys from './account/Passkeys.svelte'
  import RecoveryCodes from './account/RecoveryCodes.svelte'
  import { doorFor, readSession, type SessionState } from './lib/auth'
  import Door from './door/Door.svelte'
  import type { CanaryPageResponse, HistoryResponse, MailStatus, PhoneAlertsStatus, RunsResponse, SignInHold, StorageStatus, Visitor } from './lib/types'
  import { storageView } from './lib/storage'
  import { phoneNotice as phoneNoticeOf } from './lib/phoneAlerts'
  import { holdsNotice, isHidden, type HiddenHold, type HoldCover, type HoldsLine } from './lib/holds'
  import { computeFooter, computeSentence, computeStatus, formatClock, mailLine } from './lib/sentence'
  import { isSameUTCDate } from './lib/sentence/time'
  import { initialLoaderState, onFetchError, onFetchSuccess, type LoaderState } from './lib/loader'
  import { cageHref, canaryHref, parseRoute, settingsHref, visitorsHref, type Route } from './lib/route'
  import { visitorsFooter } from './lib/visitors'
  import { canaryFooter } from './lib/canary/sentence'
  import Band from './lib/band/Band.svelte'
  import Tiles from './Tiles.svelte'
  import Events from './Events.svelte'
  import History from './History.svelte'
  import EmptyInstall from './EmptyInstall.svelte'
  import CanaryPage from './CanaryPage.svelte'
  import Drawn from './lib/Drawn.svelte'
  import VisitorsPage from './VisitorsPage.svelte'
  import SettingsPage from './settings/SettingsPage.svelte'
  import { SETTINGS_REFUSED } from './account/messages'
  import { FailureLog, detailWords, report, type Failure, type Part } from './lib/failure'

  const RANGES = ['15m', '1h', '24h', '14d', '90d'] as const
  type RangeKey = (typeof RANGES)[number]
  const RANGE_LABELS: Record<RangeKey, string> = {
    '15m': '15 m',
    '1h': '1 h',
    '24h': '24 h',
    '14d': '14 d',
    '90d': '90 d',
  }
  // A fixture scene of the 90 d view opens with that chip on (#257).
  let activeRange: RangeKey = $state(fixtureRange() ?? '14d')

  const REFRESH_MS = 30_000

  // 'start' until the first session read lands; 'in' while the dashboard
  // is allowed to fetch; 'checking' while a 401 is being read back (the
  // dashboard stays drawn, nothing is fetched); 'door' while the door shows.
  let phase = $state<'start' | 'in' | 'checking' | 'door'>('start')
  let session = $state<SessionState | null>(null)
  // The account name this tab had, for the expired screen: gauntlet does
  // not send it once the session has timed out.
  let knownName: string | undefined = undefined
  // The door opening onto the dashboard (ADR-0017 decisions 2 and 10,
  // issue #261 section 7): 'hold' while it stays shut for the first
  // fetch (at most 1.5 s), 'open' while it parts, gone 810 ms later.
  let entering = $state<'hold' | 'open' | null>(null)
  let leaving = $derived(entering === 'open')
  let holdTimer: ReturnType<typeof setTimeout> | undefined
  let leaveTimer: ReturnType<typeof setTimeout> | undefined
  /** Opens the door once the first fetch has settled; null otherwise. */
  let firstSettled: (() => void) | null = null
  // The door closing over the dashboard (section 8): what was drawn
  // stays underneath until the close has finished, then is forgotten.
  let closing = $state(false)
  let clearTimer: ReturnType<typeof setTimeout> | undefined
  let doorArrival = $state<'cold' | 'close'>('cold')
  // Bumped each time arrive() shows the door, so the {#key} below mounts
  // a fresh Door: one that entered keeps screen 'in' for good, and the
  // door coming back inside its fade window would otherwise stay blank.
  let doorVisit = $state(0)

  const SIGNED_OUT: SessionState = {
    setupRequired: false,
    ssoAvailable: false,
    authenticated: false,
    hasLocalPassword: false,
    ssoConnected: false,
    mustChangePassword: false,
    mustEnrolSecondFactor: false,
    mustEnrolPasskey: false,
    hasTOTP: false,
  }

  /** Show what the session names: the dashboard, or the door. */
  function arrive(s: SessionState) {
    // A new session state never brings the name menu back open.
    menuOpen = false
    signOutFailed = false
    if (s.username) knownName = s.username
    session = { ...s, username: s.username ?? knownName }
    if (doorFor(s) === 'in') {
      // Signing in again before the last close had finished: the old
      // session's data goes now, before anything new is fetched.
      if (closing) clearDashboard()
      phase = 'in'
    } else {
      // The dashboard was up (or still showing through an opening door):
      // the door closes over it.
      const over = phase === 'in' || phase === 'checking' || entering !== null || closing
      phase = 'door'
      // The about sheet is drawn above the door, and the shell can stay
      // behind it: left open it would cover the door's form.
      aboutOpen = false
      sheet = null
      // At once: no reply that left before the door came back is applied.
      epoch++
      // The door coming back is not the door leaving: the new instance
      // must not mount open, and the old timers must not cut a later
      // enter() short.
      doorVisit++
      entering = null
      firstSettled = null
      clearTimeout(holdTimer)
      clearTimeout(leaveTimer)
      clearTimeout(clearTimer)
      if (over && !stillMotion()) {
        doorArrival = 'close'
        closing = true
        clearTimer = setTimeout(clearDashboard, 560)
      } else {
        doorArrival = 'cold'
        clearDashboard()
      }
    }
  }

  // Bumped whenever the door shows: a dashboard reply that left before it
  // carries the old number and is dropped, so nothing of the session the
  // door replaced is drawn again behind it.
  let epoch = 0

  /** Nothing of the last session's dashboard stays in memory (the epoch
   * was bumped when the door came back). */
  function clearDashboard() {
    clearTimeout(clearTimer)
    closing = false
    loaderState = initialLoaderState
    history = null
    historyFailed = false
    mail = null
    storage = null
    storageTried = false
    phoneAlerts = null
    phoneAlertsTried = false
    holds = []
    landing = null
    canaryPage = null
    canaryFailed = false
    canaryRuns = null
    visitorsTotal = null
    visitorsNext = null
    visitorsNextFor = null
    visitorsWant = undefined
  }

  async function check() {
    try {
      arrive(await readSession())
    } catch {
      // No answer at all: the sign-in, which says so if it fails too.
      arrive(SIGNED_OUT)
    }
  }

  onMount(() =>
    onSignedOut(() => {
      if (phase !== 'in') return
      phase = 'checking'
      void check()
    }),
  )
  void check()

  const stillMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

  /** The door says the account is in: the first fetch starts at once;
   * the door opens when it settles, or 1.5 s from now if sooner, and is
   * removed 810 ms after it starts to open (the last session's data went
   * when the door showed). Still: the door goes at once. */
  function enter(s: SessionState) {
    arrive(s)
    if (stillMotion() || phase !== 'in') return
    const open = () => {
      if (entering !== 'hold') return
      clearTimeout(holdTimer)
      firstSettled = null
      entering = 'open'
      leaveTimer = setTimeout(() => (entering = null), 810)
    }
    entering = 'hold'
    firstSettled = open
    holdTimer = setTimeout(open, 1500)
  }

  // The name chip's menu (owner 28a, docs/design/sign-in-screens.md,
  // "Sign-out", #276): the account's own sheets (only with a local
  // password: Change password, Authenticator app, Passkeys where the server
  // offers them, New recovery codes), a separator, Sign out. A failed request keeps the menu open with its
  // alert; a click while one is in flight sends nothing.
  let menuOpen = $state(false)
  let signingOut = $state(false)
  let signOutFailed = $state(false)
  let chipEl: HTMLButtonElement | undefined = $state()
  let menuBox: HTMLElement | undefined = $state()
  type Sheets = 'password' | 'totp' | 'passkeys' | 'codes'
  let sheet = $state<Sheets | null>(null)

  async function openMenu() {
    menuOpen = true
    signOutFailed = false
    await tick()
    menuItems()[0]?.focus()
  }
  function closeMenu() {
    menuOpen = false
    signOutFailed = false
    chipEl?.focus()
  }
  const menuItems = () => Array.from(menuBox?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])
  function menuKey(e: KeyboardEvent) {
    if (e.key === 'Escape') return void (e.preventDefault(), closeMenu())
    const items = menuItems()
    const at = items.indexOf(document.activeElement as HTMLElement)
    const to =
      e.key === 'ArrowDown' ? (at + 1) % items.length
      : e.key === 'ArrowUp' ? (at <= 0 ? items.length - 1 : at - 1)
      : e.key === 'Home' ? 0
      : e.key === 'End' ? items.length - 1
      : -1
    if (to < 0) return
    e.preventDefault()
    items[to]?.focus()
  }
  function openSheet(which: Sheets) {
    menuOpen = false
    signOutFailed = false
    sheet = which
  }
  function closeSheet() {
    sheet = null
    chipEl?.focus()
  }
  // Second steps changed (or the password was just used): the session says
  // what the menu shows. A session that now owes a step goes to the door.
  async function sessionChanged() {
    try {
      arrive(await readSession())
    } catch {
      // The next read says; the menu keeps what it had.
    }
  }
  function sheetSignedOut() {
    phase = 'checking'
    void check()
  }
  const toggleMenu = () => (menuOpen ? closeMenu() : void openMenu())

  // A click (or touch) anywhere outside the chip and its menu closes it.
  $effect(() => {
    if (!menuOpen) return
    const outside = (e: Event) => {
      if (menuBox && e.target instanceof Node && menuBox.contains(e.target)) return
      closeMenu()
    }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('mousedown', outside)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('mousedown', outside)
    }
  })

  async function signOut() {
    if (signingOut) return
    signingOut = true
    signOutFailed = false
    try {
      await sendJSON('POST', '/api/auth/logout')
    } catch (err) {
      // A 401 says the session is already gone: that is signed out too.
      if (!(err instanceof ApiError && err.status === 401)) {
        signOutFailed = true
        return
      }
    } finally {
      signingOut = false
    }
    menuOpen = false
    // Whoever signs in next is someone new to this tab.
    knownName = undefined
    arrive({ ...SIGNED_OUT, ssoAvailable: session?.ssoAvailable ?? false })
  }

  let doorShown = $derived(phase === 'door' || entering !== null)
  let shellShown = $derived(
    phase === 'in' || phase === 'checking' || closing || (phase === 'door' && session !== null && doorFor(session) === 'expired'),
  )

  // The whole router (lib/route.ts): which of the app's two places is
  // showing. Read once at mount and re-read on every hashchange, so the
  // back button, a bookmark and a typed address all work without any
  // history bookkeeping of our own.
  let route: Route = $state(typeof location === 'undefined' ? { name: 'cage' } : parseRoute(location.hash))
  $effect(() => {
    if (typeof window === 'undefined') return
    // A hashchange to the page already showing changes nothing: assigning
    // an equal route would re-run the poll effect and read everything again.
    const onHashChange = () => {
      const next = parseRoute(location.hash)
      if (JSON.stringify(next) !== JSON.stringify(route)) route = next
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  })

  // Issue #118's read, on the same tick as the four below and kept out
  // of the Promise.all for the same reason the history is: it answers
  // for one page, and a canary that has just been deleted should say so
  // on its own page rather than stale the whole shell.
  let canaryPage: CanaryPageResponse | null = $state(null)
  let canaryFailed = $state(false)

  // ADR-0012 (issue #116): a scanner's own scan-run history, fetched on
  // the same tick as the canary page's own read and for the same
  // reason -- it is one section of that page, not the page, so a failed
  // read simply leaves the section with nothing to say rather than
  // staling the rest of the page. Never fetched off the fleet page: it
  // is per-canary, like the page read itself.
  let canaryRuns: RunsResponse | null = $state(null)

  let loaderState: LoaderState = $state(initialLoaderState)
  // #235: the number of addresses in the range, beside the loader's data
  // (which holds the list itself); the reply's total, else the rows.
  let visitorsTotal: number | null = $state(null)
  /** The window reply's next_cursor, kept with the total it came with (#357). */
  let visitorsNext: string | null = $state(null)
  /** The range and window size that reply was asked with: its cursor is good only for those. */
  let visitorsNextFor: { range: RangeKey; want: number | undefined } | null = $state.raw(null)
  // #235: the visitors page's one growing window: how many rows "older"
  // asked for, for the range it was asked in. Unset, the server's default
  // page applies. Cleared when the range changes or the page is left.
  let visitorsWant = $state<{ range: RangeKey; n: number }>()
  // That window as the loader uses it: only on the visitors page and in the
  // range it was asked for. A value, not the object, so dropping a stale
  // one does not make the loader run again.
  let visitorsWindow = $derived(route.name === 'visitors' && visitorsWant?.range === activeRange ? visitorsWant.n : undefined)
  // The canary whose page, runs and history are held (none: the fleet's
  // history). Read only by the loader, so not state.
  let shownFor: string | undefined
  /** The canary whose page is showing now, if any. */
  const shownCanary = () => (route.name === 'canary' ? route.id : undefined)

  /** The visitors page's "older": ask for a hundred more rows. The same
   * number again means the last ask failed: read again at once. */
  function olderVisitors() {
    const n = Math.min(1000, visitors.length + 100)
    if (n === visitorsWindow) refetchNow()
    else visitorsWant = { range: activeRange, n }
  }

  // Issue #56's fourth read. Kept out of the Promise.all below on
  // purpose: the state history is a section of the page, not the page,
  // so a history outage draws its own line and leaves the tiles, the
  // band and the events exactly as they were -- where a failed canaries
  // or trace read still stales the whole dashboard, because nothing on
  // it would be true without them.
  let history: HistoryResponse | null = $state(null)
  let historyFailed = $state(false)

  // Issue #55's fifth read, on the same refresh and kept out of the
  // Promise.all for the same reason the history is: the mail line is
  // one item in the status strip, so a failed /api/mail read drops that
  // item and leaves the whole rest of the page exactly as it was. A
  // read that has never succeeded leaves this null, and the strip
  // simply has one fewer item rather than claiming a state it does not
  // know yet.
  let mail: MailStatus | null = $state(null)

  // #49 slice 3c-1: the alert storage item and band, read beside mail on
  // the same refresh (C15). A failed read leaves the last answer in place;
  // a first read that fails draws nothing (C17).
  let storage: StorageStatus | null = $state(null)
  // #49: the first read has settled, answered or not: the keep-for section waits for it, so its storage rows are never late.
  let storageTried = $state(false)
  // #60 slice 3: the phone alerts status, an admin's alone, read on the same refresh and again after a test. A
  // failed read leaves the last answer in place; a first read that fails draws nothing in the notice, and the
  // settings section says it could not load.
  let phoneAlerts: PhoneAlertsStatus | null = $state(null)
  let phoneAlertsTried = $state(false)
  let phoneSeq = 0
  /** Only the newest read counts, so a slow poll never overwrites the re-read that follows a test. */
  function readPhoneAlerts(background = false): Promise<void> {
    if (!isAdmin) return Promise.resolve()
    const gen = epoch
    const mine = ++phoneSeq
    return fetchPhoneAlerts(background)
      .then((s) => {
        if (gen === epoch && mine === phoneSeq) phoneAlerts = s
      })
      .catch(() => {
        // Leave the last known answer in place.
      })
      .finally(() => {
        if (gen === epoch && mine === phoneSeq) phoneAlertsTried = true
      })
  }
  // #189: the accounts locked out, disabled or with a held sign-in, an admin's alone, read on the same refresh and
  // again after a change to an account. A failed read leaves the last answer in place and draws nothing of its own.
  let holds: SignInHold[] = $state([])
  /** This browser's clock at the last read: what "today" and "tomorrow" are counted from. */
  let holdsNow = $state(new Date().toISOString())
  let holdsSeq = 0
  /** Only the newest read counts, as for the phone alerts. */
  function readHolds(background = false): Promise<void> {
    if (!isAdmin) return Promise.resolve()
    const gen = epoch
    const mine = ++holdsSeq
    return fetchSignInHolds(background)
      .then((list) => {
        if (gen !== epoch || mine !== holdsSeq) return
        readHiddenHolds()
        holds = list
        holdsNow = new Date().toISOString()
      })
      .catch(() => {
        // Leave the last known answer in place; the clock still moves on, so an ended line goes.
        holdsNow = new Date().toISOString()
      })
  }
  // The held sign-ins an admin hid in this browser, by account and time: a later one on the same account shows.
  // Read at the first answer after sign-in, never before; without storage, hide lasts until reload.
  const HOLDS_HIDDEN_KEY = 'birdcage.holdsBandHidden'
  let hiddenHolds: HiddenHold[] = $state([])
  let hiddenHoldsRead = false
  function readHiddenHolds() {
    if (hiddenHoldsRead) return
    hiddenHoldsRead = true
    try {
      const stored: unknown = JSON.parse(localStorage.getItem(HOLDS_HIDDEN_KEY) ?? '[]')
      if (Array.isArray(stored)) hiddenHolds = stored.filter((x): x is HiddenHold => typeof x?.id === 'string' && typeof x?.at === 'string').map(({ id, at }) => ({ id, at }))
    } catch {
      // No storage, or not our list: nothing is hidden.
    }
  }
  function hideHolds(hides: HiddenHold[]) {
    // What was hidden before stays only while it still names a hold, so the list does not grow.
    hiddenHolds = [...hiddenHolds.filter((x) => holds.some((h) => h.kind === 'held' && isHidden(h, [x]))), ...hides]
    try {
      localStorage.setItem(HOLDS_HIDDEN_KEY, JSON.stringify(hiddenHolds))
    } catch {
      // No storage: hidden until reload.
    }
  }
  /** The notice's `people` was pressed: the people section takes the reader to the first held row, once. */
  let landing: HoldCover[] | null = $state(null)
  function goPeople(e: MouseEvent, covers: HoldCover[]) {
    goSettings(e)
    if (location.hash === settingsHref && e.defaultPrevented) landing = covers
  }
  // C22: the band an operator hid in this browser, keyed by its cause (the
  // `show` id, plus the episode's start for removed and keep-broken, and for
  // keep-broken also the clean-up step). A read with a different key brings
  // the band back and deletes the stored key.
  // Read from localStorage at the first answer after sign-in, never before
  // (C23); without storage, hide lasts until reload.
  const HIDDEN_KEY = 'birdcage.storageBandHidden'
  let bandHiddenKey: string | null = $state(null)
  let bandHiddenRead = false
  function storageArrived(s: StorageStatus) {
    if (!bandHiddenRead) {
      bandHiddenRead = true
      try {
        bandHiddenKey = localStorage.getItem(HIDDEN_KEY)
      } catch {
        bandHiddenKey = null
      }
    }
    storage = s
    const key = storageView(s, new Date().toISOString())?.key ?? null
    if (bandHiddenKey !== null && bandHiddenKey !== key) {
      bandHiddenKey = null
      try {
        localStorage.removeItem(HIDDEN_KEY)
      } catch {
        // Nothing stored to delete.
      }
    }
  }
  /** C27: the storage item and the band's `settings` go to Settings in the same tick (the address changes at once); a modified click keeps the browser's own. */
  function goSettings(e: MouseEvent) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    location.hash = settingsHref
  }
  function hideBand(key: string) {
    bandHiddenKey = key
    try {
      localStorage.setItem(HIDDEN_KEY, key)
    } catch {
      // No storage: hidden until reload.
    }
  }

  // triggerRefresh always points at the current effect run's `load`
  // below, so issue #44's stream subscription can ask for an immediate
  // refetch without duplicating the range/in-flight logic that effect
  // already owns. null only before the first effect run, which never
  // overlaps with the stream effect actually receiving a message.
  let triggerRefresh: (() => void) | null = null
  // A write's refetch: like triggerRefresh, but a load already in flight
  // (which may have read before the write) is followed by one more, at
  // most one pending.
  let triggerWriteRefresh: (() => void) | null = null
  /** #227: the admin pills ask for the refetch the poll already does. */
  const refetchNow = () => triggerWriteRefresh?.()

  // Refetches whenever activeRange changes and every REFRESH_MS after
  // that; `inFlight` is local to this effect run (a fresh false every
  // time activeRange changes) so switching ranges never waits on a
  // slow fetch for the *previous* range, while a tick that lands on top
  // of a still-pending fetch for the *current* range is simply skipped
  // rather than doubled. A response that arrives after activeRange has
  // since moved on is dropped, not applied. This poll is issue #44's
  // required fallback: it stays exactly as it was before that issue,
  // so a stream that never connects, drops, or is disabled leaves the
  // dashboard behaving exactly as it does today.
  // Issue #190 (owner answer 55b): background checks of a hidden tab keep
  // the session's idle timer awake, so the poll and the stream below pause
  // while the tab is hidden (Page Visibility API). Showing the tab re-runs
  // the poll effect, whose immediate load() is the one refresh.
  const isTabVisible = () => typeof document === 'undefined' || document.visibilityState !== 'hidden'
  let tabVisible = $state(isTabVisible())
  onMount(() => {
    const onVisibility = () => (tabVisible = isTabVisible())
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  })

  $effect(() => {
    const range = activeRange
    // Read here so the effect re-subscribes on navigation: moving to a
    // canary page must fetch that page now, not on the next 30 s tick.
    const currentRoute = route
    const want = visitorsWindow
    // Narrowed to one canary on its own page: the section there is a
    // thread of that canary's states, not the fleet's.
    const historyCanary = currentRoute.name === 'canary' ? currentRoute.id : undefined
    untrack(() => {
      // A window asked for on a page or in a range since left is dropped.
      if (want === undefined && visitorsWant) visitorsWant = undefined
      // Nothing of the canary (or fleet) just left is drawn as this page's.
      if (historyCanary !== shownFor) {
        shownFor = historyCanary
        history = null
        historyFailed = false
        canaryPage = null
        canaryFailed = false
        canaryRuns = null
      }
    })
    // Nothing is fetched while the door is (or may be) showing. Below the
    // clearing above: the page can still be moved while the session is
    // being checked.
    if (phase !== 'in') return
    if (!tabVisible) return
    // A reply is applied only while its range is still the one showing
    // and the door has not shown since it left (epoch).
    const gen = epoch
    const current = () => range === activeRange && gen === epoch
    // What belongs to one canary (its page, runs and history) is applied
    // only while that canary's page is still the one showing.
    const onPage = () => current() && historyCanary === shownCanary()
    // False once this run of the effect is replaced: the new run has
    // loaded for itself, so a refresh queued here must not run (#235).
    let live = true
    let inFlight = false
    let again = false
    // Whether the queued re-read is a background one (#190): a write's is not.
    let againBackground = true
    // `background`: the poll and a pushed event's refresh mark their reads so
    // the server does not count them as activity (#190); the first load, a
    // range change, a write's refetch and the return to the tab do not.
    const load = async (background = false) => {
      if (inFlight) return
      inFlight = true
      // Same tick, same in-flight guard and the same "drop a response for
      // a range we've since left" check as the three reads below, so the
      // history section refreshes on the poll and on a pushed event
      // exactly as the rest of the page does.
      const historyLoad = fetchHistory(range, historyCanary, background)
        .then((h) => {
          if (!onPage()) return
          history = h
          historyFailed = false
        })
        .catch(() => {
          if (onPage()) historyFailed = true
        })
      const canaryLoad =
        currentRoute.name === 'canary'
          ? fetchCanary(currentRoute.id, range, background)
              .then((p) => {
                if (!onPage()) return
                canaryPage = p
                canaryFailed = false
              })
              .catch(() => {
                if (onPage()) {
                  canaryPage = null
                  canaryFailed = true
                }
              })
          : Promise.resolve()
      // ADR-0012 (issue #116): kept out of canaryLoad's own catch on
      // purpose -- a failed runs read should not blank the rest of the
      // canary page, the same reasoning historyLoad already follows.
      const runsLoad =
        currentRoute.name === 'canary'
          ? fetchCanaryRuns(currentRoute.id, background)
              .then((r) => {
                if (onPage()) canaryRuns = r
              })
              .catch(() => {
                if (onPage()) canaryRuns = null
              })
          : Promise.resolve()
      // Same tick, same "drop a response for a range we've since left"
      // check. Range-free itself -- "is mail working" is not a question
      // about a window -- but still guarded, so a slow response landing
      // after the operator changed range cannot overwrite a newer one.
      const mailLoad = fetchMail(background)
        .then((m) => {
          if (current()) mail = m
        })
        .catch(() => {
          // Leave whatever was last known in place: one failed poll is
          // not evidence about the mailer, and the strip going blank
          // every time a poll blips would be noise.
        })
      // #49 slice 3c-1 (C15): the alert storage item and band, as mail.
      const storageLoad = fetchStorage(background)
        .then((s) => {
          if (current()) {
            storageArrived(s)
            storageTried = true
          }
        })
        .catch(() => {
          // Leave the last known answer in place (C17).
          if (current()) storageTried = true
        })
      const phoneLoad = readPhoneAlerts(background)
      const holdsLoad = readHolds(background)
      try {
        const [c, v, t] = await Promise.all([fetchCanaries(range, background), fetchVisitors(range, background, undefined, want), fetchTrace(range, background)])
        // A slower reply for a smaller window must not overwrite a larger one.
        if (current() && want === visitorsWindow) {
          loaderState = onFetchSuccess({ canaries: c.canaries, visitors: v.visitors, trace: t })
          visitorsTotal = v.total ?? v.visitors.length
          visitorsNext = v.next_cursor ?? null
          visitorsNextFor = { range, want }
          retryPage(false)
        }
      } catch {
        if (current()) loaderState = onFetchError(loaderState)
      } finally {
        // The first fetch since signing in has settled: the door may open.
        if (gen === epoch) firstSettled?.()
        await historyLoad
        await mailLoad
        await storageLoad
        await phoneLoad
        await holdsLoad
        await canaryLoad
        await runsLoad
        inFlight = false
        if (again) {
          again = false
          const bg = againBackground
          againBackground = true
          if (live && current()) void load(bg)
        }
      }
    }
    // A refresh asked for while a read is in flight is queued behind it,
    // so a pushed event's alert is not dropped until the next poll (#235).
    triggerRefresh = () => {
      if (inFlight) again = true
      else void load(true)
    }
    triggerWriteRefresh = () => {
      if (inFlight) {
        again = true
        againBackground = false
      } else void load()
    }
    load()
    const interval = setInterval(() => void load(true), REFRESH_MS)
    return () => {
      live = false
      clearInterval(interval)
    }
  })

  // Issue #44: birdcage pushes a server-sent event whenever an alert is
  // stored, so an already-open dashboard sees it within a second instead
  // of waiting for the poll above. The event merely triggers the same
  // refetch the poll already does (triggerRefresh, reusing its in-flight
  // guard and its "drop a response for a range we've since left" check)
  // rather than hand-parsing the pushed alert into loaderState itself --
  // one loader, one source of truth for what the page shows, whether the
  // fetch was requested by the clock or by a push.
  //
  // The connection is independent of activeRange -- a live hit should
  // refresh whichever range is showing -- and is left to the browser's
  // own EventSource reconnect logic (no custom retry code, per the
  // ratified approach): if the stream drops, the poll above keeps the
  // page correct until EventSource reconnects on its own. A browser
  // without EventSource, or a stream that never connects at all, simply
  // never calls triggerRefresh here -- the dashboard behaves exactly as
  // it did before this effect existed.
  $effect(() => {
    if (phase !== 'in') return
    if (!tabVisible) return
    if (typeof EventSource === 'undefined') return
    // A fixture scene has no server behind it: the fetches above already
    // answer from the fixture, and the stream must stay closed too.
    if (inFixtureMode()) return
    const source = new EventSource('/api/stream')
    source.onmessage = () => triggerRefresh?.()
    return () => source.close()
  })

  // The about sheet (#168 S2): a modal dialog from the (i) button. It
  // takes focus when it opens, keeps Tab inside, and hands focus back to
  // the button when it closes. The version is the stamp every canary read
  // already carries; an image cannot know its own digest, so none is shown.
  let aboutOpen = $state(false)
  let ibtnEl: HTMLButtonElement | undefined = $state()
  let sheetEl: HTMLElement | undefined = $state()
  let closeEl: HTMLButtonElement | undefined = $state()
  async function openAbout() {
    aboutOpen = true
    await tick()
    closeEl?.focus()
  }
  function closeAbout() {
    aboutOpen = false
    ibtnEl?.focus()
  }
  function aboutKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      closeAbout()
    } else if (e.key === 'Tab' && sheetEl) {
      const items = Array.from(sheetEl.querySelectorAll<HTMLElement>('button, a[href], [tabindex]:not([tabindex="-1"])'))
      if (items.length === 0) return
      const first = items[0]
      const last = items[items.length - 1]
      const at = document.activeElement
      if (e.shiftKey && (at === first || at === sheetEl)) (e.preventDefault(), last.focus())
      else if (!e.shiftKey && at === last) (e.preventDefault(), first.focus())
    }
  }

  // #276 (ADR-0021): SETTINGS is an admin's; for anyone else the page is refused, never drawn.
  let isAdmin = $derived(session?.role === 'admin')
  let data = $derived(loaderState.data)
  let canaries = $derived(data?.canaries ?? [])
  let visitors = $derived(data?.visitors ?? [])
  let trace = $derived(data?.trace ?? null)
  let aboutVersion = $derived(canaries.find((c) => c.birdcage_version)?.birdcage_version)

  // #282 (round 30): each figure is worked out behind a catch, so a throw
  // takes only that figure's place (level 1) and is tried again with every
  // reading. Logged once per distinct what-and-message (lib/failure.ts).
  const failures = new FailureLog(formatClock)
  let statusTry = $derived(data ? failures.attempt('the status', () => computeStatus(canaries, visitors, activeRange)) : null)
  let status = $derived(statusTry?.ok ? statusTry.value : null)
  let statusFail = $derived(statusTry && !statusTry.ok ? statusTry.fail : null)
  let sentenceTry = $derived(
    data && trace ? failures.attempt('the summary', () => computeSentence(canaries, visitors, activeRange, trace.now, trace.last_hit, visitorsTotal ?? undefined)) : null,
  )
  let sentence = $derived(sentenceTry?.ok ? sentenceTry.value : null)
  let sentenceFail = $derived(sentenceTry && !sentenceTry.ok ? sentenceTry.fail : null)
  // The footer speaks for whichever page is showing: the cage's summary,
  // or this canary's own closing line.
  let footerTry = $derived(
    !data || !trace
      ? null
      : route.name === 'canary'
        ? canaryPage
          ? failures.attempt('the footer', () => canaryFooter({ page: canaryPage!, trace, visitors, history }))
          : null
        : route.name === 'visitors'
          ? failures.attempt('the footer', () => visitorsFooter(visitors, activeRange, visitorsTotal ?? visitors.length))
          : route.name === 'settings'
            ? null
            : failures.attempt('the footer', () => computeFooter(canaries, visitors, activeRange, trace.now, trace.last_hit, visitorsTotal ?? undefined)),
  )
  let footer = $derived(footerTry?.ok ? footerTry.value : null)
  let footerFail = $derived(footerTry && !footerTry.ok ? footerTry.fail : null)

  // Level 2: anything else in main throws while drawing. The boundary round
  // main's content reports here; the line itself sits outside the boundary,
  // so it stays the same node while retries keep failing.
  let pageFail = $state<Failure | null>(null)
  let pageReset: (() => void) | null = null
  function pageFailed(error: unknown, reset: () => void) {
    pageReset = reset
    pageFail = failures.failed('the page', error)
  }
  /** The boundary's content drew to its end (lib/Drawn.svelte). */
  function pageDrawn() {
    // Cleared even when a navigation already took the line away (retryPage
    // with `fresh`): a later failure is then new, logged again with a new
    // `since` (#282 review, rule 4).
    failures.cleared('the page')
    pageFail = null
  }
  /** Tries the drawing again: on a new reading, a range change (`fresh`
   *  false: the line stays until the retry has worked) or a navigation
   *  (`fresh` true: a different page, so the old line goes at once). */
  function retryPage(fresh: boolean) {
    const reset = pageReset
    if (!reset) return
    pageReset = null
    if (fresh) pageFail = null
    // A retry that fails again reports through pageFailed, and the line
    // stays the same node; one that draws clears it through pageDrawn.
    reset()
  }
  $effect(() => {
    void route
    untrack(() => retryPage(true))
  })
  $effect(() => {
    void activeRange
    untrack(() => retryPage(false))
  })

  // `copy details`: the full report to the clipboard, or the fallback words.
  let copyRefused = $state<Record<string, boolean>>({})
  async function copyDetails(part: Part, f: Failure) {
    const key = `${part}|${f.at}`
    try {
      if (!navigator.clipboard?.writeText) throw new Error('no clipboard')
      await navigator.clipboard.writeText(report(part, f, aboutVersion))
      copyRefused[key] = false
    } catch {
      copyRefused[key] = true
    }
  }

  // The strip's mail item (issue #55). Measured against trace.now, the
  // same clock every other duration on this page uses, so a fixture
  // scene reads the same as a live fleet. Null until both reads have
  // landed -- there is no useful "mail ok · last ? ago".
  let mailStatus = $derived(trace ? mailLine(mail, trace.now) : null)

  // #49 slice 3c-1: what the storage item and band draw, nothing behind the
  // door (C23). The since clock is the page's: trace.now, else the browser's.
  let phoneBand = $derived(isAdmin && phoneAlerts ? phoneNoticeOf(phoneAlerts, trace?.now ?? new Date().toISOString()) : null)
  let accounts = $derived(isAdmin ? holdsNotice(holds, holdsNow, hiddenHolds) : { red: null, amber: null })
  let stg = $derived(phase === 'in' ? storageView(storage, trace?.now ?? new Date().toISOString()) : null)
  let bandShown = $derived(stg !== null && !(stg.band.hide && bandHiddenKey === stg.key))

  const WEEKDAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']
  const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']

  /** "the cage · sat 5 sep · 22:04:31" (quiet/silent) or "the cage · fri
   * 12 sep · 1 flagged · N hits today" (live) -- gen.py's `.grp` line
   * above the hero. N counts trace.canaries[].hits whose `at` falls on
   * the same UTC calendar day as trace.now (issue #39) -- Canary.hits
   * is a range total, not "today". */
  let grpLine = $derived.by(() => {
    if (!trace) return { lead: '', flagged: '', tail: '' }
    const t = trace
    const r = failures.attempt('the group line', () => groupLine(t))
    return r.ok ? r.value : { lead: 'the cage', flagged: '', tail: '' }
  })
  function groupLine(trace: NonNullable<typeof data>['trace']) {
    const d = new Date(trace.now)
    const day = `${WEEKDAYS[d.getUTCDay()]} ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}`
    if (status?.kind === 'live') {
      const hitsToday = trace.canaries.reduce(
        (sum, c) => sum + c.hits.filter((h) => isSameUTCDate(h.at, trace.now)).reduce((n, h) => n + (h.repeats ?? 1), 0),
        0,
      )
      return { lead: `the cage · ${day} · `, flagged: `${status.flagCount} flagged`, tail: ` · ${hitsToday} hits today` }
    }
    return { lead: `the cage · ${day} · ${formatClock(trace.now)}`, flagged: '', tail: '' }
  }
</script>

<!-- #257 (ADR-0020): the status strip's count is one of the visitors page's
     two ways in -- a link on every other page, the chip the range chips use
     on the page itself. -->
<!-- #282 (round 30): the detail line under a failure line. Never the
     error's message: lib/failure.ts passes each part through its pattern. -->
{#snippet failDetail(part: Part, f: Failure)}
  <p class="fd">{detailWords(part, f, aboutVersion)}<button type="button" class="lk" onclick={() => copyDetails(part, f)}
      >{copyRefused[`${part}|${f.at}`] ? 'could not copy · see the browser console' : 'copy details'}</button
    ></p>
{/snippet}

{#snippet visitorsSlot(n: number)}
  {#if route.name === 'visitors'}<span class="vl on">{n} visitors</span>{:else}<a class="vl" href={visitorsHref}>{n} visitors</a>{/if}
{/snippet}

{#if shellShown}
<div class="scene">
  <div class="wordmark" aria-label="Birdcage">BIRD<em>CAGE</em></div>

  <div class="status" aria-label="Status" role="status">
    <div class="ranges" role="group" aria-label="Time range">
      {#each RANGES as range (range)}
        <button
          type="button"
          class:on={range === activeRange}
          aria-pressed={range === activeRange}
          onclick={() => (activeRange = range)}
        >
          {RANGE_LABELS[range]}
        </button>
      {/each}
    </div>
    {#if statusFail}
      <span class="dim">status not worked out</span>
      {@render failDetail('count', statusFail)}
    {:else if status === null}
      <span class="dim">no data yet</span>
    {:else if canaries.length === 0}
      <span><span class="dot off" aria-hidden="true"></span>NOTHING ENROLLED</span>
      {@render visitorsSlot(0)}
    {:else if status.kind === 'silent'}
      <span
        ><span class="dot off" aria-hidden="true"></span>{status.okCount} of {status.total} phoning home &middot;
        <span class="mute">{status.silentName} silent {status.silentFor}</span></span
      >
      {@render visitorsSlot(visitorsTotal ?? status.visitorCount)}
    {:else if status.kind === 'critical'}
      <span
        ><span class="dot off" aria-hidden="true"></span>{status.okCount} of {status.total} phoning home &middot;
        <span class="crit">{status.label}</span></span
      >
      {@render visitorsSlot(visitorsTotal ?? status.visitorCount)}
    {:else if status.kind === 'degraded'}
      <span
        ><span class="dot off" aria-hidden="true"></span>{status.okCount} of {status.total} phoning home &middot;
        <span class="degr">{status.label}</span></span
      >
      {@render visitorsSlot(visitorsTotal ?? status.visitorCount)}
    {:else if status.kind === 'live'}
      <span><span class="dot" aria-hidden="true"></span>LIVE &middot; {status.total} agents</span>
      {#if status.flagCount > 0}<span class="flag">&#9873; <b>{status.flagCount}</b></span>{/if}
      {@render visitorsSlot(visitorsTotal ?? status.visitorCount)}
    {:else}
      <span><span class="dot" aria-hidden="true"></span>QUIET &middot; {status.okCount} of {status.total} phoning home</span>
      {@render visitorsSlot(visitorsTotal ?? status.visitorCount)}
    {/if}
    <!-- issue #55: after the visitors count, in the strip's own voice
         and its existing classes -- muted for "off" and "ok", the alarm
         class only when mail has actually stopped working, since
         nothing else on this page would go red about that. -->
    {#if mailStatus}<span class={mailStatus.cls} title={mailStatus.detail}>{mailStatus.text}</span>{/if}
    <!-- #49 slice 3c: the alert storage item; for an admin it is the link to Settings (C27), for anyone else plain text. -->
    {#snippet stgInner(i: NonNullable<typeof stg>['item'])}{i.word}<span
        class="mt"
        class:ov={i.mark !== null}
        style="--f:{i.fill}%{i.mark !== null ? `; --mark:${i.mark}%` : ''}"
        aria-hidden="true"><i></i></span
      ><b>{i.tail}</b>{/snippet}
    {#if stg}{#if isAdmin}<a class="stg {stg.item.cls}" href={settingsHref} onclick={goSettings}>{@render stgInner(stg.item)}</a>{:else}<span class="stg {stg.item.cls}">{@render stgInner(stg.item)}</span>{/if}{/if}
    <!-- The signed-in account, and under it the sign-out menu: only while
         signed in (behind the expired door there is no role to show). -->
    {#if session?.authenticated && session.username}
      <span class="who-box" bind:this={menuBox}>
        <button
          type="button"
          class="who"
          bind:this={chipEl}
          aria-haspopup="menu"
          aria-expanded={menuOpen}
          onkeydown={(e) => e.key === 'Escape' && menuOpen && (e.preventDefault(), closeMenu())}
          onclick={toggleMenu}>{session.username} ({session.role})</button
        >
        {#if menuOpen}
          <div class="menu" role="menu" tabindex="-1" aria-label="account" onkeydown={menuKey}>
            {#if session.hasLocalPassword}<button type="button" role="menuitem" onclick={() => openSheet('password')}>Change password</button>
              <button type="button" role="menuitem" onclick={() => openSheet('totp')}>Authenticator app <span class="st">{session.hasTOTP ? 'on' : 'off'}</span></button>
              {#if session.passkeys && (session.passkeys.status === 'ready' || (session.passkeys.count ?? 0) > 0)}<button type="button" role="menuitem" onclick={() => openSheet('passkeys')}
                  >Passkeys <span class="st">{session.passkeys.count ? session.passkeys.count : 'none'}</span></button
                >{/if}
              <button type="button" role="menuitem" onclick={() => openSheet('codes')}>New recovery codes…</button>
              <hr />{/if}
            <button type="button" role="menuitem" onclick={signOut}>Sign out</button>
            {#if signOutFailed}<p class="menu-error" role="alert">Could not sign out. Try again.</p>{/if}
          </div>
        {/if}
      </span>
    {/if}
  </div>

  <nav class="deck" aria-label="Pages">
    <a href={cageHref} class:on={route.name === 'cage'} aria-current={route.name === 'cage' ? 'page' : undefined}>the cage</a>
    {#each canaries as c (c.id)}
      <a
        href={canaryHref(c.id)}
        class="lane-{c.lane}"
        class:on={route.name === 'canary' && route.id === c.id}
        aria-current={route.name === 'canary' && route.id === c.id ? 'page' : undefined}>{c.id}</a
      >
    {/each}
    <!-- #257: VISITORS returns to the rail under the cage and its canaries. -->
    <a
      href={visitorsHref}
      class="pg"
      class:on={route.name === 'visitors'}
      aria-current={route.name === 'visitors' ? 'page' : undefined}>visitors</a
    >
    {#if isAdmin}
      <a href={settingsHref} class="pg set" class:on={route.name === 'settings'} aria-current={route.name === 'settings' ? 'page' : undefined}>settings</a>
    {/if}
  </nav>

  <!-- #49 slice 3c-1: the storage band, one line under the top bar on every page (C20).
       Amber sits in a status region that is always in the page, so screen
       readers announce it when it fills; red is an alert, announced on insert. -->
  {#snippet storageBand(b: NonNullable<typeof stg>['band'], key: string)}
    <div class="ntc" class:r={b.red} role={b.red ? 'alert' : undefined}>
      <p class="t"><b>{b.bold}</b> {#each b.rest as part, i (i)}{#if part.nb}<span class="nb">{part.text}</span>{:else}{part.text}{/if}{/each}</p>
      <span class="a"
        >{#if b.visitors}<a class="lk" href={visitorsHref}>visitors</a>{/if}{#if isAdmin && route.name !== 'settings'}{#if b.visitors}<span class="dt">&middot;</span>{/if}<a class="lk" href={settingsHref} onclick={goSettings}>settings</a>{/if}{#if b.hide}{#if b.visitors || (isAdmin && route.name !== 'settings')}<span class="dt">&middot;</span>{/if}<button type="button" class="lk" onclick={() => hideBand(key)}>hide</button
          >{/if}</span
      >
    </div>
  {/snippet}
  <!-- #60 slice 3 (round 32): the phone alerts notice, the same markup in amber, under the storage band when both
       show, with `settings` at its right end except on the settings page, and no `hide`. -->
  {#snippet phoneNotice(b: { bold: string; rest: string })}
    <div class="ntc">
      <p class="t"><b>{b.bold}</b> {b.rest}</p>
      <span class="a">{#if route.name !== 'settings'}<a class="lk" href={settingsHref} onclick={goSettings}>settings</a>{/if}</span>
    </div>
  {/snippet}
  <!-- #189 (round 33): the accounts notice, on the settings page too. Red is a disabled sign-in. -->
  {#snippet accountsNotice(b: HoldsLine, red: boolean)}
    <div class="ntc" class:r={red} role={red ? 'alert' : undefined}>
      <p class="t"><b>{b.bold}</b> {b.rest}</p>
      <span class="a"
        ><a class="lk" href={settingsHref} onclick={(e) => goPeople(e, b.covers)}>people</a>{#if b.hide}<span class="dt">&middot;</span><button type="button" class="lk" onclick={() => hideHolds(b.hides)}>hide</button>{/if}</span
      >
    </div>
  {/snippet}
  <!-- Red lines first, each an alert outside the status region; then the amber ones. Storage, phone alerts, accounts. -->
  {#if stg && bandShown && stg.band.red}{@render storageBand(stg.band, stg.key)}{/if}
  {#if accounts.red}{@render accountsNotice(accounts.red, true)}{/if}
  <div class="ntc-live" role="status">
    {#if stg && bandShown && !stg.band.red}{@render storageBand(stg.band, stg.key)}{/if}
    {#if phoneBand}{@render phoneNotice(phoneBand)}{/if}
    {#if accounts.amber}{@render accountsNotice(accounts.amber, false)}{/if}
  </div>

  <main
    aria-label={route.name === 'canary' ? route.id : route.name === 'visitors' ? 'visitors' : route.name === 'settings' ? (isAdmin ? 'settings' : 'admins only') : 'the cage'}
    class:flow={route.name === 'visitors' || route.name === 'settings'}
  >
    <!-- The sentence (#38), the band (#37), the tiles and the events
         (#38) -- but only once the first fetch has landed (issue #39):
         no data yet draws only this state line, in the concept's voice,
         at the hero sentence's position. -->
    <!-- #282 level 2: the safety net round what fills main (not the shell);
         its line is drawn outside the boundary, below. -->
    {#if pageFail}
      <div class="state-line" role="alert">
        {route.name === 'cage' ? 'the cage page could not be drawn' : 'this page could not be drawn'} &middot; retrying in 30 s
        {@render failDetail('page', pageFail)}
      </div>
    {/if}
    <svelte:boundary onerror={pageFailed}>
    {#if route.name === 'settings'}
      {#if isAdmin && session?.username}
        <SettingsPage me={session.username} hasTOTP={session.hasTOTP} passkeys={session.passkeys?.count ?? 0} {storage} {storageTried} {phoneAlerts} {phoneAlertsTried} now={trace?.now ?? new Date().toISOString()} rereadPhoneAlerts={() => readPhoneAlerts()} rereadHolds={() => readHolds()} {landing} onlanded={() => (landing = null)} />
      {:else if session?.role !== undefined && !isAdmin}
        <p class="state-line" role="alert">{SETTINGS_REFUSED}</p>
      {:else}
        <!-- An incomplete session (an admin with no name yet, or no role): the waiting line the app draws elsewhere. -->
        <div class="state-line">listening for the cage&hellip;</div>
      {/if}
    {:else if route.name === 'visitors'}
      <!-- #257: the visitors page. Until the first read lands (or while it
           fails) only the neutral group line shows; the footer says why. -->
      {#if data && trace}
        <VisitorsPage
          {visitors}
          total={visitorsTotal ?? visitors.length}
          nextCursor={visitorsNextFor?.range === activeRange && visitorsNextFor.want === visitorsWindow ? visitorsNext : null}
          {canaries}
          {trace}
          range={activeRange}
          rangeLabel={RANGE_LABELS[activeRange]}
          onolder={olderVisitors}
        />
      {:else}
        <div class="vgrp">visitors &middot; {RANGE_LABELS[activeRange]}</div>
      {/if}
    {:else if !data}
      <div class="state-line">{#if loaderState.phase === 'error'}the cage is not answering &middot; retrying in 30 s{:else}listening for the cage&hellip;{/if}</div>
    {:else if route.name === 'canary'}
      <!-- Issue #118: one canary's own page. The shell above is
           unchanged; only what fills main is. -->
      {#if canaryPage && trace}
        <CanaryPage page={canaryPage} {trace} {visitors} {history} runs={canaryRuns} range={activeRange} role={session?.role} onchanged={refetchNow} />
      {:else}
        <div class="state-line">
          {#if canaryFailed}there is no agent called {route.id} &middot; <a href={cageHref}>back to the cage</a>{:else}listening
            for {route.id}&hellip;{/if}
        </div>
      {/if}
    {:else if (sentence || sentenceFail) && trace}
      <div class="top">
        <div class="head">
          <div class="grp">{grpLine.lead}{#if grpLine.flagged}<span class="r">{grpLine.flagged}</span>{grpLine.tail}{/if}</div>
          {#if sentenceFail}
            <!-- #282 level 1: the sentence's own two lines, one alert. -->
            <div role="alert">
              <div class="hero"><span class="w">The summary could not be worked out.</span></div>
              <div class="sub">Everything below is still live. The summary is tried again with each reading.</div>
              {@render failDetail('summary', sentenceFail)}
            </div>
          {:else if sentence}
          <div class="hero">
            {#each sentence.hero as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b
              >{:else}<span class={seg.cls}>{seg.text}</span>{/if}{/each}
          </div>
          <div class="sub">
            {#each sentence.sub as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b
              >{:else}<span class={seg.cls}>{seg.text}</span>{/if}{/each}
          </div>
          {/if}
          {#if canaries.length === 0}
            <!-- The empty install's intro takes the sub's place, under the headline (round-19 ap-empty). -->
            <div class="sub lede">
              The cage is empty, not quiet: nothing is being watched. Three commands on the machine running birdcage put
              the first canary on the trace.
            </div>
          {/if}
        </div>
        <Band {trace} />
      </div>
      {#if canaries.length === 0}
        <EmptyInstall />
      {:else}
      <Tiles {canaries} {trace} range={activeRange} role={session?.role} onchanged={refetchNow} />
      <History {history} failed={historyFailed} range={activeRange} />
      {/if}
      <Events {canaries} {visitors} total={visitorsTotal ?? undefined} {trace} range={activeRange} role={session?.role} onchanged={refetchNow} />
    {/if}
    <Drawn onshown={pageDrawn} />
    </svelte:boundary>
  </main>

  <footer class="foot" aria-label="Summary">
    {#if route.name === 'visitors' && (loaderState.phase === 'error' || loaderState.phase === 'stale')}
      <span>the visitors could not be read &middot; retrying in 30 s</span>
    {:else if data && loaderState.phase === 'stale'}
      <span>the cage is not answering</span>
    {:else if data && route.name === 'cage' && canaries.length === 0}
      <span><b>nothing enrolled</b> · nothing watched yet — the cage is empty, not quiet</span>
    {:else if footer && !(route.name === 'cage' && sentenceFail)}
      <!-- One span, like gen.py: .foot is a flex row, and flex items drop
           the spaces between the segments. -->
      <span
        >{#each footer as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b
          >{:else}<span class={seg.cls}>{seg.text}</span>{/if}{/each}</span
      >
    {/if}
  </footer>
  <!-- #282: a failed footer leaves the footer empty; its detail line sits just below. -->
  {#if footerFail}{@render failDetail('footer', footerFail)}{/if}

  <button type="button" class="ibtn" aria-label="About birdcage" aria-haspopup="dialog" bind:this={ibtnEl} onclick={openAbout}>i</button>

  {#if aboutOpen}
    <div class="about-dim" role="presentation" onclick={closeAbout}></div>
    <div
      class="sheet"
      role="dialog"
      aria-modal="true"
      aria-label="About birdcage"
      tabindex="-1"
      bind:this={sheetEl}
      onkeydown={aboutKey}
    >
      <button type="button" class="x" bind:this={closeEl} onclick={closeAbout}>esc &middot; close</button>
      <h2>BIRD<em>CAGE</em></h2>
      <div class="v">{aboutVersion ? `birdcage ${aboutVersion}` : 'birdcage'}</div>
      <p>
        A cage of canaries that report what touches them. Birdcage reports; blocking is mikroview's.
        {#if session?.username}Signed in as <b>{session.username}</b>{#if session.role}, {session.role}{/if}.{/if}
      </p>
      <h3>how to read the page</h3>
      <p>
        The band is time, newest at the right, one line per canary in its lane colour. A rise on a line is a visitor
        touching that canary; the sentence above it says what the cage makes of the range chosen at the top right.
      </p>
      <h3>what is not on the dashboard yet</h3>
      <p>
        <b>Audit log</b> &mdash; every admin action is written, append-only, to the database. Nothing reads it back
        yet.
      </p>
      <p>
        <b>Settings</b> &mdash; set on the host with <code>birdcage settings set</code> and the environment
        (docs/configuration.md). The dashboard writes a self-test, a maintenance window, the keep periods for alerts, mail and history, and people and keys.
      </p>
    </div>
  {/if}

  {#if sheet === 'password'}
    <ChangePassword onclose={closeSheet} onsignedout={sheetSignedOut} />
  {:else if sheet === 'totp'}
    <AuthApp
      on={session?.hasTOTP === true}
      fresh={session?.passwordFresh === true}
      passkeys={session?.passkeys?.count ?? 0}
      onclose={closeSheet}
      onchanged={sessionChanged}
      onsignedout={sheetSignedOut}
    />
  {:else if sheet === 'codes'}
    <RecoveryCodes onclose={closeSheet} />
  {:else if sheet === 'passkeys'}
    <Passkeys
      hasTOTP={session?.hasTOTP === true}
      canAdd={session?.passkeys?.status === 'ready'}
      fresh={session?.passwordFresh === true}
      onclose={closeSheet}
      onchanged={sessionChanged}
      onsignedout={sheetSignedOut}
      oncodes={() => (sheet = 'codes')}
    />
  {/if}
</div>
{/if}

{#if doorShown && session}
  {#key doorVisit}
    <Door {session} onenter={enter} {leaving} arrival={doorArrival} />
  {/key}
{/if}

<style>
  .scene {
    position: relative;
    /* The storage band's top margin stays inside, so the top bar does not
       move down with it (#49 3c-1). */
    display: flow-root;
    min-height: 100vh;
  }

  .wordmark {
    position: absolute;
    top: 18px;
    left: 24px;
    font-weight: 800;
    font-size: 15px;
    letter-spacing: 0.04em;
  }
  .wordmark em {
    font-style: normal;
    color: var(--accent);
  }

  .status {
    position: absolute;
    top: 20px;
    right: 40px;
    display: flex;
    gap: 16px;
    align-items: center;
    font: 11px var(--mono);
    color: var(--ink-2);
  }
  .status .dim {
    color: var(--ink-3);
  }
  .status .dot {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ok);
    margin-right: 5px;
    vertical-align: 1px;
  }
  .status .dot.off {
    background: none;
    border: 1.5px solid var(--ink-2);
  }
  @media (prefers-reduced-motion: no-preference) {
    .status .dot {
      animation: pulse 1.8s ease-in-out infinite;
    }
    .status .dot.off {
      animation: none;
    }
    @keyframes pulse {
      50% {
        opacity: 0.4;
      }
    }
  }
  .status .flag {
    color: var(--alarm);
  }
  .status .flag b {
    color: var(--void);
    background: var(--alarm);
    border-radius: 9px;
    padding: 0 7px;
    font-weight: 700;
    font-size: 10.5px;
  }
  .status .mute {
    color: var(--ink);
    font-weight: 700;
  }
  /* issue #45's critical/degraded pill text, alongside .mute (silent)
     and .flag (an active sweep). */
  .status .crit {
    color: var(--alarm);
    font-weight: 700;
  }
  .status .degr {
    color: var(--repeat);
    font-weight: 700;
  }
  /* #257: the count as the way in (round 20 AR), and as the chip on the
     visitors page itself. */
  .status .vl {
    color: var(--ink);
    text-decoration: underline dotted var(--accent);
    text-underline-offset: 3px;
  }
  .status .vl.on {
    text-decoration: none;
    background: var(--raised);
    border: 1px solid var(--hair-2);
    border-radius: 4px;
    padding: 2px 9px;
  }
  .status .vl:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }
  .status .who-box {
    position: relative;
  }
  .status .who {
    color: var(--ink-3);
    background: none;
    border: 1px solid var(--hair-2);
    border-radius: 999px;
    padding: 2px 10px;
    font: inherit;
    cursor: pointer;
  }
  /* The sign-out menu: under the chip, right-aligned, in the shell's
     tokens and the chip's own type. */
  .status .menu {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    z-index: 10;
    min-width: 100%;
    background: var(--raised);
    border: 1px solid var(--hair-2);
    border-radius: 6px;
    padding: 4px;
    font: inherit;
    white-space: nowrap;
  }
  .status .menu button {
    display: block;
    width: 100%;
    text-align: left;
    background: none;
    border: none;
    border-radius: 4px;
    padding: 4px 8px;
    color: var(--ink-2);
    font: inherit;
    cursor: pointer;
  }
  .status .menu button:hover,
  .status .menu button:focus-visible {
    color: var(--ink);
    background: var(--hair-2);
    outline: none;
  }
  .status .menu .st {
    margin-left: 14px;
    color: var(--ink-3);
    font-size: 0.92em;
  }
  .status .menu hr {
    border: 0;
    border-top: 1px solid var(--hair-2);
    margin: 4px 2px;
  }
  .status .who[aria-expanded='true'] {
    color: var(--ink);
    border-color: var(--accent);
  }
  .status .menu-error {
    margin: 4px 8px 2px;
    color: var(--ink-3);
  }

  .ranges {
    display: flex;
    gap: 4px;
    margin-right: 8px;
  }
  .ranges button {
    background: none;
    border: none;
    font: 11px var(--mono);
    color: var(--ink-3);
    padding: 2px 9px;
    border-radius: 4px;
  }
  .ranges button.on {
    color: var(--ink);
    background: var(--raised);
    border: 1px solid var(--hair-2);
  }

  .deck {
    position: fixed;
    right: 8px;
    top: 50%;
    transform: translateY(-50%);
    display: flex;
    flex-direction: column;
    gap: 30px;
    align-items: center;
    /* Many canaries: stay inside the window and scroll, never run off it. */
    max-height: calc(100vh - 140px);
    overflow-y: auto;
    scrollbar-width: none;
  }
  /* Clear of the storage band (#49 3c-1): its 43px, twice, keeps it centred. */
  .scene:has(.ntc) .deck {
    max-height: calc(100vh - 226px);
  }
  .deck a {
    flex: none;
    writing-mode: sideways-lr;
    color: var(--ink-3);
    text-decoration: none;
    font: 500 9.5px var(--mono);
    letter-spacing: 0.22em;
  }
  .deck a:first-child {
    text-transform: uppercase;
  }
  .deck a.lane-lan {
    color: var(--lan);
  }
  .deck a.lane-srv {
    color: var(--srv);
  }
  .deck a.lane-iot {
    color: var(--iot);
  }
  .deck a.lane-guest {
    color: var(--guest);
  }
  .deck a:first-child.on,
  .deck a.pg.on {
    color: var(--ink);
  }
  /* #257: VISITORS, set apart from the cage and its canaries. */
  .deck a.pg.set {
    margin-top: 0;
  }
  .deck a.pg {
    margin-top: 14px;
    text-transform: uppercase;
  }
  .deck a.on {
    font-size: 12px;
    letter-spacing: 0.26em;
  }
  .deck a:focus-visible,
  .ibtn:focus-visible,
  .sheet .x:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }

  /* Below 1600 wide the page is a flow (ADR-0018): the left and right
     rails keep the canvas's 54px and 80px, the sentence and the band
     share one grid cell (the band is drawn over the sentence's rows, as
     on the canvas), and the rest follows in order. */
  main {
    padding: 60px 80px 0 54px;
    min-height: calc(100vh - 60px - 40px);
  }
  /* #257: the visitors page is in the flow at every size, so the footer
     follows its last block rather than the bottom of the window. */
  main.flow {
    min-height: 0;
  }
  .vgrp {
    padding-top: 10px;
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .top {
    display: grid;
    margin: -60px -80px 0 -54px;
  }
  .top > :global(*) {
    grid-area: 1 / 1;
  }
  .head {
    padding: 70px 80px 0 54px;
    align-self: start;
    min-width: 0;
  }

  /* The sentence (issue #38): in the flow below 1600x1000; at the canvas
     size the media query at the end of this block puts .grp/.hero/.sub at
     gen.py's coordinates, absolute within .scene (same coordinate system as
     the wordmark and status above). */
  .grp {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .grp .r {
    color: var(--alarm);
  }
  .hero {
    margin-top: 10px;
    font: 500 26px/1.2 var(--sans);
    color: var(--ink);
    letter-spacing: -0.01em;
  }
  .hero :global(b) {
    font-weight: 700;
  }
  .sub {
    margin-top: 9px;
    max-width: 900px;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .sub :global(b) {
    color: var(--ink);
    font-weight: 600;
  }
  .hero :global(.ok),
  .sub :global(.ok),
  .foot :global(.ok) {
    color: var(--ok);
  }
  .hero :global(.r),
  .sub :global(.r),
  .foot :global(.r) {
    color: var(--alarm);
  }
  .sub :global(.ip),
  .foot :global(.ip) {
    font: 12.5px var(--mono);
    color: var(--ink);
  }

  /* Loading/error, issue #39: the hero sentence's own position, but the
     .sub font/colour -- one line, never a spinner, and nothing else on
     the page (no band/tiles/events/footer) until the first fetch lands. */
  .state-line {
    position: absolute;
    left: 54px;
    top: 94px;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .state-line a {
    color: var(--accent);
  }

  /* #282 (round 30): a figure that could not be worked out, and the detail
     line under each failure line. */
  .hero .w {
    color: var(--now);
  }
  .fd {
    margin: 6px 0 0;
    font: 10.5px/1.5 var(--mono);
    color: var(--ink-3);
    white-space: nowrap;
  }
  .fd .lk {
    background: none;
    border: 0;
    padding: 0;
    font: 10.5px var(--mono);
    color: var(--ink-3);
    margin-left: 14px;
    text-decoration: underline;
    text-decoration-color: color-mix(in srgb, var(--accent) 45%, transparent);
    text-underline-offset: 3px;
    cursor: pointer;
  }
  .fd .lk:hover {
    color: var(--ink);
  }
  .fd .lk:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }
  .status .fd {
    position: absolute;
    right: 0;
    top: 100%;
    margin: 4px 0 0;
  }
  .foot + .fd {
    margin: -8px 40px 0 0;
    text-align: center;
  }

  .foot {
    display: flex;
    padding: 22px 40px 14px 0;
    justify-content: center;
    font: 12.5px var(--sans);
    color: var(--ink-2);
  }
  .foot :global(b) {
    color: var(--ink);
    font-weight: 600;
  }

  .ibtn {
    position: absolute;
    left: 14px;
    bottom: 12px;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    border: 1px solid var(--hair-2);
    background: none;
    color: var(--ink-3);
    font: italic 600 11px Georgia, serif;
    text-align: center;
    line-height: 16px;
    padding: 0;
  }

  /* #49 slice 3c-1: the storage item's gauge and the band, round 29's
     .mt, .stg and .ntc with the app's own tokens. */
  .status .stg {
    white-space: nowrap;
  }
  .status .stg b {
    font-weight: 700;
  }
  .status .stg.w {
    color: var(--now);
  }
  .status .stg.r {
    color: var(--alarm);
  }
  .status a.stg {
    text-decoration: none;
  }
  .mt {
    display: inline-block;
    position: relative;
    width: 44px;
    height: 4px;
    border-radius: 2px;
    background: var(--hair-2);
    vertical-align: 2px;
    margin: 0 7px;
  }
  .mt i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    width: var(--f);
    min-width: 2px;
    border-radius: 2px;
    background: currentColor;
  }
  .mt.ov::after {
    content: '';
    position: absolute;
    left: var(--mark);
    top: -3px;
    bottom: -3px;
    width: 2px;
    background: var(--void);
    box-shadow: 1px 0 0 var(--ink);
  }
  /* Edge to edge under the top bar; main's own top padding follows it. */
  .ntc {
    position: relative;
    display: grid;
    grid-template-columns: 1fr auto;
    column-gap: 40px;
    align-items: baseline;
    margin: 46px 0 -26px;
    padding: 10px 40px 11px 54px;
    background: color-mix(in srgb, var(--now) 7%, transparent);
    border-top: 1px solid color-mix(in srgb, var(--now) 22%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--now) 22%, transparent);
  }
  .ntc::before {
    content: '';
    position: absolute;
    left: 0;
    top: -1px;
    bottom: -1px;
    width: 3px;
    background: var(--now);
  }
  /* #60 (round 32): two bands touch, each keeping its own mark. */
  .ntc + .ntc,
  .ntc + .ntc-live > .ntc {
    margin-top: 25px;
  }
  .ntc.r {
    background: color-mix(in srgb, var(--alarm) 9%, transparent);
    border-color: color-mix(in srgb, var(--alarm) 30%, transparent);
  }
  .ntc.r::before {
    background: var(--alarm);
  }
  .ntc .t {
    margin: 0;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .ntc .t b {
    color: var(--ink);
    font-weight: 600;
    margin-right: 4px;
  }
  .ntc .nb,
  .ntc .a {
    white-space: nowrap;
  }
  .ntc .lk {
    background: none;
    border: 0;
    padding: 0;
    font: 12.5px var(--sans);
    color: var(--ink-2);
    text-decoration: underline;
    text-decoration-color: color-mix(in srgb, var(--accent) 45%, transparent);
    text-underline-offset: 3px;
    cursor: pointer;
  }
  .ntc .lk:hover {
    color: var(--ink);
  }
  .ntc .dt {
    color: var(--ink-3);
    margin: 0 7px;
  }

  /* The 1600x1000 canvas, as drawn: every block at its own coordinates. */
  @media (min-width: 1600px) and (min-height: 1000px) {
    /* With the band, the canvas's coordinates start under it. */
    .ntc + .ntc-live + main,
    .ntc-live:has(.ntc) + main {
      position: relative;
    }
    .top,
    .head {
      display: contents;
    }
    .grp {
      position: absolute;
      left: 54px;
      top: 70px;
      margin: 0;
    }
    .hero {
      position: absolute;
      left: 54px;
      top: 94px;
      margin: 0;
    }
    .sub {
      position: absolute;
      left: 54px;
      top: 134px;
      width: 900px;
      max-width: none;
      margin: 0;
    }
    /* #282: the summary's detail line, 6 px under the sub line (134 px and
       one 20 px line), as round 30 draws it. */
    .head .fd {
      position: absolute;
      left: 54px;
      top: 160px;
      margin: 0;
    }
    /* The footer stays in the flow, after the events (it used to be
       pinned at the bottom of the canvas, over the fourth row). */
  }

  /* The about sheet (round 19, direction AP). */
  .about-dim {
    position: absolute;
    inset: 0;
    background: rgba(6, 8, 14, 0.72);
    z-index: 20;
  }
  .sheet {
    position: absolute;
    left: 54px;
    bottom: 110px;
    width: 640px;
    max-width: calc(100% - 108px);
    box-sizing: border-box;
    padding: 22px 26px 20px;
    background: var(--raised);
    border: 1px solid var(--hair-2);
    border-radius: 10px;
    z-index: 21;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .sheet h2 {
    margin: 0 0 2px;
    font: 800 15px var(--sans);
    color: var(--ink);
    letter-spacing: 0.04em;
  }
  .sheet h2 em {
    font-style: normal;
    color: var(--accent);
  }
  .sheet .v {
    font: 11px var(--mono);
    color: var(--ink-3);
    margin-bottom: 14px;
  }
  .sheet h3 {
    margin: 14px 0 4px;
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .sheet p {
    margin: 0 0 6px;
  }
  .sheet b {
    color: var(--ink);
    font-weight: 600;
  }
  .sheet code {
    font-size: 11.5px;
  }
  .sheet .x {
    position: absolute;
    right: 14px;
    top: 12px;
    background: none;
    border: none;
    padding: 0;
    font: 11px var(--mono);
    color: var(--ink-3);
    cursor: pointer;
  }
</style>
