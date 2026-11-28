<script lang="ts">
  // #257 (ADR-0020): the visitors page, ported from round 20's direction AR
  // (docs/design/concepts/round-20/direction-ar-dossier.html, gen.py's
  // ar(), list_item() and dossier()). Two columns: every address in the
  // range, newest last-seen first, and the picked address's dossier. It
  // reports and acts on nothing (ADR-0020 decision 5): its only reads are
  // the older pages of the same /api/visitors list.
  //
  // Page one of the list, the canaries and the trace come from App's one
  // loader, so the poll and the event stream refresh this page in place;
  // the pick is kept by address across a refresh.
  import { onDestroy, tick } from 'svelte'
  import { fetchVisitors } from './lib/api'
  import type { Canary, Range, TraceResponse, Visitor } from './lib/types'
  import { computeEventRow } from './lib/sentence'
  import { rawLinesFor } from './lib/rawLines'
  import {
    canariesInLaneOrder,
    fullTime,
    groupLine,
    heroLine,
    hitSpan,
    KIND_CLS,
    KIND_COLOUR,
    KIND_WORD,
    lastSeenShort,
    listHeader,
    picture,
    pictureLabel,
  } from './lib/visitors'
  import RawLines from './RawLines.svelte'

  let {
    visitors,
    nextBefore,
    canaries,
    trace,
    range,
    rangeLabel,
    onlist,
  }: {
    visitors: Visitor[]
    nextBefore: string | null
    canaries: Canary[]
    trace: TraceResponse
    range: Range
    rangeLabel: string
    /** Every address loaded so far (page one and each "older" page), so
     *  App's footer counts what the hero and group line count. */
    onlist?: (list: Visitor[] | null) => void
  } = $props()

  // The pages after the first, appended by "older ▸". A new range starts
  // the list again.
  let older: Visitor[] = $state([])
  let olderNext: string | null | undefined = $state(undefined)
  let olderRange: Range | null = null
  let fetchingOlder = $state(false)
  $effect(() => {
    if (range !== olderRange) {
      olderRange = range
      older = []
      olderNext = undefined
    }
  })
  let list = $derived.by(() => {
    const seen = new Set(visitors.map((v) => v.source_ip))
    return [...visitors, ...older.filter((v) => !seen.has(v.source_ip) && (seen.add(v.source_ip), true))]
  })
  $effect(() => onlist?.(list))
  onDestroy(() => onlist?.(null))
  let cursor = $derived(olderNext === undefined ? nextBefore : olderNext)

  async function loadOlder() {
    if (!cursor || fetchingOlder) return
    const asked = range
    fetchingOlder = true
    try {
      const page = await fetchVisitors(asked, false, cursor)
      if (asked !== range) return
      older = [...older, ...page.visitors]
      olderNext = page.next_before
    } catch {
      // The pill stays; the next click asks again.
    } finally {
      fetchingOlder = false
    }
  }

  // Exactly one entry is picked while there is any: the one asked for,
  // or the first when that address is no longer listed.
  let pickIp: string | null = $state(null)
  let picked = $derived(list.find((v) => v.source_ip === pickIp) ?? list[0] ?? null)
  let buttons: HTMLButtonElement[] = $state([])
  async function pickAt(i: number) {
    const v = list[Math.max(0, Math.min(list.length - 1, i))]
    if (!v) return
    pickIp = v.source_ip
    await tick()
    buttons[list.indexOf(v)]?.focus()
  }
  function onKey(e: KeyboardEvent, i: number) {
    if (e.key === 'ArrowDown') (e.preventDefault(), void pickAt(i + 1))
    else if (e.key === 'ArrowUp') (e.preventDefault(), void pickAt(i - 1))
  }

  let rawOpenFor: string | null = $state(null)
  let rawOpen = $derived(picked !== null && rawOpenFor === picked.source_ip)

  let grp = $derived(groupLine(trace.now, rangeLabel, list.length))
  let hero = $derived(heroLine(list, range))
  let row = $derived(picked ? computeEventRow(picked, canaries, trace.now) : null)
  let pic = $derived(picked ? picture(picked, canaries, trace, range, rangeLabel) : null)
