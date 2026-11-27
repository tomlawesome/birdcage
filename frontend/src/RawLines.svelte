<script lang="ts">
  // #168 S4's raw-lines block (one mono line per hit: time, canary,
  // service, what -- newest first, with its italic count line), drawn in
  // place under a cage event row and under the visitors page's dossier
  // (#257). `top` places it on the cage's 1600x1000 canvas; without it
  // the block is in the flow, as the dossier draws it.
  import { formatClock } from './lib/sentence'
  import type { RawLine } from './lib/rawLines'

  let { all, top, dossier = false }: { all: RawLine[]; top?: number; dossier?: boolean } = $props()

  // At most this many of an address's newest hits are drawn; the rest are
  // counted in one "and N earlier in this range" line.
  const RAW_MAX = 20
  let lines = $derived(all.slice(0, RAW_MAX))
</script>

<div class="raw" class:placed={top !== undefined} class:dossier style:--top={top === undefined ? undefined : `${top}px`}>
  {#each lines as l, n (n)}<div class="l"><span>{formatClock(l.hit.at)}</span><span class="c-{l.from.replace(/^canary-/, '')}">{l.from}</span><span class="g">{l.hit.service}{l.port ? ` :${l.port}` : ''}</span><b>{l.hit.tried}</b></div>{/each}
  {#if all.length > RAW_MAX}<div class="more">and {all.length - RAW_MAX} earlier in this range</div>{/if}
  <div class="more">{lines.length} {lines.length === 1 ? 'line' : 'lines'} · this address's hits in the chosen range, newest first · what the canary logged, verbatim</div>
</div>

<style>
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
  /* Round 20 AR: under the dossier the block starts at its left edge,
     with a hairline above, and the time column is wider. */
  .raw.dossier {
    padding-left: 0;
    margin-top: 8px;
    border-top: 1px solid var(--hair);
  }
  .raw.dossier .l {
    grid-template-columns: 150px 110px 90px 1fr;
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

  @media (min-width: 1600px) and (min-height: 1000px) {
    .raw.placed {
      position: absolute;
      top: var(--top);
      left: 54px;
      right: 80px;
    }
  }
</style>
