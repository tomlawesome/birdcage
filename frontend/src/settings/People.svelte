<script lang="ts">
  // #276 slice 3, the settings page's people (ADR-0021; round 28's rows and panels, round 26's words).
  // One row shape; the verbs open one panel at a time, holding the row and its form (the form's right
  // side is always you: your password, your code, the button). Every request is gauntlet v0.4.8's admin
  // routes (gate/users_handler.go). Nothing typed outlives its panel, and the one-time code lives only in
  // `oneTime` until Done.
  import { onDestroy, tick } from 'svelte'
  import { notifySignedOut, sendJSON } from '../lib/api'
  import { getAssertion } from '../lib/webauthn'
  import { detailOf, ENTER_APP_CODE, ENTER_PASSWORD, kindOf, statusOf, TOO_MANY } from '../door/messages'
  import Field from '../account/Field.svelte'
  import { ADMIN_NOTE, ENTER_NAME, LETIN_NOTE, SECOND_FAILED } from '../account/messages'
  import { ago } from '../account/dates'
  import { reasonSentence } from '../account/reason'
  import Sheet from '../account/Sheet.svelte'
  import { newPassword } from './generate'

  interface Person {
    id: string
    username: string
    role: string
    hasTOTP?: boolean
    passkeyCount?: number
    lastLogin?: string
    hasLocalPassword?: boolean
  }
  type Verb = 'make admin' | 'revoke admin' | 'reset password' | 'clear second steps' | 'remove'
  type Panel = { kind: 'add' } | { kind: 'verb'; id: string; verb: Verb }

  let { me, hasTOTP, passkeys }: { me: string; hasTOTP: boolean; passkeys: number } = $props()

  let people = $state<Person[] | null>(null)
  let loadRefusal = $state('')
  let panel = $state<Panel | null>(null)
  let name = $state('')
  let role = $state<'viewer' | 'admin'>('viewer')
  let password = $state('')
  let code = $state('')
  let busy = $state(false)
  let refusal = $state('')
  // The one-time code just issued: shown once, in its sheet, then gone.
  let oneTime = $state<{ name: string; code: string } | null>(null)
  let copied = $state(false)
  let copyFailed = $state(false)
  // A let-in that made the account but could not finish: said above the list, not in a form.
  let notice = $state('')
  let loadSeq = 0
  let rootEl: HTMLElement | undefined = $state()
  let nameEl: HTMLInputElement | undefined = $state()
  let passwordEl: HTMLInputElement | undefined = $state()
  let codeEl: HTMLInputElement | undefined = $state()
  let alive = true
  onDestroy(() => {
    alive = false
    password = ''
    code = ''
    oneTime = null
  })

  // A passkey is the proof only for an admin whose second step is a passkey alone.
  const byPasskey = $derived(!hasTOTP && passkeys > 0)
  const admins = $derived((people ?? []).filter((p) => p.role === 'admin').length)

  const gone = (err: unknown) => statusOf(err) === 401 && kindOf(err) === 'sign-in-required'
  /** The server's own reason, made a sentence; a refusal with none says it did not work. */
  function sentence(err: unknown): string {
    if (statusOf(err) === 429) return TOO_MANY
    const d = detailOf(err)
    return d ? reasonSentence(d) : SECOND_FAILED
  }

  /** Reads the list; the latest read wins, so an older answer never overwrites a newer one. The rows this read returned, or null. */
  async function load(report = true): Promise<Person[] | null> {
    const mine = ++loadSeq
    try {
      const rows = await sendJSON<Person[] | null>('GET', '/api/auth/users')
      if (!alive) return null
      if (mine === loadSeq) {
        people = rows ?? []
        loadRefusal = ''
      }
      return rows ?? []
    } catch (err) {
      if (!alive) return null
      if (gone(err)) notifySignedOut()
      else if (report && mine === loadSeq) loadRefusal = sentence(err)
      return null
    }
  }
  void load()

  function reset() {
    name = ''
    role = 'viewer'
    password = ''
    code = ''
    refusal = ''
  }
  async function openPanel(next: Panel) {
    panel = next
    notice = ''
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
    notice = ''
    reset()
    await tick()
    if (!was) return
    const to =
      was.kind === 'add'
        ? rootEl?.querySelector<HTMLElement>('button[data-add]')
        : [...(rootEl?.querySelectorAll<HTMLElement>('button[data-verb]') ?? [])].find((b) => b.dataset.id === was.id && b.dataset.verb === was.verb)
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

  /** Your second step, entered again: the typed code, or the passkey's answer. */
  async function second(): Promise<{ code: string } | { assertion: unknown }> {
    if (!byPasskey) return { code: code.trim() }
    const options = await sendJSON('POST', '/api/auth/step-up/passkey/begin')
    return { assertion: await getAssertion(options) }
  }
  const missingSecond = () => !byPasskey && !code.trim()

  /** POST reset-password with your password: the one-time code, shown in its sheet. */
  async function issueCode(id: string, who: string) {
    const r = await sendJSON<{ username?: string; code?: string } | null>('POST', `/api/auth/users/${encodeURIComponent(id)}/reset-password`, { password })
    password = ''
    if (!alive) return
    if (!r?.code) throw new Error('no code')
    copied = false
    copyFailed = false
    oneTime = { name: r?.username || who, code: r.code }
  }

  async function add(e: Event) {
    e.preventDefault()
    if (busy) return
    const who = name.trim()
    const admin = role === 'admin'
    if (!who) return refuse(ENTER_NAME, nameEl)
    if (!password) return refuse(ENTER_PASSWORD, passwordEl)
    if (admin && missingSecond()) return refuse(ENTER_APP_CODE, codeEl)
    const shown = panel
    await run(async () => {
      // The new account's password is made here and never seen: the person signs in with the one-time code.
      const body: Record<string, unknown> = { username: who, role, password: newPassword(who) }
      if (admin) {
        const proof = await second()
        body.adminPassword = password
        if ('code' in proof) body.adminCode = proof.code
        else body.adminAssertion = proof.assertion
      }
      const created = await sendJSON<{ username?: string } | null>('POST', '/api/auth/users', body)
      const madeName = created?.username || who
      // The create answers no id, and the code is issued by id: read the list again.
      // The rows this read answered, not `people`: a newer read may have replaced it. Once more if they are not there.
      let rows = await load(false)
      let made = rows?.find((p) => p.username === madeName)
      if (!made) {
        rows = await load(false)
        made = rows?.find((p) => p.username === madeName)
      }
      if (!made) {
        // Made, but not found: say so and where to go; the form closes so it cannot create twice.
        password = ''
        code = ''
        if (panel === shown) {
          panel = null
          reset()
        }
        notice = `${madeName} was made, but their one-time code could not be issued. Reset their password from their row.`
        return
      }
      try {
        await issueCode(made.id, madeName)
        notice = ''
      } catch (err) {
        if (gone(err)) throw err
        // They exist but have no code yet: their row opens on `reset password`, saying why.
        await openPanel({ kind: 'verb', id: made.id, verb: 'reset password' })
        refusal = sentence(err)
        return
      }
      if (panel === shown) {
        panel = null
        reset()
      }
    })
  }

  async function submit(e: Event, p: Person, verb: Verb) {
    e.preventDefault()
    if (busy) return
    const needsPassword = verb !== 'revoke admin'
    if (needsPassword && !password) return refuse(ENTER_PASSWORD, passwordEl)
    if (verb === 'make admin' && missingSecond()) return refuse(ENTER_APP_CODE, codeEl)
    const base = `/api/auth/users/${encodeURIComponent(p.id)}`
    const shown = panel
    await run(async () => {
      if (verb === 'make admin') {
        const proof = await second()
        await sendJSON('PUT', `${base}/role`, { role: 'admin', password, ...proof })
      } else if (verb === 'revoke admin') {
        await sendJSON('PUT', `${base}/role`, { role: 'viewer' })
      } else if (verb === 'reset password') {
        await issueCode(p.id, p.username)
      } else if (verb === 'clear second steps') {
        // The server has one call for each: the authenticator app, then the passkeys.
        const hadApp = p.hasTOTP === true
        if (hadApp) await sendJSON('DELETE', `${base}/totp`, { password })
        if ((p.passkeyCount ?? 0) > 0) {
          try {
            await sendJSON('DELETE', `${base}/passkeys`, { password })
          } catch (err) {
            // The app was cleared and the passkeys were not: the row says what is left.
            if (!hadApp) throw err
            await load(false)
            if (gone(err)) throw err
            // The row is read again and shows what is left; the panel closes so its note does not say otherwise.
            if (panel === shown) {
              panel = null
              reset()
            }
            notice = sentence(err)
            return
          }
        }
      } else {
        await sendJSON('DELETE', base, { password })
      }
      password = ''
      code = ''
      if (!alive) return
      notice = ''
      if (panel === shown) {
        panel = null
        reset()
      }
      await load()
    })
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(oneTime?.code ?? '')
      copied = true
      copyFailed = false
    } catch {
      copied = false
      copyFailed = true
    }
  }
  async function done() {
    oneTime = null
    copied = false
    copyFailed = false
    await tick()
    rootEl?.querySelector<HTMLElement>('button[data-add]')?.focus({ preventScroll: true })
  }
  let doneEl: HTMLButtonElement | undefined = $state()
  $effect(() => {
    if (doneEl) doneEl.focus({ preventScroll: true })
  })

  const lead = (p: Person, verb: Verb) =>
    verb === 'make admin'
      ? `Make ${p.username} an admin`
      : verb === 'revoke admin'
        ? `Revoke ${p.username}'s admin role`
        : verb === 'reset password'
          ? `Reset ${p.username}'s password`
          : verb === 'clear second steps'
            ? `Clear ${p.username}'s second steps`
            : `Remove ${p.username}`
  const confirmLabel = (p: Person, verb: Verb) => (verb === 'remove' ? `remove ${p.username}` : verb)
  const hasStep = (p: Person) => p.hasTOTP === true || (p.passkeyCount ?? 0) > 0
  // An account with no local password signs in elsewhere: there is nothing to reset.
  const verbsOf = (p: Person): Verb[] => [p.role === 'admin' ? 'revoke admin' : 'make admin', ...(p.hasLocalPassword === false ? [] : (['reset password'] as Verb[])), ...(hasStep(p) ? (['clear second steps'] as Verb[]) : []), 'remove']
  const facts = (p: Person, mine: boolean) => {
    const seen = p.lastLogin ? `signed in ${ago(p.lastLogin)}` : 'never signed in'
    return mine ? `you · ${seen}` : seen
  }
