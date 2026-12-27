<script lang="ts">
  // #276 slice 3 (ADR-0021, round 28): the admin-only settings page. Each section is named in the left
  // margin and sets its rows in one 812 px column: keep for (#49, round 31), then people, keys and phone alerts (#60, round 32).
  import KeepFor from './KeepFor.svelte'
  import People from './People.svelte'
  import Keys from './Keys.svelte'
  import PhoneAlerts from './PhoneAlerts.svelte'
  import type { HoldCounts } from './holds'
  import type { HoldCover } from '../lib/holds'
  import type { PhoneAlertsStatus, StorageStatus } from '../lib/types'

  let {
    me,
    hasTOTP,
    passkeys,
    storage,
    storageTried,
    phoneAlerts,
    phoneAlertsTried,
    now,
    rereadPhoneAlerts,
    rereadHolds,
    landing,
    onlanded,
  }: {
    me: string
    hasTOTP: boolean
    passkeys: number
    storage: StorageStatus | null
    storageTried: boolean
    phoneAlerts: PhoneAlertsStatus | null
    phoneAlertsTried: boolean
    now: string
    rereadPhoneAlerts: () => Promise<void>
    rereadHolds: () => Promise<void>
    /** The notice's `people` link was pressed: go to the first held row. */
    landing: HoldCover[] | null
    onlanded: () => void
  } = $props()

  // #189: how many accounts are held, said beside the section's label so the section is found while scrolling.
  let held = $state<HoldCounts>({ locked: 0, disabled: 0, held: 0 })
  const heldLines = $derived(
    [held.locked && `${held.locked} locked out`, held.disabled && `${held.disabled} disabled`, held.held && `${held.held} ${held.held === 1 ? 'sign-in' : 'sign-ins'} held`].filter((l) => l !== 0),
  )
</script>

<div class="grp">admins only</div>
<div class="hero">Settings</div>
<div class="set">
  <section class="sec" aria-label="keep for">
    <div class="sec-h"><span class="lbl">keep for</span></div>
    <div class="sec-b"><KeepFor {hasTOTP} {passkeys} {storage} {storageTried} /></div>
  </section>
  <section class="sec" aria-label="people">
    <div class="sec-h"><span class="lbl">people</span>{#if heldLines.length}<span class="hcnt" class:r={held.disabled > 0}>{#each heldLines as line, i (line)}{#if i > 0}<br />{/if}{line}{/each}</span>{/if}</div>
    <div class="sec-b"><People {me} {hasTOTP} {passkeys} onchanged={rereadHolds} oncount={(c) => (held = c)} {landing} {onlanded} /></div>
  </section>
  <section class="sec" aria-label="keys">
    <div class="sec-h"><span class="lbl">keys</span></div>
    <div class="sec-b"><Keys /></div>
  </section>
  <section class="sec" aria-label="phone alerts">
    <div class="sec-h"><span class="lbl">phone alerts</span></div>
    <div class="sec-b"><PhoneAlerts status={phoneAlerts} tried={phoneAlertsTried} {now} reread={rereadPhoneAlerts} /></div>
  </section>
</div>

<style>
  .grp {
    padding-top: 10px;
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .hero {
    margin-top: 10px;
    font: 500 26px/1.2 var(--sans);
    color: var(--ink);
    letter-spacing: -0.01em;
  }
  .set {
    max-width: 1000px;
    margin-top: 24px;
  }
  .sec {
    display: grid;
    grid-template-columns: 188px minmax(0, 1fr);
    padding-bottom: 30px;
  }
  .sec-h {
    display: flex;
    align-items: baseline;
    gap: 16px;
    border-top: 1px solid var(--hair-2);
    padding: 17px 0 0;
  }
  .sec-b {
    border-top: 1px solid var(--hair-2);
  }
  .lbl {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-2);
    text-transform: uppercase;
  }
  .hcnt {
    margin-top: 9px;
    font: 11px/1.5 var(--mono);
    color: var(--now);
  }
  .hcnt.r {
    color: var(--alarm);
  }
</style>
