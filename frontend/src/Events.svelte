<script lang="ts">
  // Issue #38: the events list beneath the tiles (ADR-0004 rule 5) --
  // one row per visitor from /api/visitors, newest first; a silent
  // canary (from /api/canaries) adds a DROPPED OUT row; a quiet day
  // (no visitors, nothing silent) shows one italic line instead. The
  // legend line lives here too -- static copy, ported from gen.py's
  // LEGEND constant, not derived from any response.
  //
  // Takes canaries, visitors and trace as props from App.svelte's one
  // loader (issue #39); no fetching here. "now" comes from trace.now,
  // never the browser clock or a visitor's own last_at.
  import type { Canary, Range, TraceHit, TraceResponse, Visitor } from './lib/types'
  import { buildEventRows, computeEventsHeading, formatClock, portForService, QUIET_LINE, type EventRow } from './lib/sentence'
  import { isSilent } from './lib/sentence/eventRow'

  import { MAINTENANCE_END_LABEL, MAINTENANCE_SET_LABEL, sendAdminWrite, writeErrorText, type AdminWrite } from './lib/adminWrite'

  // #227: `role` gates the maintenance pill (admin only); `onchanged` is
  // App's refetch, called after a 2xx write.
  let {
    canaries,
    visitors,
    trace,
    range,
    role,
    onchanged,
  }: { canaries: Canary[]; visitors: Visitor[]; trace: TraceResponse; range: Range; role?: string; onchanged?: () => void } = $props()

  let canaryById = $derived(new Map(canaries.map((c) => [c.id, c])))
  let actError: { key: string; text: string } | null = $state(null)
  let busy: string[] = $state([])
  async function maintain(key: string, c: Canary) {
    if (busy.includes(c.id)) return
    busy = [...busy, c.id]
    const kind: AdminWrite = c.maintenance_until ? 'maintenance-end' : 'maintenance-set'
    actError = null
    try {
      await sendAdminWrite(kind, c.id)
    } catch (err) {
      actError = { key, text: writeErrorText(kind, err) }
      return
    } finally {
      busy = busy.filter((x) => x !== c.id)
    }
    onchanged?.()
  }

  // #168 S4: "raw lines" opens the row's hits in place, newest first --
  // the trace hits whose visitor is the row's address; "from" is the canary.
  let open: string[] = $state([])
  function toggleRaw(key: string) {
    open = open.includes(key) ? open.filter((k) => k !== key) : [...open, key]
  }
  // At most this many of an address's newest hits are drawn; the rest are
  // counted in one "and N earlier in this range" line.
  const RAW_MAX = 20
  const RAW_LINE_H = 19
  const RAW_PAD = 20
  function ipOf(key: string): string | undefined {
    return visitors.find((v) => `${v.source_ip}-${v.kind}-${v.last_at}` === key)?.source_ip
  }
  function rawLinesOf(key: string): { hit: TraceHit; from: string; port: string | null }[] {
    const ip = ipOf(key)
    if (!ip) return []
    return trace.canaries
      .flatMap((tc) => tc.hits.filter((h) => h.visitor === ip).map((hit) => ({ hit, from: tc.id, port: portForService(canaryById.get(tc.id)?.ports ?? '', hit.service) })))
      .sort((a, b) => (a.hit.at < b.hit.at ? 1 : a.hit.at > b.hit.at ? -1 : 0))
  }
  // A row's top is ROW_H per row above it plus the height of every open
  // raw-lines block above it.
  function rawHeight(key: string): number {
    if (!open.includes(key)) return 0
    const n = rawLinesOf(key).length
    // padding + border, the lines, and each .more line (its 4px margin too)
    const more = n > RAW_MAX ? 2 : 1
    return RAW_PAD + 1 + Math.min(n, RAW_MAX) * RAW_LINE_H + more * (RAW_LINE_H + 4)
  }
  let offsets = $derived.by(() => {
    let acc = 0
    return rows.map((r) => {
      const o = acc
      acc += rawHeight(r.key)
      return o
    })
  })

  // Nothing enrolled: the section says so (round-19 ap-empty) rather than
  // calling a flat trace the cage working.
  const EMPTY_QUIET =
    "Nothing yet. The cage has heard no heartbeat and no visitor; the first event here will be a canary's first heartbeat."
  let noneEnrolled = $derived(canaries.length === 0)
  let heading = $derived(noneEnrolled ? { segments: [{ text: 'events · none yet' }], showQuietLine: true } : computeEventsHeading(canaries, visitors, range))
  // Same test as buildEventRows uses, so the heading and rows move down
  // for a dropped-out canary whatever state won its headline status.
  let silentCanaries = $derived(canaries.filter(isSilent))
  let now = $derived(trace.now)
  // The merge-and-sort decision itself lives in lib/sentence/eventRow.ts's
  // buildEventRows (#74) -- testable without rendering this component.
  let rows: EventRow[] = $derived(buildEventRows(canaries, visitors, now))

  // Issue #56 inserted the state history section between the tiles and
  // here, so this moved down from 604 to clear it: the history section
  // starts at y=560 (History.svelte's TOP) and, for the small fleets
  // the fixtures use (up to a tile row's worth of canaries), ran to
  // about y=665 -- the same ~27px gap the tiles already leave above
  // this heading, carried past the new section instead of into it.
  //
  // Issue #56 follow-up: a row's summary can now wrap onto a second
  // line (History.svelte's .sum), so a fleet with a lot to say grows
  // taller than that. The 'history' dev fixture (?scene=history) is the
  // tallest case there is to measure against -- three rows, two of them
  // two lines -- and it runs to about y=695; this moved down again
  // (718 -> 749) to keep the same ~27px gap below that.
  const ROWS_TOP = 749
  const ROW_H = 70
  let silentOnly = $derived(visitors.length === 0 && silentCanaries.length > 0)
  let headingTop = $derived(noneEnrolled ? 736 : silentOnly ? ROWS_TOP + 10 : ROWS_TOP - 26)
  let rowsTop = $derived(silentOnly ? ROWS_TOP + 36 : ROWS_TOP)
  // At the canvas size the legend sits at its drawn place (1057) unless the
  // rows and any open raw-lines blocks reach past it; then it follows them.
  // `end` is where the in-flow spacer stops, so the footer comes after it.
  const LEGEND_H = 40
  let legendTop = $derived.by(() => {
    if (noneEnrolled) return 912
    const bottom = heading.showQuietLine ? ROWS_TOP + 30 : rowsTop + rows.length * ROW_H + rows.reduce((a, r) => a + rawHeight(r.key), 0)
    return Math.max(1057, bottom + 28)
  })
