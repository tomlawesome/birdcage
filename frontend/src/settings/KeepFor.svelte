<script lang="ts">
  // #49 (round 31, with rounds 25 and 29): the keep-for section of the settings page. One row per period
  // (alerts, sent mail, history) with the alert storage rows between the first two; one row opens at a time.
  // A save that lowers a period asks for your password and second step (K10, K24), as People's `make admin`
  // does. Read when Settings opens and after every save, never on the 30 s tick (K27).
  import { onDestroy, tick, untrack } from 'svelte'
  import { getJSON, notifySignedOut, sendJSON } from '../lib/api'
  import { ENTER_APP_CODE, ENTER_PASSWORD, detailOf, kindOf, statusOf } from '../door/messages'
  import type { KeepStatus, StorageStatus } from '../lib/types'
  import { formatLimit } from '../lib/storage'
  import {
    KEEP_FOOT,
    KEEP_KINDS,
    KEEP_REFUSED,
    KEEP_ROUTE,
    NOT_ANSWERED,
    NOW_ON_HOST,
    WORDS,
    isKeepStatus,
    isLowering,
    isRaising,
    keepPutPath,
    openSmall,
    parseDays,
    pillWords,
    restSmall,
    savedLine,
    storageRows,
    type KeepKind,
  } from '../lib/keep'
  import Field from '../account/Field.svelte'
  import { gone, sentence } from './refusal'
  import { passkeyOnly, secondStep } from './stepup'
  import './kit.css'

  let {
    hasTOTP,
    passkeys,
    storage,
    storageTried,
  }: { hasTOTP: boolean; passkeys: number; storage: StorageStatus | null; storageTried: boolean } = $props()

  let keep = $state<KeepStatus | null>(null)
  let loadRefusal = $state('')
  let open = $state<KeepKind | null>(null)
  let text = $state('')
  let good = $state(false)
  let password = $state('')
  let code = $state('')
  let refusal = $state('')
  // K14: the days the row showed when it was opened (0 is for good); every save says what it was made from.
  let from = 0
  // The row a 409 closed into the host state, and the line it carries.
  let hostNote = $state<KeepKind | null>(null)
  let busy = $state(false)
  // The row just saved and what it said (K25); it goes at the next reading of the dashboard.
  let saved = $state<{ kind: KeepKind; lowered: boolean; days: number } | null>(null)
  let rootEl: HTMLElement | undefined = $state()
  let daysEl: HTMLInputElement | undefined = $state()
  let passwordEl: HTMLInputElement | undefined = $state()
  let codeEl: HTMLInputElement | undefined = $state()
  let loadSeq = 0
  let alive = true
  onDestroy(() => {
    alive = false
    password = ''
    code = ''
  })

  const byPasskey = $derived(passkeyOnly(hasTOTP, passkeys))
  const missingSecond = () => !byPasskey && !code.trim()

  async function load() {
    const mine = ++loadSeq
    try {
      const k = await getJSON<KeepStatus>(KEEP_ROUTE)
      if (!alive || mine !== loadSeq) return
      keep = k
      loadRefusal = ''
    } catch (err) {
      if (!alive) return
      if (gone(err)) notifySignedOut()
      else if (mine === loadSeq && keep === null) loadRefusal = sentence(err)
    }
  }
  void load()

  // K25: the saved line goes at the next reading, which is a new storage answer, not a timer.
  let seen = untrack(() => storage)
  $effect(() => {
    const s = storage
    untrack(() => {
      if (s !== seen) {
        seen = s
        saved = null
        // A first read that failed asks again now; never while a period is shown.
        if (keep === null && loadRefusal) void load()
      }
    })
  })

  const limit = $derived(keep?.limit_bytes ?? 0)
  const cur = $derived(open && keep ? keep[open].days : 0)
  const target = $derived(good ? 0 : parseDays(text))
  const lower = $derived(target !== null && isLowering(cur, target))
  const raise = $derived(target !== null && isRaising(cur, target))
  const rows = $derived(storage ? storageRows(storage, new Date().toISOString()) : [])

  function reset() {
    password = ''
    code = ''
    refusal = ''
  }
  async function openRow(kind: KeepKind) {
    if (!keep) return
    open = kind
    from = keep[kind].days
    hostNote = null
    text = keep[kind].days > 0 ? String(keep[kind].days) : ''
    good = false
    reset()
  }
  async function close(kind: KeepKind) {
    open = null
    reset()
    await tick()
    rootEl?.querySelector<HTMLElement>(`button[data-keep="${kind}"]`)?.focus({ preventScroll: true })
  }
  function key(e: KeyboardEvent, kind: KeepKind) {
    if (e.key !== 'Escape') return
    e.preventDefault()
    void close(kind)
  }
  /** Focus goes to the field the refusal is about; the days field is the one that stays when the open row comes back. */
  const focusOn = (el: HTMLElement | undefined) => el?.focus({ preventScroll: true })
  const focusDays = (node: HTMLElement) => focusOn(node)

  function refuse(line: string, at?: HTMLElement) {
    refusal = line
    focusOn(at)
  }

  async function submit(e: Event, kind: KeepKind) {
    e.preventDefault()
    if (busy || !keep) return
    const days = good ? 0 : parseDays(text)
    if (days === null) return refuse(KEEP_REFUSED, daysEl)
    const proving = isLowering(keep[kind].days, days)
    if (proving && !password) return refuse(ENTER_PASSWORD, passwordEl)
    if (proving && missingSecond()) return refuse(ENTER_APP_CODE, codeEl)
    busy = true
    refusal = ''
    let reread = false
    try {
      const body: Record<string, unknown> = { days, from }
      if (proving) {
        let proof
        try {
          proof = await secondStep(byPasskey, code)
        } catch (err) {
          // A prompt that gave no answer is not the cage failing to answer: nothing was sent, nothing is read again.
          if (!alive) return
          if (!gone(err)) return void (refusal = sentence(err))
          throw err
        }
        Object.assign(body, { password }, proof)
      }
      const answer = await sendJSON<unknown>('PUT', keepPutPath(kind), body)
      if (!alive) return
      // The answer is the section as the cage now holds it (K13); the row closes with it.
      loadSeq++ // this answer is newer than any re-read started before it
      if (isKeepStatus(answer)) keep = answer
      else await load()
      saved = { kind, lowered: proving, days }
      await close(kind)
      void load()
    } catch (err) {
      if (!alive) return
      if (gone(err)) return notifySignedOut()
      const status = statusOf(err)
      if (status === 409) {
        // Several reasons share the status, so the re-read tells them apart: now set on the host closes into the host
        // state; a value that moved (K14) stays open and says what it reads; for any other reason (this admin has no
        // password of their own to prove) the server's own words are shown.
        await load()
        if (!alive) return
        const now = keep?.[kind].days
        if (keep?.[kind].source === 'host') {
          hostNote = kind
          await close(kind)
          return
        }
        if (now === undefined || now === from) refusal = ['', 'set on the host'].includes(detailOf(err)) ? NOW_ON_HOST : sentence(err)
        else {
          refusal = now === 0 ? 'Not saved: this was changed meanwhile. It is now kept for good.' : `Not saved: this was changed meanwhile. It now reads ${now} days.`
          from = now
        }
      } else if (status === 403 || status === 429 || (status === 401 && kindOf(err) === 'invalid-credentials')) refusal = sentence(err)
      else (refusal = NOT_ANSWERED), (reread = true)
    } finally {
      busy = false
      // What proved who is typing does not outlive the request.
      if (alive && open) {
        password = ''
        code = ''
      }
    }
    if (reread) void load()
    if (refusal && alive) {
      await tick()
      if (!rootEl?.contains(document.activeElement)) focusOn(daysEl ?? passwordEl)
    }
  }
