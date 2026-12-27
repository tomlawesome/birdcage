<script lang="ts">
  import { onMount } from 'svelte'
  // Issue #118: one canary's own page (round 7, direction O -- the line,
  // alone · ledger). Reached from its tile on the cage; keeps the shell
  // App.svelte draws and fills the main area with four blocks: the line
  // at its own scale, the self-test as a strip of cards, the history as
  // a thread, and the facts with the actions the state earns.
  //
  // Takes its data as props, like every other block on the dashboard --
  // App.svelte owns the fetching (issue #39's rule), including this
  // page's own /api/canaries/{id} read.
  import type { CanaryPageResponse, HistoryResponse, Range, RunsResponse, TraceResponse, Visitor } from './lib/types'
  import CanaryLine from './lib/band/CanaryLine.svelte'
  import { selfTestCards, silences, traceOf, type CanaryPageInput } from './lib/canary/model'
  import { canaryActions, canaryCrumb, canarySentence, selfTestHeading } from './lib/canary/sentence'
  import { answerWords, cardClass, gradeWords, SELF_TEST_NOTE } from './lib/canary/ledger'
  import { threadFooter, threadRows } from './lib/canary/thread'
  import { factRows } from './lib/canary/facts'
  import { runRows, stageTimeline } from './lib/canary/runs'
  import { formatClock } from './lib/sentence/time'
  import { MAINTENANCE_END_LABEL, MAINTENANCE_SET_LABEL, sendAdminWrite, writeErrorText, type AdminWrite } from './lib/adminWrite'

  let {
    page,
    trace,
    visitors,
    history,
    range,
    runs = null,
    role,
    onchanged,
  }: {
    page: CanaryPageResponse
    trace: TraceResponse
    visitors: Visitor[]
    history: HistoryResponse | null
    range: Range
    runs?: RunsResponse | null
    /** The signed-in role: the write pills are drawn for 'admin' only. */
    role?: string
    /** Asks App to refetch this page: after any 2xx write, and every
     * 10 s while a self-test is queued. */
    onchanged?: () => void
  } = $props()

  let input: CanaryPageInput = $derived({ page, trace, visitors, history })

  let crumb = $derived(canaryCrumb(input))
  let sentence = $derived(canarySentence(input))
  let heading = $derived(selfTestHeading(input))
  let cards = $derived(selfTestCards(page.canary))
  let rows = $derived(threadRows(input))
  let facts = $derived(factRows(input))
  let actions = $derived(canaryActions(input))

  // #227: the write pills. The self-test is queued server-side, so after
  // the 202 the pill reads "self-test queued…" until a fetch shows a run
  // issued later than the newest one at click time; App's refetch is
  // asked for every 10 s meanwhile.
  // The API gives runs no command id and the 202 no `created` flag, so
  // "queued" follows time and completion: from the click until no run
  // issued after it is still open, no run that was open at the click is
  // still open, and at least one of those two things was seen. The poll
  // stops after QUEUE_CEILING_MS (the API carries no deadline).
  const QUEUE_POLL_MS = 10_000
  const QUEUE_CEILING_MS = 10 * 60_000
  type Queued = { id: string; at: number; newest: number; openAtClick: string[] }
  const runsOf = () => page.self_test_runs
  const newestRun = (): number => Math.max(-Infinity, ...runsOf().map((r) => Date.parse(r.issued_at)))
  let queuedFrom: Queued | null = $state(null)
  let queued = $derived.by(() => {
    const q: Queued | null = queuedFrom
    if (q === null || q.id !== page.canary.id) return false
    const runs = runsOf()
    const newOnes = runs.filter((r) => Date.parse(r.issued_at) > q.newest)
    if (newOnes.some((r) => !r.completed_at)) return true
    if (runs.some((r) => q.openAtClick.includes(r.issued_at) && !r.completed_at)) return true
    return newOnes.length === 0 && q.openAtClick.length === 0
  })
  let actError: string | null = $state(null)
  let busy: AdminWrite[] = $state([])
  const maintenanceBusy = $derived(busy.includes('maintenance-set') || busy.includes('maintenance-end'))
  let inMaintenance = $derived(!!page.canary.maintenance_until)
  let isAdmin = $derived(role === 'admin')

  // #235: same Page Visibility pause as App.svelte's (#190): nothing is
  // asked while the tab is hidden; showing it re-runs the effect below.
  const isTabVisible = () => typeof document === 'undefined' || document.visibilityState !== 'hidden'
  let tabVisible = $state(isTabVisible())
  onMount(() => {
    const onVisibility = () => (tabVisible = isTabVisible())
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  })

  $effect(() => {
    const q = queuedFrom
    if (!queued || q === null) return
    if (!tabVisible) return
    const timer = setInterval(() => onchanged?.(), QUEUE_POLL_MS)
    const ceiling = setTimeout(() => (queuedFrom = null), Math.max(0, q.at + QUEUE_CEILING_MS - Date.now()))
    return () => {
      clearInterval(timer)
      clearTimeout(ceiling)
    }
  })

  async function write(kind: AdminWrite) {
    if (kind === 'selftest' ? queued || busy.includes('selftest') : maintenanceBusy) return
    actError = null
    busy = [...busy, kind]
    const id = page.canary.id
    const newest = newestRun()
    const openAtClick = runsOf()
      .filter((r) => !r.completed_at)
      .map((r) => r.issued_at)
    try {
      await sendAdminWrite(kind, id)
    } catch (err) {
      actError = writeErrorText(kind, err)
      return
    } finally {
      busy = busy.filter((k) => k !== kind)
    }
    if (kind === 'selftest') queuedFrom = { id, at: Date.now(), newest, openAtClick }
    onchanged?.()
  }

  // Issue #54: the upgrade-command fact row is a copyable code block,
  // not a label/value pair, so it renders outside the label/value grid
  // below. copiedLabel names which row's button last succeeded, cleared
  // after a couple of seconds -- the button is the only proof copying
  // worked, since the page can't tell the OS clipboard changed.
  let copiedLabel: string | null = $state(null)
  async function copyCommand(text: string, label: string) {
    try {
      await navigator.clipboard.writeText(text)
      copiedLabel = label
      setTimeout(() => {
        if (copiedLabel === label) copiedLabel = null
      }, 1500)
    } catch {
      // Clipboard API can be unavailable (insecure context, denied
      // permission) -- the command is still selectable text below.
    }
  }

  // ADR-0012 (issue #116): a scanner's own ordered-scan proof -- the
  // open run's stage timeline and the Runs list, shown only on a
  // scanner's own page (decision 11), beside the state history and
  // self-test ledger every canary page already has.
  let isScanner = $derived(page.facts.kind === 'scanner')
  let stageSteps = $derived(stageTimeline(page.canary.run?.stage))
  let runList = $derived(runRows(runs, trace.now))
  let dbRefresh = $derived(page.canary.db_refresh)

  let lineInput = $derived({
    canary: page.canary,
    trace: traceOf(input),
    now: trace.now,
    range,
    runs: page.self_test_runs,
    silences: silences(input),
  })

  // The lower half's own coordinates, as gen.py sets them: the ledger
  // and the facts start together, the thread sits under the ledger.
  const LOWER = 420
  const THREAD_TOP = LOWER + 190
  // At the canvas size the columns are absolute, so their heights are
  // measured: the legend sits at its drawn place (912) unless a column
  // reaches past it, and the spacer after it lets the footer follow.
  let ledgerEl: HTMLDivElement | undefined = $state()
  let threadEl: HTMLDivElement | undefined = $state()
  let factsEl: HTMLDivElement | undefined = $state()
  let scanEl: HTMLDivElement | undefined = $state()
  let ledgerH = $state(0)
  let threadH = $state(0)
  let factsH = $state(0)
  let scanH = $state(0)
  // jsdom has no ResizeObserver: the heights stay 0 there, which is the 912 default.
  $effect(() => {
    if (typeof ResizeObserver === 'undefined') return
    const pairs: Array<[HTMLDivElement | undefined, (h: number) => void]> = [
      [ledgerEl, (h) => (ledgerH = h)],
      [threadEl, (h) => (threadH = h)],
      [factsEl, (h) => (factsH = h)],
      [scanEl, (h) => (scanH = h)],
    ]
    const obs = pairs.map(([el, set]) => {
      if (!el) return null
      const o = new ResizeObserver(() => set(el.offsetHeight))
      o.observe(el)
      return o
    })
    return () => obs.forEach((o) => o?.disconnect())
  })
  const LEGEND_H = 30
  let legendTop = $derived(
    Math.max(912, LOWER + ledgerH + 28, THREAD_TOP + threadH + 28, LOWER + factsH + 28, THREAD_TOP + 260 + scanH + 28),
  )

  // Every mention of this canary -- its name in the crumb and the hero,
  // its lane in the facts -- carries its own lane colour, the same one
  // its tile and its line already use.
  const LANE_VAR: Record<string, string> = {
    lan: 'var(--lan)',
    srv: 'var(--srv)',
    iot: 'var(--iot)',
    guest: 'var(--guest)',
  }
  let laneColor = $derived(LANE_VAR[page.canary.lane] ?? 'var(--ink-2)')
