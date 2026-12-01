<script lang="ts">
  // #168 S4's raw-lines block (one mono line per hit: time, canary,
  // service, what -- newest first, with its italic count line), drawn in
  // place under a cage event row and under the visitors page's dossier
  // (#257). `top` places it on the cage's 1600x1000 canvas; without it
  // the block is in the flow, as the dossier draws it.
  import { formatClock, groupThousands } from './lib/sentence'
  import { rawModelFor, type RawLine } from './lib/rawLines'

  let { all, top, dossier = false }: { all: RawLine[]; top?: number; dossier?: boolean } = $props()

  let model = $derived(rawModelFor(all))
</script>

{#snippet line(l: RawLine)}<div class="l"><span>{formatClock(l.hit.at)}</span><span class="c-{l.from.replace(/^canary-/, '')}">{l.from}</span><span class="g">{l.hit.service}{l.port ? ` :${l.port}` : ''}</span><b>{l.hit.tried}</b></div>{/snippet}

<div class="raw" class:placed={top !== undefined} class:dossier style:--top={top === undefined ? undefined : `${top}px`}>
  {#each model.entries as e, n (n)}{#if 'block' in e}{#each e.block.lines as l, k (k)}{@render line(l)}{/each}<div class="fold25">and {groupThousands(e.block.more)} more like it, until {formatClock(e.block.until)}. Their payloads were not kept.</div>{:else}{@render line(e.line)}{/if}{/each}
  {#if model.earlier > 0}<div class="more">and {model.earlier} earlier in this range{#if model.earlierBursts > 0}, {model.earlierBursts} {model.earlierBursts === 1 ? 'burst' : 'bursts'} among them{/if}</div>{/if}
  {#if model.pure}<div class="more">{groupThousands(model.pure.hits)} hits · the first five of the burst, whole · what the canary logged, verbatim</div>
  {:else}<div class="more">{model.drawn} {model.drawn === 1 ? 'line' : 'lines'} · this address's hits in the chosen range, newest first · what the canary logged, verbatim</div>{/if}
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
  .raw .fold25 {
    padding: 3px 0 2px 24px;
    font: italic 12px/1.6 var(--sans);
    color: var(--ink-2);
  }
  .raw .fold25::before {
    content: '⋯';
    font-style: normal;
    color: var(--ink-3);
    margin-right: 10px;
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
