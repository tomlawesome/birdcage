<script lang="ts">
  // #276 slice 3, the settings page's people (ADR-0021; round 28's rows and panels, round 26's words).
  // One row shape; the verbs open one panel at a time, holding the row and its form (the form's right
  // side is always you: your password, your code, the button). Every request is gauntlet v0.4.8's admin
  // routes (gate/users_handler.go). Nothing typed outlives its panel, and the one-time code lives only in
  // `oneTime` until Done.
  import { onDestroy, tick } from 'svelte'
  import { notifySignedOut, sendJSON } from '../lib/api'
  import { getAssertion } from '../lib/webauthn'
  import { ENTER_APP_CODE, ENTER_PASSWORD } from '../door/messages'
  import Field from '../account/Field.svelte'
  import { ADMIN_NOTE, ENTER_NAME, LETIN_NOTE } from '../account/messages'
  import { ago } from '../account/dates'
  import CodeSheet from './CodeSheet.svelte'
  import { gone, sentence } from './refusal'
  import { newPassword } from './generate'
  import './kit.css'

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

  async function done() {
    oneTime = null
    await tick()
    rootEl?.querySelector<HTMLElement>('button[data-add]')?.focus({ preventScroll: true })
  }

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

<div class="people setkit" bind:this={rootEl}>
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
  <CodeSheet title={`One-time code for ${oneTime.name}`} value={oneTime.code} onclose={done}>
    <p class="lead">{oneTime.name} signs in with it. Works once, within 24 hours.</p>
    <p class="note">Not shown again. If it is lost, reset their password.</p>
  </CodeSheet>
{/if}

<style>
  .keys {
    display: contents;
  }
</style>
