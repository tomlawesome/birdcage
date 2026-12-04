<script lang="ts">
  // #276 slice 4, the settings page's keys (ADR-0021; round 28's rows and panels). Read-only API keys for
  // gauntlet v0.4.8's /api/tokens (admin only). The same row, panel and form shape as people, one panel
  // open at a time. A new key's value lives only in `shown` until Done; the password never outlives its
  // request.
  import { onDestroy, tick } from 'svelte'
  import { notifySignedOut } from '../lib/api'
  import { listTokens, makeToken, revokeToken, type Token } from '../lib/tokens'
  import { ENTER_PASSWORD, statusOf } from '../door/messages'
  import Field from '../account/Field.svelte'
  import { ENTER_NAME, KEY_ONCE, KEY_REVOKE_NOTE, KEYS_NOT_LOADED, NO_KEYS } from '../account/messages'
  import { ago, dayMonth, dayMonthYear } from '../account/dates'
  import CodeSheet from './CodeSheet.svelte'
  import { gone, sentence } from './refusal'
  import './kit.css'

  type Panel = { kind: 'new' } | { kind: 'revoke'; id: string }
  const YEAR = 365 * 24 * 3600 * 1000

  let keys = $state<Token[] | null>(null)
  let loadRefusal = $state('')
  let panel = $state<Panel | null>(null)
  let name = $state('')
  let expiry = $state<'year' | 'never'>('year')
  let password = $state('')
  let busy = $state(false)
  let refusal = $state('')
  // The key just made: its value is shown once, in its sheet, then gone.
  let shown = $state<{ name: string; value: string } | null>(null)
  let loadSeq = 0
  let rootEl: HTMLElement | undefined = $state()
  let nameEl: HTMLInputElement | undefined = $state()
  let passwordEl: HTMLInputElement | undefined = $state()
  let alive = true
  onDestroy(() => {
    alive = false
    password = ''
    shown = null
  })

  /** Reads the list; the latest read wins. */
  async function load() {
    const mine = ++loadSeq
    try {
      const rows = await listTokens()
      if (!alive || mine !== loadSeq) return
      keys = rows
      loadRefusal = ''
    } catch (err) {
      if (!alive) return
      if (gone(err)) notifySignedOut()
      // Only a refusal the server answered is said; a request that got no answer at all (status 0) is left to the page.
      else if (mine === loadSeq && statusOf(err) !== 0) loadRefusal = statusOf(err) === 429 ? sentence(err) : KEYS_NOT_LOADED
    }
  }
  void load()

  function reset() {
    name = ''
    expiry = 'year'
    password = ''
    refusal = ''
  }
  async function openPanel(next: Panel) {
    panel = next
    reset()
    await tick()
    focusForm()
  }
  /** Focus goes to the open form's first field; a form with no field puts it on its button. */
  function focusForm() {
    const open = rootEl?.querySelector<HTMLElement>('.open')
    const first = open?.querySelector<HTMLElement>('input[type="text"], input[type="password"]')
    ;(first ?? open?.querySelector<HTMLElement>('button.go'))?.focus({ preventScroll: true })
  }
  async function closePanel() {
    const was = panel
    panel = null
    reset()
    await tick()
    if (!was) return
    const to = was.kind === 'new' ? rootEl?.querySelector<HTMLElement>('button[data-add]') : [...(rootEl?.querySelectorAll<HTMLElement>('button[data-revoke]') ?? [])].find((b) => b.dataset.id === was.id)
    to?.focus({ preventScroll: true })
  }
  function panelKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return
    e.preventDefault()
    void closePanel()
  }

  function refuse(text: string, at?: HTMLInputElement) {
    refusal = text
    at?.focus({ preventScroll: true })
  }
  /** One request at a time; a refusal is said in the panel, a gone session goes to the door. */
  async function run(go: () => Promise<void>) {
    if (busy) return
    busy = true
    refusal = ''
    try {
      await go()
    } catch (err) {
      if (!alive) return
      if (gone(err)) notifySignedOut()
      else refusal = sentence(err)
    } finally {
      busy = false
    }
    // The button was disabled while the request ran, which drops focus: a refusal leaves it in the form.
    if (refusal && alive) {
      await tick()
      if (!rootEl?.contains(document.activeElement)) focusForm()
    }
  }

  async function make(e: Event) {
    e.preventDefault()
    if (busy) return
    const who = name.trim()
    if (!who) return refuse(ENTER_NAME, nameEl)
    if (!password) return refuse(ENTER_PASSWORD, passwordEl)
    await run(async () => {
      const expiresAt = expiry === 'never' ? 'never' : new Date(Date.now() + YEAR).toISOString()
      let made
      try {
        made = await makeToken(who, expiresAt, password)
      } finally {
        password = ''
      }
      if (!alive) return
      if (!made?.value) throw new Error('no value')
      shown = { name: made.name || who, value: made.value }
      panel = null
      reset()
    })
  }

  async function revoke(e: Event, id: string) {
    e.preventDefault()
    if (busy) return
    const was = panel
    await run(async () => {
      try {
        await revokeToken(id)
      } catch (err) {
        // Already gone is what was asked for.
        if (statusOf(err) !== 404) throw err
      }
      if (!alive) return
      if (panel === was) {
        panel = null
        reset()
      }
      await load()
    })
  }

  async function done() {
    shown = null
    await tick()
    await load()
    await tick()
    rootEl?.querySelector<HTMLElement>('button[data-add]')?.focus({ preventScroll: true })
  }

  const facts = (k: Token) =>
    `created ${dayMonth(k.createdAt)} · ${k.lastUsedAt ? `last used ${ago(k.lastUsedAt)}` : 'never used'} · ${k.expiresAt ? `expires ${dayMonthYear(k.expiresAt)}` : 'never expires'}`