</script>

<div class="vpage">
  <div class="grp">{grp.lead}<b>{grp.count}</b>{grp.tail}</div>
  <div class="hero">
    {#each hero as seg, i (i)}{#if seg.bold}<b class={seg.cls}>{seg.text}</b>{:else}<span class={seg.cls}>{seg.text}</span>{/if}{/each}
  </div>
  <div class="sub">
    Every address that has touched a canary in the range, the most recently seen first: what it tried, which canaries, how
    often, and when it was first and last seen. The cage page's events are these same rows; <b>raw lines</b> opens what the
    canaries logged, verbatim. Nothing here blocks or clears: birdcage reports, mikroview acts.
  </div>

  {#if list.length === 0}
    <div class="quiet-line">The list is empty because the range is; change it above. Older than 90 days is kept, not shown.</div>
  {:else}
    <div class="two">
      <div class="list">
        <div class="lh">{listHeader(list.length)}</div>
        <div class="items" role="group" aria-label="addresses">
          {#each list as v, i (v.source_ip)}
            <button
              type="button"
              class="li {KIND_CLS[v.kind]}"
              class:sel={v === picked}
              aria-pressed={v === picked}
              bind:this={buttons[i]}
              onclick={() => (pickIp = v.source_ip)}
              onkeydown={(e) => onKey(e, i)}
            >
              <span class="ip">{v.source_ip}</span>
              <span class="kind">{KIND_WORD[v.kind]}</span>
              <span class="meta">{#if v.still_arriving}<b class="live">still arriving</b>{:else}{lastSeenShort(v.last_at, trace.now)}{/if}</span>
              <span class="meta"
                ><b>{v.hits}</b> hits · {#each canariesInLaneOrder(v, canaries) as c (c.id)}<span class="cn"><i style:background={c.lane ? `var(--${c.lane})` : 'var(--ink-3)'}></i>{c.hits}</span>{/each}</span
              >
              {#if v === picked}<span class="mk" aria-hidden="true">▸</span>{/if}
            </button>
          {/each}
        </div>
        {#if cursor}
          <button type="button" class="opill" disabled={fetchingOlder} onclick={loadOlder}>older ▸</button>
        {/if}
      </div>

      {#if picked && row && pic}
        <div class="dossier">
          <h2>
            {picked.source_ip}
            <span class="kind" style:color={KIND_COLOUR[picked.kind]}>{KIND_WORD[picked.kind]}</span
            >{#if picked.still_arriving}<span class="live">still arriving</span>{/if}
          </h2>
          <div class="say">
            {#each row.who as seg, j (j)}{#if seg.bold}<b>{seg.text}</b>{:else if seg.cls}<span class={seg.cls} title={seg.title}>{seg.text}</span>{:else}{seg.text}{/if}{/each}
          </div>
          <div class="lanes" role="img" aria-label={pictureLabel(picked, trace.now)}>
            <svg class="when" width={pic.width} height={pic.height} viewBox={pic.viewBox} aria-hidden="true">
              {#if pic.enrol}
                <defs
                  ><pattern id="vhatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"
                    ><line x1="0" y1="0" x2="0" y2="6" stroke="var(--ink-3)" stroke-width="1" /></pattern
                  ></defs
                >
                <rect x="0" y="0" width={pic.enrol.x} height={pic.height - 14} fill="url(#vhatch)" opacity=".5" />
                <line x1={pic.enrol.x} y1="0" x2={pic.enrol.x} y2={pic.height - 14} stroke="var(--ink-3)" stroke-dasharray="2 3" />
              {/if}
              {#each pic.weeks as wx (wx)}<line x1={wx} y1="0" x2={wx} y2={pic.height - 14} stroke="var(--hair)" />{/each}
              {#each pic.lanes as l (l.id)}
                <line x1="0" y1={l.y} x2={pic.width - 110} y2={l.y} stroke="var(--{l.lane})" stroke-width="1" opacity=".35" />
                <text x="-10" y={l.y + 3} class="bandlab" fill="var(--{l.lane})" text-anchor="end">{l.id}</text>
              {/each}
              <line x1={pic.width - 110} y1="0" x2={pic.width - 110} y2={pic.height - 14} class="brink" />
              {#each pic.ticks as t, k (k)}<rect x={t.x} y={t.y} width="1.6" height="14" fill={pic.colour} opacity=".95" />{/each}
              <text x="0" y={pic.height - 1} class="ax">{pic.axisLeft}</text>
              {#if pic.enrol}<text x={pic.enrol.x} y={pic.height - 1} class="ax" text-anchor="middle">{pic.enrol.label}</text>{/if}
              <text x={pic.width - 110} y={pic.height - 1} class="ax now" text-anchor="end">{pic.axisRight}</text>
            </svg>
          </div>
          <div class="facts">
            <span class="k">first seen</span>
            <span class="v m">{fullTime(picked.first_at, trace.now)}</span>
            <span class="k">last seen</span>
            <span class="v m">{fullTime(picked.last_at, trace.now)}</span>
            <span class="k">hits</span>
            <span class="v"><b>{picked.hits}</b> <small>over {hitSpan(picked)}</small></span>
            <span class="k">services</span>
            <span class="v m">{picked.services.join(' · ')}</span>
            <span class="k">canaries</span>
            <span class="v wide"
              >{#each canariesInLaneOrder(picked, canaries) as c (c.id)}<span class="cn"
                  ><i style:background={c.lane ? `var(--${c.lane})` : 'var(--ink-3)'}></i>{c.id} × {c.hits}</span
                >{/each}</span
            >
            {#if picked.poisoner}
              <span class="k">answered as</span>
              <span class="v m wide">{[picked.poisoner.name, picked.poisoner.protocol, picked.poisoner.mac].filter((s) => s).join(' · ')}</span>
            {/if}
            <span class="k">what it tried</span>
            <span class="v m wide">{picked.tried.join(' · ')}</span>
            {#if picked.latest_client}
              <span class="k">said it was</span>
              <span class="v m wide">{picked.latest_client}</span>
            {/if}
          </div>
          <div class="acts">
            <button
              type="button"
              class="pill"
              class:open={rawOpen}
              aria-expanded={rawOpen}
              onclick={() => (rawOpenFor = rawOpen ? null : picked!.source_ip)}>raw lines {rawOpen ? '▾' : '▸'}</button
            >
          </div>
          {#if rawOpen}<RawLines all={rawLinesFor(trace, canaries, picked.source_ip)} dossier />{/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .vpage {
    padding-top: 10px;
  }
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
  .hero {
    margin-top: 10px;
    font: 500 26px/1.2 var(--sans);
    color: var(--ink);
    letter-spacing: -0.01em;
  }
  .hero b {
    font-weight: 700;
  }
  .hero .r {
    color: var(--alarm);
  }
  .hero .ok {
    color: var(--ok);
  }
  .sub {
    margin-top: 8px;
    max-width: 900px;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .sub b {
    color: var(--ink);
    font-weight: 600;
  }
  .quiet-line {
    margin-top: 28px;
    font: italic 13px/1.5 var(--sans);
    color: var(--ink-3);
  }

  /* AR · one address at a time: the list, then the dossier beside it. */
  .two {
    display: grid;
    grid-template-columns: 440px 1fr;
    column-gap: 48px;
    margin-top: 24px;
    align-items: start;
  }
  .lh {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
    padding: 0 0 8px;
    border-bottom: 1px solid var(--hair-2);
  }
  .li {
    appearance: none;
    position: relative;
    display: grid;
    grid-template-columns: 150px 1fr;
    column-gap: 12px;
    row-gap: 3px;
    align-items: baseline;
    width: calc(100% + 14px);
    padding: 11px 14px 11px 16px;
    margin: 0 0 0 -14px;
    background: none;
    border: none;
    border-bottom: 1px solid var(--hair);
    text-align: left;
    font: inherit;
    color: inherit;
    cursor: pointer;
  }
  .li::before {
    content: '';
    position: absolute;
    left: 0;
    top: 10px;
    bottom: 10px;
    width: 3px;
    border-radius: 2px;
    background: var(--k);
  }
  .li.sel {
    background: var(--raised);
    border-radius: 0 8px 8px 0;
    border-bottom-color: transparent;
  }
  .li .mk {
    position: absolute;
    right: 12px;
    top: 50%;
    transform: translateY(-50%);
    color: var(--accent);
    font: 12px var(--mono);
  }
  .li:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  .k-sw {
    --k: var(--sweep);
  }
  .k-rp {
    --k: var(--repeat);
  }
  .k-in {
    --k: var(--inside);
  }
  .k-tc {
    --k: var(--touch);
  }
  .li .ip {
    font: 12.5px var(--mono);
    color: var(--ink);
  }
  .li .kind {
    font: 700 10.5px var(--mono);
    letter-spacing: 0.06em;
    color: var(--k);
  }
  .li .meta {
    font: 10.5px var(--mono);
    color: var(--ink-3);
  }
  .li .meta b {
    color: var(--ink-2);
    font-weight: 500;
  }
  .li .meta b.live {
    color: var(--alarm);
  }
  .cn {
    font: 10.5px var(--mono);
    color: var(--ink-2);
    margin-right: 9px;
    white-space: nowrap;
  }
  .cn i {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    margin-right: 3px;
    vertical-align: 0;
  }
  .opill,
  .pill {
    appearance: none;
    background: none;
    font: 600 11px var(--sans);
    color: var(--accent);
    border: 1px solid var(--hair-2);
    border-radius: 999px;
    padding: 3px 12px;
    white-space: nowrap;
    cursor: pointer;
  }
  .opill {
    margin-top: 12px;
  }
  .pill.open {
    color: var(--ink);
    background: var(--raised);
  }

  .dossier {
    padding-top: 2px;
    min-width: 0;
  }
  .dossier h2 {
    margin: 0;
    font: 500 24px var(--mono);
    color: var(--ink);
    letter-spacing: -0.01em;
  }
  .dossier h2 .kind {
    font: 700 11px var(--mono);
    letter-spacing: 0.06em;
    vertical-align: 4px;
  }
  .dossier h2 .live {
    font: 600 11px var(--sans);
    color: var(--alarm);
    margin-left: 10px;
    vertical-align: 4px;
  }
  .say {
    margin-top: 8px;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
    max-width: 760px;
  }
  .say b {
    color: var(--ink);
    font-weight: 600;
  }
  .say :global(.ip),
  .say :global(.client) {
    font: 12.5px var(--mono);
    color: var(--ink);
  }
  .lanes {
    margin: 22px 0 6px;
  }
  .when {
    display: block;
    overflow: visible;
    max-width: 100%;
    height: auto;
  }
  .when .bandlab {
    font: 600 9.5px var(--mono);
  }
  .when .ax {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.12em;
    fill: var(--ink-3);
    text-transform: uppercase;
  }
  .when .ax.now {
    fill: var(--now);
    letter-spacing: 0.06em;
  }
  .when .brink {
    stroke: var(--now);
    stroke-width: 1.6;
  }
  .facts {
    display: grid;
    grid-template-columns: 110px 1fr 110px 1fr;
    column-gap: 14px;
    row-gap: 9px;
    margin-top: 18px;
    max-width: 820px;
    font: 12.5px var(--sans);
    color: var(--ink-2);
  }
  .facts .k {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.14em;
    color: var(--ink-3);
    text-transform: uppercase;
    padding-top: 3px;
  }
  .facts .v {
    color: var(--ink);
  }
  .facts .v.m {
    font: 12px var(--mono);
  }
  .facts .v small {
    color: var(--ink-3);
    font: 11px var(--sans);
  }
  .facts .wide {
    grid-column: 2 / 5;
  }
  .acts {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-top: 16px;
  }

  /* Under 1100 wide the dossier moves below the list (ADR-0018 reflow). */
  @media (max-width: 1099px) {
    .two {
      grid-template-columns: 1fr;
    }
    .dossier {
      margin-top: 32px;
    }
  }
</style>
