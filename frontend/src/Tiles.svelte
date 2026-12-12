<script lang="ts">
  // Issue #38: the canary tiles beneath the band (ADR-0004 rule 4). One
  // tile per canary, in lane order, box outline in the lane colour,
  // dashed --ink-3 with no fill when silent.
  //
  // Takes canaries (name, ports, status, the hits count) and trace (the
  // per-hit detail a status sentence like "swept 21:55" needs, plus the
  // server's "now" and last_hit -- Canary alone carries neither) as
  // props from App.svelte's one loader (issue #39); no fetching here.
  import type { Canary, Range, TraceResponse } from './lib/types'
  import { computeTileStatus, type TileHit } from './lib/sentence'
  import { canaryHref } from './lib/route'
  import { MAINTENANCE_END_LABEL, MAINTENANCE_SET_LABEL, sendAdminWrite, writeErrorText, type AdminWrite } from './lib/adminWrite'

  // #227: `role` gates the maintenance pill (admin only); `onchanged` is
  // App's refetch, called after a 2xx write.
  let {
    canaries,
    trace,
    range,
    role,
    onchanged,
  }: { canaries: Canary[]; trace: TraceResponse; range: Range; role?: string; onchanged?: () => void } = $props()

  let actError: { id: string; text: string } | null = $state(null)
  let busy: string[] = $state([])
  async function maintain(c: Canary) {
    if (busy.includes(c.id)) return
    busy = [...busy, c.id]
    const kind: AdminWrite = c.maintenance_until ? 'maintenance-end' : 'maintenance-set'
    actError = null
    try {
      await sendAdminWrite(kind, c.id)
    } catch (err) {
      actError = { id: c.id, text: writeErrorText(kind, err) }
      return
    } finally {
      busy = busy.filter((x) => x !== c.id)
    }
    onchanged?.()
  }

  const LANE_ORDER = ['lan', 'srv', 'iot', 'guest'] as const
  const RANGE_LABELS: Record<Range, string> = { '15m': '15 m', '1h': '1 h', '24h': '24 h', '14d': '14 d', '90d': '90 d' }

  let sortedCanaries: Canary[] = $derived(
    [...canaries].sort((a, b) => LANE_ORDER.indexOf(a.lane) - LANE_ORDER.indexOf(b.lane)),
  )
  let hitsById: Map<string, TileHit[]> = $derived(new Map(trace.canaries.map((tc) => [tc.id, tc.hits])))
</script>