</script>

<div class="keys setkit" bind:this={rootEl}>
  {#if loadRefusal}<p class="refuse" role="alert">{loadRefusal}</p>{/if}
  {#if keys !== null}
    {#if keys.length === 0}<p class="none">{NO_KEYS}</p>{/if}
    <ul>
      {#each keys as k (k.id)}
        {@const revoking = panel?.kind === 'revoke' && panel.id === k.id}
        <li class:open={revoking}>
          <div class="pr">
            <span><span class="id"><span class="nm">{k.name}</span><span class="tg">read-only</span></span><span class="fx">{facts(k)}</span></span>
            <span class="vb"><button type="button" class="lk" data-revoke data-id={k.id} onclick={() => openPanel({ kind: 'revoke', id: k.id })}>revoke</button></span>
          </div>
          {#if revoking}
            <div class="pnl" role="presentation" onkeydown={panelKey}>
              <form class="frm2" novalidate aria-busy={busy} onsubmit={(e) => revoke(e, k.id)}>
                <div>
                  <p class="lead">Revoke {k.name}</p>
                  <p class="note">{KEY_REVOKE_NOTE}</p>
                </div>
                <div class="you">
                  {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
                  <div class="do">
                    <button type="button" class="lk" onclick={() => closePanel()}>cancel</button>
                    <button type="submit" class="go" disabled={busy}>revoke key</button>
                  </div>
                </div>
              </form>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
    {#if panel?.kind === 'new'}
      <div class="open new" role="presentation" onkeydown={panelKey}>
        <form class="frm2 tall" novalidate aria-busy={busy} onsubmit={make}>
          <div>
            <p class="lead">New key</p>
            <div class="fields">
              <Field label="Name" bind:el={nameEl} bind:value={name} oninput={() => (refusal = '')} />
              <fieldset class="seg fld">
                <legend class="lb">Expires</legend>
                <div class="opts">
                  <label class:on={expiry === 'year'}><input class="sr" type="radio" name="expiry" checked={expiry === 'year'} onchange={() => (expiry = 'year')} />one year</label>
                  <label class:on={expiry === 'never'}><input class="sr" type="radio" name="expiry" checked={expiry === 'never'} onchange={() => (expiry = 'never')} />never</label>
                </div>
              </fieldset>
            </div>
          </div>
          <div class="you">
            <Field label="Your password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
            {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
            <div class="do">
              <button type="button" class="lk" onclick={() => closePanel()}>cancel</button>
              <button type="submit" class="go" disabled={busy}>make key</button>
            </div>
          </div>
        </form>
      </div>
    {:else}
      <div class="addrow"><button type="button" class="lk add" data-add onclick={() => openPanel({ kind: 'new' })}>+ new key</button></div>
    {/if}
  {/if}
</div>

{#if shown}
  <CodeSheet title={`New key ${shown.name}`} value={shown.value} onclose={done}>
    <p class="lead">{KEY_ONCE}</p>
  </CodeSheet>
{/if}

<style>
  .pnl {
    display: contents;
  }
  .none {
    margin: 0;
    padding: 13px 0;
    border-bottom: 1px solid var(--hair);
    font: italic 12.5px var(--sans);
    color: var(--ink-2);
  }
</style>