</script>

<div class="grp" style:top="{headingTop}px">
  {#each heading.segments as seg, i (i)}{#if seg.bold}<b>{seg.text}</b>{:else}{seg.text}{/if}{/each}
</div>

{#if heading.showQuietLine}
  <div class="quiet-line" style:top="{noneEnrolled ? 760 : ROWS_TOP - 2}px">{noneEnrolled ? EMPTY_QUIET : QUIET_LINE}</div>
{:else}
  {#each rows as row, i (row.key)}
    <div class="row {row.cls}" style:--top="{rowsTop + i * ROW_H + offsets[i]}px">
      <div class="t">{row.time.primary}<small>{row.time.small}</small></div>
      <div class="kind">{row.kind.symbol} {row.kind.label}<small>{row.kind.small}</small></div>
      <div class="who">
        {#each row.who as seg, j (j)}{#if seg.bold}<b>{seg.text}</b>{:else if seg.cls}<span class={seg.cls} title={seg.title}>{seg.text}</span>{:else}{seg.text}{/if}{/each}
      </div>
      {#if row.actions.length > 0 || ipOf(row.key)}
        <div class="acts">
          {#each row.actions as a, k (k)}{#if a.href}<a class="pill" class:quiet={a.quiet} href={a.href}>{a.label}</a>{:else}<span class="pill" class:quiet={a.quiet}>{a.label}</span>{/if}{/each}{#if ipOf(row.key)}<button type="button" class="pill" class:open={open.includes(row.key)} aria-expanded={open.includes(row.key)} onclick={() => toggleRaw(row.key)}>raw lines {open.includes(row.key) ? '▾' : '▸'}</button>{/if}{#if role === 'admin' && row.key.startsWith('dropped-') && canaryById.get(row.key.slice(8))}{@const c = canaryById.get(row.key.slice(8))!}<button type="button" class="pill" class:quiet={!c.maintenance_until} disabled={busy.includes(c.id)} onclick={() => maintain(row.key, c)}>{c.maintenance_until ? MAINTENANCE_END_LABEL : MAINTENANCE_SET_LABEL}</button>{/if}
          {#if actError && actError.key === row.key}<p class="act-error" role="alert">{actError.text}</p>{/if}
        </div>
      {/if}
    </div>
    {#if open.includes(row.key)}
      {@const all = rawLinesOf(row.key)}
      {@const lines = all.slice(0, RAW_MAX)}
      <div class="raw" style:--top="{rowsTop + (i + 1) * ROW_H + offsets[i]}px">
        {#each lines as l, n (n)}<div class="l"><span>{formatClock(l.hit.at)}</span><span class="c-{l.from.replace(/^canary-/, '')}">{l.from}</span><span class="g">{l.hit.service}{l.port ? ` :${l.port}` : ''}</span><b>{l.hit.tried}</b></div>{/each}
        {#if all.length > RAW_MAX}<div class="more">and {all.length - RAW_MAX} earlier in this range</div>{/if}
        <div class="more">{lines.length} {lines.length === 1 ? 'line' : 'lines'} · this address's hits in the chosen range, newest first · what the canary logged, verbatim</div>
      </div>
    {/if}
  {/each}
{/if}

<div class="legend" style:top="{legendTop}px">
  <span><span class="ln"></span>a line is an agent's heartbeat, unbroken</span>
  <span><span class="gap"></span>a drop is silence</span>
  <span
    >a rise is a visitor, its words at the top, by kind: <i style:background="var(--sweep)"></i>sweep <i
      style:background="var(--repeat)"
    ></i>repeat <i style:background="var(--inside)"></i>from inside <i style:background="var(--touch)"></i>one touch</span
  >
  <span>dim marks are single heartbeats where the axis is stretched</span>
  <span class="nw">&mdash; the brink &middot; now</span>
</div>
<div class="evend" aria-hidden="true" style:--end="{legendTop + LEGEND_H}px"></div>

<style>
  .grp {
    margin-top: 26px;
    margin-bottom: 8px;
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .grp :global(b) {
    color: var(--ink-2);
    font-weight: 600;
  }
  .quiet-line {
    font: italic 13px/1.5 var(--sans);
    color: var(--ink-3);
  }
  .row {
    position: relative;
    margin-left: -14px;
    min-height: 70px;
    display: grid;
    grid-template-columns: 92px 132px 1fr auto;
    column-gap: 16px;
    align-items: center;
    padding-left: 14px;
    border-bottom: 1px solid var(--hair);
  }
  .row::before {
    content: '';
    position: absolute;
    left: 0;
    top: 10px;
    bottom: 10px;
    width: 3px;
    border-radius: 2px;
    background: var(--k);
  }
  .row.k-sw {
    --k: var(--sweep);
  }
  .row.k-rp {
    --k: var(--repeat);
  }
  .row.k-in {
    --k: var(--inside);
  }
  .row.k-tc {
    --k: var(--touch);
  }
  .row.k-off {
    --k: var(--ink-2);
  }
  .row .t {
    font: 11px var(--mono);
    color: var(--ink);
  }
  .row .t small {
    display: block;
    font: 10px var(--mono);
    color: var(--ink-3);
  }
  .row .kind {
    font: 700 11px var(--mono);
    letter-spacing: 0.06em;
    color: var(--k);
    white-space: nowrap;
  }
  .row .kind small {
    display: block;
    font: 10px var(--mono);
    color: var(--ink-3);
    letter-spacing: 0;
    margin-top: 3px;
    font-weight: 500;
  }
  .row .who {
    font: 12.5px var(--sans);
    color: var(--ink-2);
    line-height: 1.45;
    /* A client string (#143) can run long enough to push a row's layout
       around the way triedFor's credentials never do; clamp at three
       lines and stop there, same reasoning as History.svelte's .sum --
       the title attribute on .client carries the full value past the
       clamp. */
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
  }
  .row .who :global(.ip) {
    font: 12.5px var(--mono);
    color: var(--ink);
  }
  .row .who :global(.client) {
    font: 12.5px var(--mono);
    color: var(--ink-2);
  }
  .row .who :global(b) {
    color: var(--ink);
    font-weight: 600;
  }
  .row .acts {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .pill {
    text-decoration: none;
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
  .act-error {
    flex-basis: 100%;
    margin: 0;
    font: 11px var(--sans);
    color: var(--ink-3);
  }
  .raw {
    box-sizing: border-box;
    padding: 10px 0 10px 146px;
    border-bottom: 1px solid var(--hair);
    font: 11px/1.7 var(--mono);
    color: var(--ink-2);
  }
  .raw .l {
    display: grid;
    grid-template-columns: 92px 110px 90px 1fr;
    column-gap: 16px;
  }
  .raw .l b {
    color: var(--ink);
    font-weight: 600;
  }
  .raw .l .g {
    color: var(--ink-3);
  }
  .raw .l .c-lan {
    color: var(--lan);
  }
  .raw .l .c-srv {
    color: var(--srv);
  }
  .raw .l .c-iot {
    color: var(--iot);
  }
  .raw .l .c-guest {
    color: var(--guest);
  }
  .raw .more {
    color: var(--ink-3);
    font-style: italic;
    font-family: var(--sans);
    margin-top: 4px;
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
    border-top: 1.5px solid var(--lan);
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
  .legend .nw {
    color: var(--now);
  }

  /* Only the canvas needs it: its blocks are absolute, so this in-flow
     spacer is what lets the page (and the footer after it) reach them. */
  .evend {
    display: none;
  }

  @media (min-width: 1600px) and (min-height: 1000px) {
    .evend {
      display: block;
      height: calc(var(--end) - 60px);
    }
    .grp {
      position: absolute;
      left: 54px;
      margin: 0;
    }
    .quiet-line {
      position: absolute;
      left: 54px;
    }
    .row {
      position: absolute;
      top: var(--top);
      left: 40px;
      right: 80px;
      height: 70px;
      min-height: 0;
      margin-left: 0;
    }
    .raw {
      position: absolute;
      top: var(--top);
      left: 54px;
      right: 80px;
    }
    .legend {
      position: absolute;
      left: 54px;
      right: 80px;
      margin: 0;
    }
  }
</style>
