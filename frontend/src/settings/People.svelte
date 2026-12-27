<script lang="ts">
  // #276 slice 3, the settings page's people (ADR-0021; round 28's rows and panels, round 26's words).
  // One row shape; the verbs open one panel at a time, holding the row and its form (the form's right
  // side is always you: your password, your code, the button). Every request is one of gauntlet's admin
  // routes (gate/users_handler.go; the version is go.mod's). #189 (round 33): a row says a locked, disabled
  // or held sign-in in a pill and a strip, and the strip's button lifts it. Nothing typed outlives its panel, and the one-time code lives only in
  // `oneTime` until Done.
  import { onDestroy, tick, untrack } from 'svelte'
  import { notifySignedOut, sendJSON } from '../lib/api'
  import { ENTER_APP_CODE, ENTER_PASSWORD, kindOf, statusOf } from '../door/messages'
  import Field from '../account/Field.svelte'
  import { ADMIN_NOTE, ENTER_NAME, LETIN_NOTE } from '../account/messages'
  import { ago } from '../account/dates'
  import CodeSheet from './CodeSheet.svelte'
  import { ahead, browserName, clock, fromCountry, lockOf, type HoldCounts } from './holds'
  import type { HoldCover } from '../lib/holds'
  import { gone, sentence } from './refusal'
  import { newPassword } from './generate'
  import { passkeyOnly, secondStep } from './stepup'
  import './kit.css'

  interface Person {
    id: string
    username: string
    role: string
    hasTOTP?: boolean
    passkeyCount?: number
    lastLogin?: string
    hasLocalPassword?: boolean
    sso?: boolean
    // Each of these only while it holds.
    lockedUntil?: string
    disabledUntil?: string
    allowedUntil?: string
    heldSignIn?: { at: string; userAgent?: string; country?: string }
  }
  /** The two verbs that lift a hold: each sits on the strip that names the hold, never among the row's others. */
  type Lift = 'unlock' | 'allow next sign-in'
  type Verb = 'make admin' | 'revoke admin' | 'reset password' | 'clear second steps' | 'remove' | Lift
  type Panel = { kind: 'add' } | { kind: 'verb'; id: string; verb: Verb }

  let {
    me,
    hasTOTP,
    passkeys,
    onchanged,
    oncount,
    landing,
    onlanded,
  }: {
    me: string
    hasTOTP: boolean
    passkeys: number
    /** A verb succeeded: the notice on every page is read again. */
    onchanged: () => Promise<void>
    oncount: (counts: HoldCounts) => void
    /** Go to the first held row, once; `onlanded` says it was taken. */
    landing: HoldCover[] | null
    onlanded: () => void
  } = $props()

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
  // What lifting a hold did, on that person's row. The empty text is the status region waiting for it.
  let lifted = $state<{ id: string; text: string; until?: string } | null>(null)
  // This browser's clock at the last read, and when the next hold ends: what is held is judged against it.
  let now = $state(new Date().toISOString())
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

  const byPasskey = $derived(passkeyOnly(hasTOTP, passkeys))
  const admins = $derived((people ?? []).filter((p) => p.role === 'admin').length)

  /** Reads the list; the latest read wins, so an older answer never overwrites a newer one. The rows this read returned, or null. */
  async function load(report = true): Promise<Person[] | null> {
    const mine = ++loadSeq
    try {
      const rows = await sendJSON<Person[] | null>('GET', '/api/auth/users')
      if (!alive) return null
      if (mine === loadSeq) {
        people = rows ?? []
        now = new Date().toISOString()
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
  const firstLoad = load()

  $effect(() => {
    const rows = people ?? []
    const locks = rows.map((p) => lockOf(p, now))
    oncount({ locked: locks.filter((l) => l === 'locked').length, disabled: locks.filter((l) => l === 'disabled').length, held: rows.filter((p) => p.heldSignIn).length })
  })

  // Just after the next hold or allowance ends the list is read again. Only a time still to come counts, so an
  // answer that goes on naming a past one (the two clocks differ) never makes the page ask in a loop.
  $effect(() => {
    const ends = (people ?? []).flatMap((p) => [p.lockedUntil, p.disabledUntil, p.allowedUntil]).filter((t) => ahead(t, now)).map((t) => Date.parse(t!))
    if (!ends.length) return
    const timer = setTimeout(
      () => {
        now = new Date().toISOString()
        void load(false)
      },
      // A timer takes at most 2^31 - 1 ms.
      Math.min(Math.max(0, Math.min(...ends) - Date.now()) + 1000, 2 ** 31 - 1),
    )
    return () => clearTimeout(timer)
  })

  const lockRank = { disabled: 0, held: 1, locked: 2 }
  /** The row's gravest hold in the notice's order among the kinds the line covers for it, or null. */
  function holdOf(p: Person, covers: HoldCover[]): keyof typeof lockRank | null {
    const has = (k: HoldCover['kind']) => covers.some((c) => c.username === p.username && c.kind === k)
    const lock = lockOf(p, now)
    if (lock === 'disabled' && has('disabled')) return 'disabled'
    if (p.heldSignIn && has('held')) return 'held'
    return lock === 'locked' && has('locked') ? 'locked' : null
  }
  $effect(() => {
    if (landing) untrack(() => void land(landing!))
  })
  /** The first held row, in the notice's order, comes into view with the focus on the button that lifts it. */
  async function land(covers: HoldCover[]) {
    onlanded()
    // The notice may be newer than a list already on the page.
    await (people === null ? firstLoad : load(false))
    if (!alive) return
    await tick()
    const held = (people ?? []).map((p) => ({ p, kind: holdOf(p, covers) })).filter((x) => x.kind !== null)
    const first = held.sort((a, b) => lockRank[a.kind!] - lockRank[b.kind!] || (a.p.username < b.p.username ? -1 : 1))[0]
    const li = first && [...(rootEl?.querySelectorAll<HTMLElement>('li[data-row]') ?? [])].find((el) => el.dataset.row === first.p.id)
    if (!li) return
    li.scrollIntoView?.({ block: 'center' })
    // Your own row has no button, and an open panel has taken its place: then the panel's field, or the row itself.
    ;(li.querySelector<HTMLElement>(`.hold button[data-verb="${first.kind === 'held' ? 'allow next sign-in' : 'unlock'}"]`) ?? li.querySelector<HTMLElement>('.you input') ?? li).focus({ preventScroll: true })
  }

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
    lifted = null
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
    const from = panel
    busy = true
    refusal = ''
    try {
      await go()
    } catch (err) {
      if (!alive) return
      if (gone(err)) notifySignedOut()
      else if (panel === from) refusal = sentence(err)
    } finally {
      busy = false
    }
    // The button was disabled while the request ran, which drops focus: a refusal leaves it in the form.
    if (refusal && alive && panel === from) {
      await tick()
      if (!rootEl?.contains(document.activeElement)) focusForm()
    }
  }

  /** Your second step, entered again: the typed code, or the passkey's answer. */
  const second = () => secondStep(byPasskey, code)
  const missingSecond = () => !byPasskey && !code.trim()

  /** POST reset-password with your password: the one-time code, shown in its sheet. */
  async function issueCode(id: string, who: string, shown: Panel | null) {
    const r = await sendJSON<{ username?: string; code?: string } | null>('POST', `/api/auth/users/${encodeURIComponent(id)}/reset-password`, { password })
    if (panel === shown) password = ''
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
        await issueCode(made.id, madeName, shown)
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

  /** Which second step the person has, as the row's pill says. */
  const secondOf = (p: Person) => (p.hasTOTP ? ' and authenticator app' : (p.passkeyCount ?? 0) > 0 ? ' and passkey' : '')

  /** Lifts a hold with your password. A wrong one empties the field; an account that is gone takes its panel and row with it. */
  async function lift(p: Person, verb: Lift) {
    if (!password) return refuse(ENTER_PASSWORD, passwordEl)
    const base = `/api/auth/users/${encodeURIComponent(p.id)}`
    const shown = panel
    const close = () => {
      if (panel !== shown) return
      password = ''
      panel = null
      reset()
    }
    let wrong = false
    await run(async () => {
      lifted = { id: p.id, text: '' }
      try {
        const answer = await sendJSON<{ allowedUntil?: string } | null>('POST', `${base}/${verb === 'unlock' ? 'unlock' : 'allow-sign-in'}`, { password })
        if (panel === shown) password = ''
        if (!alive) return
        void onchanged()
        const rows = await load()
        if (!alive) return
        notice = ''
        close()
        const after = rows ? rows.find((r) => r.id === p.id) : p
        if (!after) return
        if (verb === 'unlock') {
          lifted = { id: p.id, text: after.heldSignIn ? 'Unlocked. The held sign-in still has to be allowed.' : `Unlocked. ${p.username} can sign in now, with the password${secondOf(p)} they already have.` }
        } else {
          const until = answer?.allowedUntil ?? after.allowedUntil
          lifted = {
            id: p.id,
            text: `Allowed. ${p.username}’s next sign-in goes through from any browser or place${until ? ` until ${clock(until, now)}` : ''}, once. They sign in again themselves. After that, a new browser or country is held again.`,
            until,
          }
        }
      } catch (err) {
        if (statusOf(err) === 404) {
          if (!alive) return
          close()
          await load()
          return
        }
        wrong = statusOf(err) === 401 && kindOf(err) === 'invalid-credentials' && panel === shown
        if (wrong) password = ''
        throw err
      }
    })
    if (wrong && alive) passwordEl?.focus({ preventScroll: true })
  }

  async function submit(e: Event, p: Person, verb: Verb) {
    e.preventDefault()
    if (busy) return
    if (verb === 'unlock' || verb === 'allow next sign-in') return lift(p, verb)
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
        await issueCode(p.id, p.username, shown)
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
      if (panel === shown) {
        password = ''
        code = ''
      }
      if (!alive) return
      notice = ''
      if (panel === shown) {
        panel = null
        reset()
      }
      void onchanged()
      await load()
    })
  }

  async function done() {
    oneTime = null
    await tick()
    rootEl?.querySelector<HTMLElement>('button[data-add]')?.focus({ preventScroll: true })
  }

  const lead = (p: Person, verb: Verb) =>
    verb === 'unlock'
      ? `Unlock ${p.username}`
      : verb === 'allow next sign-in'
        ? `Allow ${p.username}’s next sign-in`
        : verb === 'make admin'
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

{#snippet hold(p: Person, verb: Lift, red: boolean, bold: string, rest: string)}
  <div class="hold" class:r={red}>
    <p class="why"><b>{bold}</b> {rest}</p>
    {#if p.username !== me && !(panel?.kind === 'verb' && panel.id === p.id && panel.verb === verb)}<button type="button" class="ghost" data-id={p.id} data-verb={verb} onclick={() => openPanel({ kind: 'verb', id: p.id, verb })}>{verb}</button>{/if}
  </div>
{/snippet}

{#snippet row(p: Person)}
  {@const mine = p.username === me}
  {@const lock = lockOf(p, now)}
  {@const note = p.heldSignIn}
  <div class="pr">
    <span
      ><span class="id"><span class="nm">{p.username}</span><span class="tg" class:a={p.role === 'admin'}>{p.role === 'admin' ? 'admin' : 'can only look'}</span>{#if p.hasTOTP}<span class="tg">authenticator app</span>{/if}{#if lock}<span class="tg h" class:r={lock === 'disabled'}>{lock === 'disabled' ? 'sign-in disabled' : 'locked out'}</span>{/if}{#if note}<span class="tg h">sign-in held</span>{/if}{#if ahead(p.allowedUntil, now)}<span class="tg a">allowed until {clock(p.allowedUntil!, now)}</span>{/if}</span
      ><span class="fx">{facts(p, mine)}</span></span
    >
    <span class="vb">
      {#if mine}
        <span class="said">{admins === 1 && p.role === 'admin' ? 'the only admin' : 'your account is in the menu, top right'}</span>
      {:else}
        {#each verbsOf(p) as v, i (v)}{#if i > 0}<span class="dt">·</span>{/if}<button type="button" class="lk" data-id={p.id} data-verb={v} onclick={() => openPanel({ kind: 'verb', id: p.id, verb: v })}>{v}</button>{/each}
      {/if}
    </span>
    {#if lock === 'disabled'}
      {@render hold(p, 'unlock', true, `Sign-in disabled until ${clock(p.disabledUntil!, now)}.`, `50 failed sign-ins in a row. ${p.username} cannot sign in with a password until then.`)}
    {:else if lock === 'locked'}
      {@render hold(p, 'unlock', false, `Locked out until ${clock(p.lockedUntil!, now)}.`, 'Too many failed sign-ins. It lifts itself then.')}
    {/if}
    {#if note}
      {@render hold(
        p,
        'allow next sign-in',
        false,
        `A sign-in was held at ${clock(note.at, now)}.`,
        `${browserName(note.userAgent).replace(/^an /, 'An ')}${fromCountry(note.country)}. ${p.sso && p.hasLocalPassword === false ? 'The SSO sign-in went through, then stopped here.' : 'Everything entered was right, then it stopped here.'}`,
      )}
    {/if}
    {#if lifted?.id === p.id}
      <p class="done" role="status">{#if lifted.text && !(lifted.until && !ahead(lifted.until, now))}<b>{lifted.text.slice(0, lifted.text.indexOf(' '))}</b>{lifted.text.slice(lifted.text.indexOf(' '))}{/if}</p>
    {/if}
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
        <li class:open={verb !== null} data-row={p.id} tabindex="-1">
          {@render row(p)}
          {#if verb}
            <div class="keys" role="presentation" onkeydown={panelKey}>
            <form class="frm2" novalidate aria-busy={busy} onsubmit={(e) => submit(e, p, verb)}>
              <div>
                <p class="lead">{lead(p, verb)}</p>
                {#if verb === 'make admin'}<p class="note">{ADMIN_NOTE}</p>
                {:else if verb === 'revoke admin'}<p class="note">{p.username} can only look after this, and is signed out everywhere.</p>
                {:else if verb === 'reset password'}<p class="note">{p.username} is signed out everywhere. {LETIN_NOTE}</p>
                {:else if verb === 'unlock'}<p class="note">Ends the lockout now. {p.username} signs in with the password{secondOf(p)} they already have.</p>
                {:else if verb === 'allow next sign-in'}<p class="note">Their next sign-in gets through from any browser or place, once, within ten minutes. They sign in again themselves.</p><p class="note">Do this only when you know the held sign-in was {p.username}.</p>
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
  li:focus {
    outline: none;
  }
  li:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }
  /* #189 (round 33): a hold is the notice's own look on the row, amber, or red for a disabled sign-in. */
  .tg.h {
    color: var(--now);
    border-color: color-mix(in srgb, var(--now) 60%, transparent);
    background: color-mix(in srgb, var(--now) 13%, transparent);
  }
  .tg.h.r {
    color: var(--alarm);
    border-color: color-mix(in srgb, var(--alarm) 65%, transparent);
    background: color-mix(in srgb, var(--alarm) 14%, transparent);
  }
  .hold {
    grid-column: 1 / -1;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 24px;
    margin-top: 11px;
    padding: 9px 12px 9px 17px;
    background: color-mix(in srgb, var(--now) 7%, transparent);
    border-top: 1px solid color-mix(in srgb, var(--now) 22%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--now) 22%, transparent);
  }
  .hold::before {
    content: '';
    position: absolute;
    left: 0;
    top: -1px;
    bottom: -1px;
    width: 3px;
    background: var(--now);
  }
  .hold.r {
    background: color-mix(in srgb, var(--alarm) 9%, transparent);
    border-color: color-mix(in srgb, var(--alarm) 30%, transparent);
  }
  .hold.r::before {
    background: var(--alarm);
  }
  .hold + .hold {
    margin-top: 6px;
  }
  .why,
  .done {
    margin: 0;
    max-width: 640px;
    font: 13px/1.5 var(--sans);
    color: var(--ink-2);
  }
  .why b,
  .done b {
    font-weight: 600;
    color: var(--ink);
  }
  .why b {
    margin-right: 4px;
  }
  .hold .ghost {
    color: var(--ink);
    border-color: color-mix(in srgb, var(--now) 60%, transparent);
  }
  .hold.r .ghost {
    border-color: color-mix(in srgb, var(--alarm) 65%, transparent);
  }
  .done {
    grid-column: 1 / -1;
  }
  .done:not(:empty) {
    margin-top: 8px;
  }
</style>