</script>

<div class="page" style:--c={laneColor}>
<div class="top">
<div class="head">
<div class="grp" style:top="70px">
  {#each crumb as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b>{:else}<span class={seg.cls}>{seg.text}</span
    >{/if}{/each}
</div>
<div class="hero" style:top="94px">
  {#each sentence.hero as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b>{:else}<span class={seg.cls}
      >{seg.text}</span
    >{/if}{/each}
</div>
<div class="sub" style:top="134px">
  {#each sentence.sub as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b>{:else}<span class={seg.cls} title={seg.title}
      >{seg.text}</span
    >{/if}{/each}
</div>
</div>
<CanaryLine input={lineInput} />
</div>

<div class="lower">
<!-- The self-test as a ledger (ADR-0004 rule 3). -->
<div class="col ledger" style:top="{LOWER}px" bind:this={ledgerEl}>
  <h3>
    {heading.lead}{#if heading.verdict}<span class={heading.verdict.cls}>{heading.verdict.text}</span
      >{/if}{heading.tail}{#if heading.note}{' · '}<b>{heading.note}</b>{/if}
  </h3>
  {#if cards.length === 0}
    <div class="none">No self-test has completed for this agent yet — nothing to grade, which is not a fault.</div>
  {:else}
    <div class="strip">
      {#each cards as card (card.service)}
        <div class="svc {cardClass(card)}">
          <div class="n">{card.service}{#if card.port}<small>:{card.port}</small>{/if}</div>
          <div class="r">{answerWords(card)}</div>
          <div class="g">{gradeWords(card)}</div>
        </div>
      {/each}
    </div>
    <div class="strip-note">
      {#each SELF_TEST_NOTE as seg, i (i)}{#if seg.bold}<b>{seg.text}</b>{:else}{seg.text}{/if}{/each}
    </div>
  {/if}
</div>

<!-- The history as a thread (ADR-0004 rule 4). -->
<div class="col thread-col" style:top="{THREAD_TOP}px" bind:this={threadEl}>
  <h3>history &middot; every state this agent has been in &middot; newest first</h3>
  <div class="thread">
    {#each rows as row (row.key)}
      <div class="ev {row.dot}">
        <span class="t">{row.when}</span><b>{row.state}</b> —
        {#each row.detail as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b>{:else}<span class={seg.cls}
            >{seg.text}</span
          >{/if}{/each}
      </div>
    {/each}
    <div class="more">{threadFooter(input)}</div>
  </div>
</div>

<!-- The facts, and the actions the state earns (ADR-0004 rule 5). -->
<div class="col facts-col" style:top="{LOWER}px" bind:this={factsEl}>
  <h3>this agent</h3>
  <div class="facts">
    {#each facts as row (row.label)}
      {#if row.code}
        <span>{row.label}</span><span></span>
        <div class="code-row">
          <pre>{row.code}</pre>
          <button type="button" class="copy" onclick={() => copyCommand(row.code ?? '', row.label)}>
            {copiedLabel === row.label ? 'copied' : 'copy'}
          </button>
        </div>
      {:else}
        <span>{row.label}</span><span class={row.accent ? 'c' : ''}>{row.value}</span>
      {/if}
    {/each}
  </div>
  {#if actions.length > 0 || isAdmin}
    <div class="acts">
      {#each actions as action (action.label)}
        <span class="pill" class:quiet={action.quiet}>{action.label}</span>
      {/each}
      {#if isAdmin && page.canary.status !== 'silent'}
        <button type="button" class="pill" class:quiet={queued} disabled={queued || busy.includes('selftest')} onclick={() => write('selftest')}>
          {queued ? 'self-test queued…' : 'run the self-test now ▸'}
        </button>
      {/if}
      {#if isAdmin}
        <button
          type="button"
          class="pill"
          class:quiet={!inMaintenance}
          disabled={maintenanceBusy}
          onclick={() => write(inMaintenance ? 'maintenance-end' : 'maintenance-set')}
        >
          {inMaintenance ? MAINTENANCE_END_LABEL : MAINTENANCE_SET_LABEL}
        </button>
      {/if}
    </div>
    {#if actError}<p class="act-error" role="alert">{actError}</p>{/if}
  {/if}
</div>

<!-- ADR-0012 decision 11 (issue #116): a scanner's own proof -- the
     open run's stage timeline and the Runs list, beside the history
     thread and the self-test ledger every canary page already has. -->
{#if isScanner}
  <div class="col scan-col" style:top="{THREAD_TOP + 260}px" bind:this={scanEl}>
    <h3>scan stage</h3>
    {#if stageSteps.length > 0}
      <div class="stages" role="list" aria-label="Scan stage">
        {#each stageSteps as step (step.stage)}
          <div class="stage {step.state}" role="listitem">{step.label}</div>
        {/each}
      </div>
    {:else}
      <div class="none">No scan is open right now.</div>
    {/if}
    {#if dbRefresh}
      <div class="db-refresh">vulnerability list refresh failing since {formatClock(dbRefresh.failing_since)}</div>
    {/if}

    <h3 class="runs-h">runs</h3>
    {#if runList.length === 0}
      <div class="none">No scan has been ordered for this agent yet.</div>
    {:else}
      <div class="runs" role="table" aria-label="Runs">
        {#each runList as row (row.key)}
          <div class="run-row" role="row">
            <span class="trig">{row.trigger}</span>
            <span class="issued">{row.issued}</span>
            <span class="ended">{row.ended}</span>
            <span class="verdict {row.verdictCls}">{row.verdict}</span>
            <span class="last-stage">{row.lastStage}</span>
            <span class="reason">{row.reason}</span>
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/if}

</div>

<div class="legend" style:top="{legendTop}px">
  <span><span class="ln"></span>the line is this agent's heartbeat, unbroken</span>
  <span><span class="gap"></span>a drop is silence</span>
  <span
      ><span class="tick"></span>a hollow tick under the line is birdcage testing its own agent{#if page.facts
        .self_test_enabled}, {page.facts.self_test_schedule} daily{/if}</span
    >
  <span
    >a rise is a visitor:
    <i style:background="var(--sweep)"></i>sweep
    <i style:background="var(--repeat)"></i>repeat
    <i style:background="var(--inside)"></i>from inside
    <i style:background="var(--touch)"></i>one touch</span
  >
  <span class="nw">— the brink &middot; now</span>
</div>
<div class="pgend" aria-hidden="true" style:--end="{legendTop + LEGEND_H}px"></div>
</div>

<style>
  /* A plain static wrapper: it carries the canary's lane colour as --c
     for everything below without becoming a containing block, so every
     block here still positions against the shell's own .scene. */
  .page {
    display: contents;
  }

  /* The sentence block, at the shell's own coordinates -- the same
     left rail and the same three sizes App.svelte uses for the cage, so
     moving between the two pages does not move the type. */
  .grp {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .grp b {
    color: var(--ink-2);
    font-weight: 600;
  }
  .grp :global(.r) {
    color: var(--alarm);
  }
  .grp :global(.c),
  .hero :global(.c) {
    color: var(--c);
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
  .hero :global(.ok) {
    color: var(--ok);
  }
  .hero :global(.r) {
    color: var(--alarm);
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
  .sub :global(.ip) {
    font: 12.5px var(--mono);
    color: var(--ink);
  }
  .sub :global(.client) {
    font: 12.5px var(--mono);
    color: var(--ink-2);
  }

  /* Below 1600 wide (ADR-0018) the sentence and the line share one grid
     cell, as App.svelte's do, and the lower half is a two-column flow:
     ledger, thread and scan on the left, THIS AGENT on the right. */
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
  .lower {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 380px;
    column-gap: 40px;
    align-items: start;
    margin-top: 30px;
  }
  .ledger,
  .thread-col,
  .scan-col {
    grid-column: 1;
    min-width: 0;
  }
  .ledger {
    grid-row: 1;
  }
  .thread-col {
    grid-row: 2;
    margin-top: 28px;
  }
  .scan-col {
    grid-row: 3;
    margin-top: 28px;
  }
  .facts-col {
    grid-column: 2;
    grid-row: 1 / span 3;
    min-width: 0;
  }
  .runs-h {
    margin-top: 16px;
  }
  .stages {
    display: flex;
    gap: 6px;
  }
  .stage {
    padding: 4px 10px;
    border-radius: 999px;
    font: 600 11px var(--mono);
    color: var(--ink-3);
    border: 1px solid var(--hair-2);
  }
  .stage.done {
    color: var(--ink);
    border-color: var(--ok);
  }
  .stage.current {
    color: var(--ink);
    border-color: var(--repeat);
    background: var(--raised);
  }
  .db-refresh {
    margin-top: 8px;
    font: 12px var(--sans);
    color: var(--alarm);
  }
  .runs {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .run-row {
    display: grid;
    grid-template-columns: 70px 140px 140px 70px 170px 1fr;
    column-gap: 12px;
    font: 11.5px var(--mono);
    color: var(--ink-2);
  }
  .run-row .verdict.ok {
    color: var(--ok);
  }
  .run-row .verdict.al {
    color: var(--alarm);
  }
  .run-row .verdict.wn {
    color: var(--repeat);
  }
  .col h3 {
    margin: 0 0 10px;
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .col h3 b {
    color: var(--ink-2);
    font-weight: 600;
  }
  .col h3 :global(.ok) {
    color: var(--ok);
  }
  .col h3 :global(.r) {
    color: var(--ink);
  }
  .none {
    font: italic 12px/1.5 var(--sans);
    color: var(--ink-3);
  }

  /* One card per service, outlined in the grade's colour: --ok answered,
     --ink did not answer, dashed --ink-3 untested. Untested is not a
     fault, so it never borrows the alarm colour. */
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
  }
  .svc {
    --b: var(--ok);
    width: 176px;
    padding: 10px 12px 9px;
    border: 1px solid var(--b);
    border-radius: 8px;
    background: var(--raised);
  }
  .svc .n {
    font: 700 12px var(--mono);
    color: var(--ink);
  }
  .svc .n small {
    color: var(--ink-3);
    font-weight: 500;
    margin-left: 6px;
  }
  .svc .r {
    margin-top: 4px;
    font: 11px var(--mono);
    color: var(--b);
  }
  .svc .g {
    margin-top: 6px;
    font: 600 9px var(--mono);
    letter-spacing: 0.14em;
    text-transform: uppercase;
    color: var(--ink-3);
  }
  .svc.no {
    --b: var(--ink);
    background: transparent;
  }
  .svc.no .r {
    font-weight: 700;
  }
  .svc.un {
    --b: var(--ink-3);
    border-style: dashed;
    background: transparent;
  }
  .svc.un .r {
    color: var(--ink-3);
  }
  .strip-note {
    margin-top: 10px;
    font: italic 12px/1.5 var(--sans);
    color: var(--ink-3);
  }
  .strip-note :global(b) {
    color: var(--ink-2);
    font-style: normal;
  }

  /* The thread: the band's own dots down the left, one line per state. */
  .thread {
    position: relative;
    padding-left: 26px;
  }
  .thread::before {
    content: '';
    position: absolute;
    left: 6px;
    top: 6px;
    bottom: 6px;
    width: 0;
    border-left: 1px solid var(--hair-2);
  }
  .ev {
    position: relative;
    margin: 0 0 9px;
    font: 12.5px/1.45 var(--sans);
    color: var(--ink-2);
  }
  .ev::before {
    content: '';
    position: absolute;
    left: -24px;
    top: 6px;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--void);
    border: 1.4px solid var(--ink-3);
  }
  .ev.ok::before {
    border-color: var(--ok);
    background: var(--ok);
  }
  .ev.fault::before {
    border-color: var(--ink);
    background: var(--ink);
  }
  .ev.live::before {
    border-color: var(--ink);
    background: var(--void);
    border-width: 2px;
  }
  .ev .t {
    font: 11px var(--mono);
    color: var(--ink-3);
    display: inline-block;
    width: 120px;
  }
  .ev b {
    color: var(--ink);
    font-weight: 600;
  }
  .ev :global(.live) {
    color: var(--ink);
    font-weight: 700;
  }
  .ev :global(.ip) {
    font: 11.5px var(--mono);
    color: var(--ink);
  }
  .more {
    color: var(--ink-3);
    font-style: italic;
    font-size: 12px;
  }

  .facts {
    display: grid;
    grid-template-columns: 110px 1fr;
    row-gap: 6px;
    column-gap: 12px;
    font: 11.5px var(--mono);
    color: var(--ink);
  }
  .facts span:nth-child(odd) {
    color: var(--ink-3);
  }
  .facts :global(.c) {
    color: var(--c);
  }
  /* Issue #54: the upgrade command spans both grid columns, under its
     own "run this" label above it. */
  .code-row {
    grid-column: 1 / -1;
    position: relative;
  }
  .code-row pre {
    margin: 0;
    padding: 10px 64px 10px 12px;
    background: var(--void);
    border: 1px solid var(--hair-2);
    border-radius: 6px;
    font: 11px/1.5 var(--mono);
    color: var(--ink);
    white-space: pre-wrap;
    word-break: break-all;
  }
  .code-row .copy {
    position: absolute;
    top: 8px;
    right: 8px;
    font: 600 10px var(--sans);
    color: var(--ink-2);
    background: var(--raised);
    border: 1px solid var(--hair-2);
    border-radius: 999px;
    padding: 3px 10px;
    cursor: pointer;
  }
  .code-row .copy:hover {
    color: var(--ink);
  }
  .acts {
    margin-top: 16px;
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .pill {
    font: 600 11px var(--sans);
    color: var(--accent);
    border: 1px solid var(--hair-2);
    border-radius: 999px;
    padding: 3px 12px;
    white-space: nowrap;
  }
  .pill.quiet {
    color: var(--ink-3);
  }
  button.pill {
    appearance: none;
    background: none;
    cursor: pointer;
  }
  button.pill:disabled {
    cursor: default;
  }
  /* Styled like App's .menu-error. */
  .act-error {
    margin: 8px 0 0;
    font: 11px var(--sans);
    color: var(--ink-3);
  }

  .pgend {
    display: none;
  }
  .legend {
    margin-top: 26px;
    font: 11px var(--sans);
    color: var(--ink-3);
    display: flex;
    gap: 22px;
    flex-wrap: wrap;
  }
  .legend i {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    vertical-align: -1px;
    margin-right: 5px;
  }
  .legend .ln {
    display: inline-block;
    width: 22px;
    height: 0;
    border-top: 1.5px solid var(--c);
    vertical-align: 3px;
    margin-right: 6px;
    opacity: 0.7;
  }
  .legend .gap {
    display: inline-block;
    width: 22px;
    height: 0;
    border-top: 1.5px dashed var(--ink-3);
    vertical-align: 3px;
    margin-right: 6px;
  }
  .legend .tick {
    display: inline-block;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    border: 1px solid var(--ink-3);
    vertical-align: -1px;
    margin-right: 6px;
  }
  .legend .nw {
    color: var(--now);
  }

  @media (min-width: 1600px) and (min-height: 1000px) {
    .pgend {
      display: block;
      height: calc(var(--end) - 60px);
    }
    .top,
    .head,
    .lower {
      display: contents;
    }
    .grp {
      position: absolute;
      left: 54px;
    }
    .hero {
      position: absolute;
      left: 54px;
      margin: 0;
    }
    .sub {
      position: absolute;
      left: 54px;
      width: 900px;
      max-width: none;
      margin: 0;
    }
    .col {
      position: absolute;
    }
    .ledger {
      left: 54px;
      width: 1000px;
    }
    .thread-col {
      left: 54px;
      width: 860px;
      margin: 0;
    }
    .facts-col {
      left: 1100px;
      width: 400px;
    }
    .scan-col {
      left: 54px;
      width: 1440px;
      margin: 0;
    }
    .legend {
      position: absolute;
      left: 54px;
      right: 80px;
      margin: 0;
    }
  }
</style>