<div class="tiles">
  {#each sortedCanaries as c (c.id)}
    {@const status = computeTileStatus(
      {
        status: c.status,
        last_heartbeat_at: c.last_heartbeat_at,
        silent_for_s: c.silent_for_s,
        ports: c.ports,
        hits: hitsById.get(c.id) ?? [],
        not_delivering: c.not_delivering,
        event_id_collisions: c.event_id_collisions,
        throttled_for_s: c.throttled_for_s,
        rotation_stalled: c.rotation_stalled,
        rotation_stalled_for_s: c.rotation_stalled_for_s,
        rotation_stalled_escalated: c.rotation_stalled_escalated,
        token_conflict_for_s: c.token_conflict_for_s,
        renewal_stalled: c.renewal_stalled,
        renewal_stalled_for_s: c.renewal_stalled_for_s,
        renewal_stalled_escalated: c.renewal_stalled_escalated,
        certificate_expired: c.certificate_expired,
        credential_conflict: c.credential_conflict,
        agent_version: c.agent_version,
        birdcage_version: c.birdcage_version,
        upgrade_window_until: c.upgrade_window_until,
        last_self_test_at: c.last_self_test_at,
        last_self_test_passed: c.last_self_test_passed,
        self_test_failed_services: c.self_test_failed_services,
        maintenance_until: c.maintenance_until,
      },
      trace.now,
      trace.last_hit,
    )}
    {@const critical =
      c.status === 'token_conflict' ||
      c.status === 'credential_conflict' ||
      c.status === 'not_delivering' ||
      c.status === 'opencanary_down' ||
      c.status === 'hits_merged' ||
      c.status === 'self_test_failed' ||
      c.status === 'throttled'}
    <div
      class="tile k-{c.lane}"
      class:silent={c.status === 'silent'}
      class:critical={critical && status.maintenance === undefined}
      class:conflict={c.status === 'token_conflict' || c.status === 'credential_conflict'}
      class:degraded={c.status === 'rotation_stalled' ||
        c.status === 'renewal_stalled' ||
        c.status === 'upgrade_in_progress' ||
        c.status === 'agent_out_of_date' ||
        c.status === 'db_stale' ||
        (status.maintenance !== undefined && !critical)}
      class:pending={c.status === 'pending'}
      class:maint={status.maintenance !== undefined}
    >
      <!-- The tile is the way into the canary's own page (issue #118).
           The name is the link, so the whole fleet is navigable without
           a tile having to grow a button. -->
      <div class="n"><a href={canaryHref(c.id)}>{c.name}</a><small>on {c.lane}</small></div>
      <div class="st">
        {#each status.lines as line, i (i)}
          {#if i > 0}<br />{/if}
          {#if i === 0 && status.maintenance}<span class="wn">◌ maintenance until {status.maintenance} · <span class="rest">{#each line as seg, j (j)}{#if seg.cls}<span class={seg.cls}>{seg.text}</span>{:else}{seg.text}{/if}{/each}</span></span>{:else}
            {#each line as seg, j (j)}{#if seg.cls}<span class={seg.cls}>{seg.text}</span>{:else}{seg.text}{/if}{/each}
          {/if}
        {/each}
      </div>
      <div class="pt">{c.ports}</div>
      <div class="big">{c.hits}<small>hits &middot; {RANGE_LABELS[range]}</small></div>
      {#if c.status === 'silent'}
        <div class="acts">
          <a class="pill" href={canaryHref(c.id)}>open {c.name} &#9656;</a>
          {#if role === 'admin'}
            <button type="button" class="pill" class:quiet={!c.maintenance_until} disabled={busy.includes(c.id)} onclick={() => maintain(c)}>
              {c.maintenance_until ? MAINTENANCE_END_LABEL : MAINTENANCE_SET_LABEL}
            </button>
          {/if}
        </div>
        {#if actError && actError.id === c.id}<p class="act-error" role="alert">{actError.text}</p>{/if}
      {/if}
    </div>
  {/each}
</div>

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 18px;
    margin-top: 14px;
  }
  .tile {
    --c: var(--ink-2);
    position: relative;
    padding: 14px 16px 12px;
    background: var(--raised);
    border: 1px solid var(--c);
    border-radius: 8px;
  }
  .tile.silent {
    border-color: var(--ink-3);
    border-style: dashed;
    background: transparent;
  }
  /* issue #45's three visible tiers, loudest last (owner, 2026-09-17:
     the conflict tile must be "unmistakably the loudest thing on the
     page"). Critical states carry the alarm colour on the outline;
     degraded sits below them in the warning colour, muted toward the
     tile ground so its hairline cannot be mistaken for an alarm at a
     glance -- the bold --repeat status line still names it up close;
     conflict alone gets the backdrop and the glow below. */
  .tile.critical {
    border-color: var(--alarm);
  }
  /* issue #45, owner 2026-09-17: token conflict does not clear on its
     own -- "the whole tile should be outlined red with a red backdrop
     until the problem is fixed", louder than the other critical states
     above (border only), matching that it is the one state meaning
     "look at the box now". The backdrop is --alarm mixed at 18% into
     --raised, the strongest mix that keeps the bold .al status text at
     the 4.5:1 floor on it (4.73:1 measured; 22% drops it to 4.44). At
     18%, body text (--ink) is 12.66:1, --ink-2 5.89:1 and the iot lane
     name 4.78:1 -- all over AA. The 2px outline and the glow, not a
     stronger fill, are what carry it across the room. */
  .tile.conflict {
    border-width: 2px;
    border-color: var(--alarm);
    background: color-mix(in srgb, var(--alarm) 18%, var(--raised));
    box-shadow: 0 0 26px color-mix(in srgb, var(--alarm) 35%, transparent);
  }
  /* issue #47 steps 7-9: pending shares degraded's muted outline rather
     than inventing a new hue -- #45 places it as its own third category
     (not a fault, not health), and the tile's own status line already
     tells "pending" apart from "rotation stalled" up close, the same way
     the three critical states share one outline and differ only in their
     own text. */
  .tile.degraded,
  .tile.pending {
    border-color: color-mix(in srgb, var(--repeat) 55%, var(--raised));
  }
  .tile.k-lan {
    --c: var(--lan);
  }
  .tile.k-srv {
    --c: var(--srv);
  }
  .tile.k-iot {
    --c: var(--iot);
  }
  .tile.k-guest {
    --c: var(--guest);
  }
  .tile .n {
    font: 700 12.5px var(--mono);
    color: var(--c);
  }
  .tile .n a {
    color: inherit;
    text-decoration: none;
  }
  .tile .n a:hover,
  .tile .n a:focus-visible {
    text-decoration: underline;
  }
  .tile .n small {
    font-weight: 500;
    color: var(--ink-3);
    margin-left: 8px;
  }
  .tile .st {
    margin-top: 6px;
    padding-right: 96px;
    font: 11px var(--mono);
    color: var(--ink-2);
  }
  .tile .st :global(.ok) {
    color: var(--ok);
  }
  .tile .st :global(.al) {
    color: var(--alarm);
    font-weight: 700;
  }
  .tile .st :global(.rp) {
    color: var(--repeat);
    font-weight: 700;
  }
  /* issue #45's degraded tier (rotation stalled): reuses --repeat, the
     existing "attention but not critical" colour, rather than adding a
     new one. */
  .tile .st :global(.wn) {
    color: var(--repeat);
    font-weight: 700;
  }
  /* The underlying line moves whole to the next line rather than
     leaving its symbol behind. */
  .tile .st :global(.rest) {
    display: inline-block;
  }
  .tile .st :global(.off) {
    color: var(--ink);
    font-weight: 700;
  }
  .tile .pt {
    margin-top: 8px;
    font: 10px var(--mono);
    color: var(--ink-3);
  }
  /* The maintenance line costs the tile one text line. The state history
     starts a fixed distance below the tile row, so the line is paid for
     here, in the spacing, and the row stays as tall as a plain silent
     tile's. */
  .tile.maint {
    padding-bottom: 8px;
  }
  .tile.maint .pt {
    margin-top: 4px;
  }
  .tile.maint .acts {
    margin-top: 6px;
  }
  .tile .big {
    position: absolute;
    right: 16px;
    top: 12px;
    font: 600 20px var(--sans);
    color: var(--ink);
    letter-spacing: -0.02em;
  }
  .tile .big small {
    display: block;
    font: 9px var(--mono);
    color: var(--ink-3);
    letter-spacing: 0.12em;
    text-transform: uppercase;
    text-align: right;
    font-weight: 600;
  }
  .tile .acts {
    margin-top: 10px;
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .pill {
    display: inline-block;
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
  button.pill:disabled {
    cursor: default;
  }
  .act-error {
    margin: 6px 0 0;
    font: 11px var(--sans);
    color: var(--ink-3);
  }

  @media (min-width: 1600px) and (min-height: 1000px) {
    .tiles {
      position: absolute;
      top: 430px;
      left: 54px;
      right: 80px;
      grid-template-columns: repeat(4, 1fr);
      margin-top: 0;
    }
  }
</style>