</script>

{#snippet confirm(label: string)}
  <div class="do">
    <button type="button" class="lk" onclick={() => closePanel()}>cancel</button>
    <button type="submit" class="go" disabled={busy}>{label}</button>
  </div>
{/snippet}

{#snippet row(p: Person)}
  {@const mine = p.username === me}
  <div class="pr">
    <span
      ><span class="id"><span class="nm">{p.username}</span><span class="tg" class:a={p.role === 'admin'}>{p.role === 'admin' ? 'admin' : 'can only look'}</span>{#if p.hasTOTP}<span class="tg">authenticator app</span>{/if}</span
      ><span class="fx">{facts(p, mine)}</span></span
    >
    <span class="vb">
      {#if mine}
        <span class="said">{admins === 1 && p.role === 'admin' ? 'the only admin' : 'your account is in the menu, top right'}</span>
      {:else}
        {#each verbsOf(p) as v, i (v)}{#if i > 0}<span class="dt">·</span>{/if}<button type="button" class="lk" data-id={p.id} data-verb={v} onclick={() => openPanel({ kind: 'verb', id: p.id, verb: v })}>{v}</button>{/each}
      {/if}
    </span>
  </div>
{/snippet}

{#snippet youFields(withCode: boolean)}
  <Field label="Your password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
  {#if withCode && !byPasskey}<Field label="Authenticator code" mono autocomplete="one-time-code" bind:el={codeEl} bind:value={code} oninput={() => (refusal = '')} />{/if}
{/snippet}

<div class="people" bind:this={rootEl}>
  {#if loadRefusal}<p class="refuse" role="alert">{loadRefusal}</p>{/if}
  {#if notice}<p class="refuse" role="alert">{notice}</p>{/if}
  {#if people !== null}
    <ul>
      {#each people as p (p.id)}
        {@const verb = panel?.kind === 'verb' && panel.id === p.id ? panel.verb : null}
        <li class:open={verb !== null}>
          {@render row(p)}
          {#if verb}
            <div class="keys" role="presentation" onkeydown={panelKey}>
            <form class="frm2" novalidate aria-busy={busy} onsubmit={(e) => submit(e, p, verb)}>
              <div>
                <p class="lead">{lead(p, verb)}</p>
                {#if verb === 'make admin'}<p class="note">{ADMIN_NOTE}</p>
                {:else if verb === 'revoke admin'}<p class="note">{p.username} can only look after this, and is signed out everywhere.</p>
                {:else if verb === 'reset password'}<p class="note">{p.username} is signed out everywhere. {LETIN_NOTE}</p>
                {:else if verb === 'clear second steps'}<p class="note">Removes their authenticator app, passkeys and recovery codes. They add a new second step at next sign-in.</p>{/if}
              </div>
              <div class="you">
                {#if verb !== 'revoke admin'}{@render youFields(verb === 'make admin')}{/if}
                {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
                {@render confirm(confirmLabel(p, verb))}
              </div>
            </form>
          </div>
          {/if}
        </li>
      {/each}
    </ul>
    {#if panel?.kind === 'add'}
      <div class="open new" role="presentation" onkeydown={panelKey}>
        <form class="frm2 tall" novalidate aria-busy={busy} onsubmit={add}>
          <div>
            <p class="lead">Add person</p>
            <div class="fields">
              <Field label="Name" bind:el={nameEl} bind:value={name} oninput={() => (refusal = '')} />
              <fieldset class="seg fld">
                <legend class="lb">Role</legend>
                <div class="opts">
                  <label class:on={role === 'viewer'}><input class="sr" type="radio" name="role" checked={role === 'viewer'} onchange={() => (role = 'viewer')} />can only look</label>
                  <label class:on={role === 'admin'}><input class="sr" type="radio" name="role" checked={role === 'admin'} onchange={() => (role = 'admin')} />admin</label>
                </div>
              </fieldset>
            </div>
            <p class="note">{LETIN_NOTE}</p>
            {#if role === 'admin'}<p class="note">{ADMIN_NOTE}</p>{/if}
          </div>
          <div class="you">
            {@render youFields(role === 'admin')}
            {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
            {@render confirm(role === 'admin' ? (name.trim() ? `add ${name.trim()} as admin` : 'add as admin') : 'add person')}
          </div>
        </form>
      </div>
    {:else}
      <div class="addrow"><button type="button" class="lk add" data-add onclick={() => openPanel({ kind: 'add' })}>+ add person</button></div>
    {/if}
  {/if}
</div>

{#if oneTime}
  <Sheet title={`One-time code for ${oneTime.name}`} onclose={done}>
    <div class="codebox">
      <span class="onecode">{oneTime.code}</span>
      <button type="button" class="ghost" onclick={copy}>Copy</button>
    </div>
    <p class="note" role="status">{#if copied}Copied.{:else if copyFailed}Not copied. Select the code and copy it by hand.{/if}</p>
    <p class="lead">{oneTime.name} signs in with it. Works once, within 24 hours.</p>
    <p class="note">Not shown again. If it is lost, reset their password.</p>
    <div class="do"><button type="button" class="go" bind:this={doneEl} onclick={done}>Done</button></div>
  </Sheet>
{/if}

<style>
  .keys {
    display: contents;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  li {
    margin: 0;
  }
  /* One row shape: the name and what they are, the facts under it, the verbs at the right. */
  .pr {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    column-gap: 24px;
    align-items: center;
    padding: 13px 0;
    border-bottom: 1px solid var(--hair);
  }
  .id {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .nm {
    font: 500 13.5px var(--mono);
    color: var(--ink);
  }
  .tg {
    display: inline-block;
    font: 10.5px/1.5 var(--mono);
    color: var(--ink-2);
    border: 1px solid var(--hair-2);
    border-radius: 999px;
    padding: 0 8px;
    white-space: nowrap;
  }
  .id .tg + .tg {
    margin-left: -6px;
  }
  .tg.a {
    color: var(--ink);
  }
  .fx {
    display: block;
    margin-top: 4px;
    font: 11px var(--mono);
    color: var(--ink-2);
  }
  .vb {
    display: flex;
    align-items: baseline;
    justify-content: flex-end;
  }
  .said {
    font: italic 12.5px var(--sans);
    color: var(--ink-2);
  }
  .dt {
    color: var(--ink-3);
    margin: 0 9px;
  }
  .lk {
    background: none;
    border: 0;
    padding: 0;
    font: 12.5px var(--sans);
    color: var(--ink-2);
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-decoration-color: rgba(157, 184, 232, 0.32);
    text-underline-offset: 4px;
    cursor: pointer;
    white-space: nowrap;
  }
  .lk:hover {
    color: var(--ink);
  }
  .lk.add {
    color: var(--accent);
    text-decoration: none;
  }
  .addrow {
    padding: 14px 0 0;
  }
  .go,
  .ghost {
    background: rgba(157, 184, 232, 0.08);
    border: 1px solid rgba(157, 184, 232, 0.55);
    color: var(--accent);
    font: 600 13px var(--sans);
    letter-spacing: 0.01em;
    border-radius: 999px;
    padding: 8px 22px;
    cursor: pointer;
    white-space: nowrap;
  }
  .ghost {
    background: transparent;
    border-color: var(--hair-2);
    padding: 6px 14px;
    font-size: 12px;
  }
  .go:hover,
  .ghost:hover {
    border-color: var(--accent);
  }
  .go:disabled {
    opacity: 0.6;
    cursor: default;
  }
  .lk:focus-visible,
  .go:focus-visible,
  .ghost:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }

  /* The open row: the row and its form in one raised panel, the amber mark on its edge. */
  .open {
    position: relative;
    margin: -1px -20px 0;
    padding: 0 19px;
    border: 1px solid var(--hair-2);
    border-radius: 8px;
    background: var(--raised);
  }
  .open::before {
    content: '';
    position: absolute;
    left: -1px;
    top: 12px;
    bottom: 12px;
    width: 3px;
    border-radius: 2px;
    background: var(--now);
  }
  .open.new {
    margin-top: 14px;
  }
  .open > .pr {
    border-bottom: 0;
  }
  /* What will happen at the left; you, and the button, at the right. */
  .frm2 {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 280px;
    column-gap: 56px;
    padding: 6px 0 20px;
  }
  .open.new .frm2 {
    padding-top: 18px;
  }
  .lead {
    margin: 0;
    font: 600 14px/1.4 var(--sans);
    color: var(--ink);
  }
  .note {
    margin: 6px 0 0;
    max-width: 400px;
    font: 12px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .note + .note {
    margin-top: 2px;
  }
  .fields {
    display: flex;
    margin: 16px 0 16px;
    gap: 36px;
    align-items: flex-start;
  }
  .you {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .frm2.tall .you {
    padding-top: 36px;
  }
  .do {
    display: flex;
    gap: 20px;
    align-items: center;
    justify-content: flex-end;
    margin-top: auto;
    padding-top: 8px;
  }
  .refuse {
    margin: 0;
    font: 13px/1.5 var(--sans);
    color: var(--ink);
  }
  .frm2 :global(.fld) {
    display: flex;
    flex-direction: column;
    gap: 2px;
    width: 100%;
  }
  .fields :global(.fld) {
    width: 232px;
  }
  .frm2 :global(.fld .lb),
  .seg .lb {
    font: 12px var(--sans);
    color: var(--ink-2);
    padding: 0;
  }
  .frm2 :global(.fld input) {
    background: transparent;
    border: 0;
    border-bottom: 1px solid var(--hair-2);
    border-radius: 0;
    color: var(--ink);
    padding: 7px 0 8px;
    font: 15px var(--sans);
  }
  .frm2 :global(.fld input.m) {
    font: 15px var(--mono);
  }
  .frm2 :global(.fld input:focus-visible) {
    outline: none;
    border-bottom-color: var(--accent);
    box-shadow: 0 1px 0 var(--accent);
  }
  .frm2 :global(.fld:has(input:focus-visible) .lb) {
    color: var(--accent);
  }
  /* the role choice: a two-part switch */
  .seg {
    border: 0;
    padding: 0;
    margin: 0;
    min-width: 0;
    width: auto;
  }
  .seg .opts {
    display: flex;
    margin-top: 7px;
    border: 1px solid var(--hair-2);
    border-radius: 999px;
    width: max-content;
    font: 12px var(--mono);
    color: var(--ink-2);
    overflow: hidden;
  }
  .seg label {
    cursor: pointer;
    padding: 5px 14px;
  }
  .seg label.on {
    color: var(--ink);
    background: rgba(157, 184, 232, 0.16);
  }
  .seg label:focus-within {
    outline: 1px solid var(--accent);
    outline-offset: -2px;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  /* the one-time code: a dark well, Copy inside the same edge */
  .codebox {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 14px 14px 18px;
    border: 1px solid var(--hair-2);
    border-radius: 8px;
    background: rgba(6, 8, 14, 0.5);
  }
  .onecode {
    font: 20px var(--mono);
    letter-spacing: 0.08em;
    color: var(--ink);
  }
  .codebox ~ .lead {
    margin: 18px 0 0;
  }
</style>