</script>

{#snippet sentenceOf(parts: { t: string; b?: boolean; code?: boolean }[])}{#each parts as p, i (i)}{#if p.b}<b>{p.t}</b>{:else if p.code}<code>{p.t}</code>{:else}{p.t}{/if}{/each}{/snippet}

{#snippet period(kind: KeepKind, p: { days: number; source: string; variable: string })}
  {@const w = WORDS[kind]}
  {#if open === kind}
    {@const id = `keep-${kind}`}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <form class="kl arm" novalidate aria-busy={busy} onsubmit={(e) => submit(e, kind)} onkeydown={(e) => key(e, kind)}>
      <span class="s"
        >{#if good}{w.lead.slice(0, -4)} <b>for good</b>.{:else}<label for={id}>{w.lead}</label>
          <input {id} class="days" type="text" inputmode="numeric" autocomplete="off" maxlength="6" bind:this={daysEl} bind:value={text} oninput={() => (refusal = '')} use:focusDays /> days{/if}<label class="opt lk" class:on={good}
          ><input class="sr" type="checkbox" bind:checked={good} onchange={() => (refusal = '')} />keep for good</label
        ></span
      >
      <span></span>
      <span class="sm">{openSmall(kind, { good, raising: raise, days: target, limit })}</span>
      <div class="bar">
        {#if lower}
          <div class="fields">
            <Field label="Your password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
            {#if !byPasskey}<Field label="Authenticator code" mono autocomplete="one-time-code" bind:el={codeEl} bind:value={code} oninput={() => (refusal = '')} />{/if}
          </div>
        {/if}
        {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
        <div class="do">
          <button type="button" class="lk" onclick={() => close(kind)}>cancel</button>
          <button type="submit" class="go" disabled={busy}>{pillWords(kind, target, lower)}</button>
        </div>
      </div>
    </form>
  {:else}
    <div class="kl">
      <span class="s">{w.lead.slice(0, p.days === 0 ? -4 : undefined)} <b>{p.days === 0 ? 'for good' : `${p.days} days`}</b>.</span>
      <span>{#if p.source !== 'host'}<button type="button" class="lk" data-keep={kind} onclick={() => openRow(kind)}>change</button>{/if}</span>
      <span class="sm"
        >{#if p.source === 'host'}Set on the host by <code>{p.variable}</code>. Change it there.{' '}{/if}{restSmall(kind, p.days, limit)}{#if hostNote === kind}{' '}{NOW_ON_HOST}{/if}{#if saved?.kind === kind}{' '}<b>Saved.</b>{saved.lowered ? ` ${savedLine(kind, saved.days)}` : ''}{/if}</span
      >
    </div>
  {/if}
{/snippet}

<div class="setkit keep" bind:this={rootEl}>
  {#if loadRefusal}<p class="refuse" role="status">{loadRefusal}</p>{/if}
  {#if keep && storageTried}
    {@render period('alerts', keep.alerts)}
    {#each rows as r (r.id)}
      <div class="kl">
        <span class="s">{@render sentenceOf(r.sentence)}</span>
        <span
          >{#if r.gauge}<span
              class="mt big {r.gauge.cls}"
              class:ov={r.gauge.mark !== null}
              style="--f:{r.gauge.fill}%{r.gauge.mark !== null ? `; --mark:${r.gauge.mark}%` : ''}"
              aria-hidden="true"><i></i></span
            >{/if}</span
        >
        <span class="sm">{@render sentenceOf(r.small)}</span>
      </div>
    {/each}
    {@render period('mail', keep.mail)}
    {@render period('history', keep.history)}
    <div class="kfoot">{KEEP_FOOT}</div>
  {/if}
</div>

<style>
  /* Round 25's row (.kl), round 29's gauge (.mt) and round 31's ticked form of "keep for good", on the app's tokens. */
  .kl {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    column-gap: 18px;
    align-items: baseline;
    padding: 12px 0;
    border-bottom: 1px solid var(--hair);
  }
  .s {
    font: 14px var(--sans);
    color: var(--ink);
  }
  .s b {
    font-weight: 650;
  }
  .sm {
    grid-column: 1;
    margin-top: 3px;
    font: 12px/1.5 var(--sans);
    color: var(--ink-2);
  }
  .sm code {
    font: 11.5px var(--mono);
  }
  .arm::before {
    content: '';
    position: absolute;
    left: -14px;
    top: 10px;
    bottom: 10px;
    width: 3px;
    border-radius: 2px;
    background: var(--now);
  }
  .bar {
    grid-column: 1 / 3;
  }
  .kl .do {
    justify-content: flex-start;
    margin-top: 16px;
    padding-top: 0;
    gap: 22px;
  }
  .kl .fields {
    margin: 14px 0 0;
  }
  .kl .refuse {
    margin: 10px 0 0;
  }
  input.days {
    width: 56px;
    margin: 0 4px;
    padding: 2px;
    background: transparent;
    border: 0;
    border-bottom: 1px solid var(--hair-2);
    border-radius: 0;
    color: var(--ink);
    text-align: center;
    font: 15px var(--mono);
  }
  input.days:focus-visible {
    outline: none;
    border-bottom-color: var(--accent);
  }
  .opt {
    margin-left: 18px;
  }
  .opt.on {
    color: var(--ink);
    text-decoration: none;
  }
  .opt.on::before {
    content: '✓ ';
    color: var(--now);
  }
  .opt:focus-within {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }
  .kfoot {
    margin-top: 12px;
    font: 12px var(--sans);
    color: var(--ink-2);
  }
  .mt {
    display: inline-block;
    position: relative;
    width: 220px;
    height: 6px;
    border-radius: 3px;
    background: var(--hair-2);
    vertical-align: 1px;
    color: var(--ink-3);
  }
  .mt i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    width: var(--f);
    min-width: 2px;
    border-radius: 3px;
    background: currentColor;
  }
  .mt.w {
    color: var(--now);
  }
  .mt.r {
    color: var(--alarm);
  }
  .mt::before {
    content: '';
    position: absolute;
    left: 80%;
    top: -4px;
    height: 3px;
    width: 1px;
    background: var(--ink-3);
  }
  .mt.ov::before {
    display: none;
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
</style>
