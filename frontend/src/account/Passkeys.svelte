<script lang="ts">
  // The Passkeys sheet (#276 slice 2, round 28, scenes passkey-none to
  // passkey-remove-last): the list, `+ add passkey` and `rename` and `remove`. Remove asks
  // for the password in a panel under the list; adding asks for a name too,
  // and not for the password when it was typed in the last five minutes.
  import { onDestroy, onMount, tick } from 'svelte'
  import { getJSON, sendJSON } from '../lib/api'
  import { CeremonyError, createCredential } from '../lib/webauthn'
  import { detailOf, ENTER_PASSWORD, INCORRECT_PASSWORD, kindOf, PASSKEY_REFUSED, statusOf, TOO_MANY } from '../door/messages'
  import { ago, dayMonth } from './dates'
  import Field from './Field.svelte'
  import Codes from './Codes.svelte'
  import { reasonSentence } from './reason'
  import { CONFLICT, PASSKEY_DROPPED, NO_PASSKEYS, PASSKEY_KEEPS_ADMIN_IN, PASSKEY_NOT_MADE, PASSKEYS_NOT_LOADED, REMOVE_LAST_LEAD, SECOND_FAILED } from './messages'
  import Sheet from './Sheet.svelte'

  interface Passkey {
    id: string
    name: string
    createdAt: string
    lastUsedAt?: string | null
  }

  let {
    hasTOTP,
    canAdd,
    fresh,
    onclose,
    onchanged,
    onsignedout,
    oncodes,
  }: {
    hasTOTP: boolean
    /** The server can make passkeys here (status ready); otherwise the sheet only lists and removes. */
    canAdd: boolean
    /** The password was typed in the last five minutes (session.passwordFresh). */
    fresh: boolean
    onclose: () => void
    /** The account's second steps changed: read the session again. */
    onchanged: () => void
    /** Removing the last second step ended this session. */
    onsignedout: () => void
    /** The foot's `new recovery codes…`. */
    oncodes: () => void
  } = $props()

  // The ten codes of an account's first second step, on hold until saved.
  let codes = $state<string[]>([])
  let submitEl: HTMLButtonElement | undefined = $state()
  let list = $state<Passkey[] | null>(null)
  let pending = $state(false)
  let loadFailed = $state(false)
  // What is open under the list: nothing, the add form, or one passkey's remove form.
  let panel = $state<{ kind: 'add' } | { kind: 'remove'; id: string } | { kind: 'rename'; id: string } | null>(null)
  let name = $state('')
  let password = $state('')
  // svelte-ignore state_referenced_locally
  let askPassword = $state(!fresh)
  let busy = $state(false)
  let refusal = $state('')
  let nameEl: HTMLInputElement | undefined = $state()
  let passwordEl: HTMLInputElement | undefined = $state()
  let open = true
  onDestroy(() => (open = false))

  async function load() {
    try {
      const rows = await getJSON<Passkey[] | null>('/api/auth/passkeys')
      if (!open) return
      list = rows ?? []
      loadFailed = false
    } catch {
      if (open) loadFailed = true
    }
  }
  onMount(load)

  const lastRemoved = $derived(!hasTOTP && (list?.length ?? 0) <= 1)

  async function openPanel(next: NonNullable<typeof panel>) {
    panel = next
    name = next.kind === 'rename' ? (list?.find((p) => p.id === next.id)?.name ?? '') : ''
    password = ''
    refusal = ''
    askPassword = next.kind === 'remove' ? true : !fresh
    await tick()
    ;(next.kind === 'remove' ? passwordEl : nameEl)?.focus({ preventScroll: true })
  }
  function closePanel() {
    panel = null
    refusal = ''
  }

  function refuse(text: string, at?: HTMLInputElement) {
    refusal = text
    if (at) at.focus({ preventScroll: true })
    // With no field to go back to, focus stays on the button that was pressed.
    else void tick().then(() => submitEl?.focus({ preventScroll: true }))
  }
  /** The password's refusals, shared by both forms; true when handled. */
  function passwordRefusal(err: unknown): boolean {
    if (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials') refuse(INCORRECT_PASSWORD, passwordEl)
    else if (statusOf(err) === 429) refuse(TOO_MANY, passwordEl)
    else return false
    return true
  }

  async function add(e: Event) {
    e.preventDefault()
    if (busy) return
    if (askPassword && !password) return refuse(ENTER_PASSWORD, passwordEl)
    busy = true
    refusal = ''
    let finishing = false
    try {
      const options = await sendJSON('POST', '/api/auth/passkeys/register/begin', askPassword ? { password } : undefined)
      const credential = await createCredential(options)
      // The sheet closed while the browser's prompt was up: nothing is sent.
      if (!open) return
      finishing = true
      const r = await sendJSON<{ recoveryCodes?: string[] | null; pendingConfirmation?: boolean }>('POST', '/api/auth/passkeys/register/finish', {
        credential,
        name: name.trim(),
      })
      password = ''
      if (!open) return
      closePanel()
      if (Array.isArray(r?.recoveryCodes) && r.recoveryCodes.length) {
        codes = r.recoveryCodes
        pending = r.pendingConfirmation === true
        return
      }
      await load()
      onchanged()
    } catch (err) {
      if (!open) return
      if (err instanceof CeremonyError) refuse(PASSKEY_NOT_MADE)
      else if (statusOf(err) === 401 && kindOf(err) === 'password-required') {
        // The five minutes ran out: the name stays, the password is asked.
        askPassword = true
        await tick()
        passwordEl?.focus({ preventScroll: true })
      } else if (passwordRefusal(err)) {
        // handled
      } else if (statusOf(err) === 409) refuse(CONFLICT)
      else if (finishing && statusOf(err) === 400) {
        // A name the server will not keep says so; any other 400 is the browser's credential.
        const why = detailOf(err)
        if (/name/i.test(why)) refuse(reasonSentence(why), nameEl)
        else refuse(PASSKEY_REFUSED, nameEl)
      }
      else refuse(SECOND_FAILED)
    } finally {
      busy = false
    }
  }

  async function rename(e: Event, id: string) {
    e.preventDefault()
    if (busy) return
    busy = true
    refusal = ''
    try {
      await sendJSON('PATCH', `/api/auth/passkeys/${encodeURIComponent(id)}`, { name: name.trim() })
      if (!open) return
      closePanel()
      await load()
    } catch (err) {
      if (!open) return
      // A name the server will not keep says so; anything else is the general refusal.
      const why = statusOf(err) === 400 ? detailOf(err) : ''
      if (/name/i.test(why)) refuse(reasonSentence(why), nameEl)
      else refuse(SECOND_FAILED)
    } finally {
      busy = false
    }
  }

  async function remove(e: Event, id: string) {
    e.preventDefault()
    if (busy) return
    if (!password) return refuse(ENTER_PASSWORD, passwordEl)
    busy = true
    refusal = ''
    try {
      const r = await sendJSON<{ signedOut?: boolean }>('DELETE', `/api/auth/passkeys/${encodeURIComponent(id)}`, { password })
      password = ''
      if (!open) return
      if (r?.signedOut) return onsignedout()
      closePanel()
      await load()
      onchanged()
    } catch (err) {
      if (!open) return
      if (!passwordRefusal(err)) refuse(statusOf(err) === 409 ? PASSKEY_KEEPS_ADMIN_IN : SECOND_FAILED)
    } finally {
      busy = false
    }
  }

  const facts = (p: Passkey) => `added ${dayMonth(p.createdAt)} · ${p.lastUsedAt ? `last used ${ago(p.lastUsedAt)}` : 'never used'}`
</script>

{#snippet passwordField()}
  <Field label="Password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
{/snippet}

{#snippet row(p: Passkey)}
  <div class="pk">
    <span><span class="nm">{p.name}</span><span class="fx">{facts(p)}</span></span>
    <span><button type="button" class="lk" disabled={busy} onclick={() => openPanel({ kind: 'rename', id: p.id })}>rename</button><span class="dt">·</span><button type="button" class="lk" disabled={busy} onclick={() => openPanel({ kind: 'remove', id: p.id })}>remove</button></span>
  </div>
{/snippet}

<Sheet title={codes.length ? 'Recovery codes' : 'Passkeys'} {onclose} closable={codes.length === 0}>
  {#if codes.length}
    <Codes
      {codes}
      {pending}
      onsaved={() => {
        codes = []
        void load()
        onchanged()
      }}
      onexpired={async () => {
        codes = []
        void load()
        onchanged()
        // The hold ran out and the passkey went with it: the add form opens again, saying so.
        await openPanel({ kind: 'add' })
        refusal = PASSKEY_DROPPED
      }}
    />
  {:else}
  <div class="pkl">
    {#if list === null}
      {#if loadFailed}
        <div class="pk none"><span class="fx" role="alert">{PASSKEYS_NOT_LOADED}</span></div>
      {/if}
    {:else}
      {#each list as p (p.id)}
        {#if panel?.kind === 'remove' && panel.id === p.id}
          <div class="open">
            {@render row(p)}
            <form class="frm" novalidate aria-busy={busy} onsubmit={(e) => remove(e, p.id)}>
              {#if lastRemoved}<p class="lead">{REMOVE_LAST_LEAD}</p>{/if}
              {@render passwordField()}
              {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
              <div class="do">
                <button type="button" class="lk" onclick={closePanel}>cancel</button>
                <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Remove passkey</button>
              </div>
            </form>
          </div>
        {:else if panel?.kind === 'rename' && panel.id === p.id}
          <div class="open">
            {@render row(p)}
            <form class="frm" novalidate aria-busy={busy} onsubmit={(e) => rename(e, p.id)}>
              <Field label="Name" bind:el={nameEl} bind:value={name} oninput={() => (refusal = '')} />
              {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
              <div class="do">
                <button type="button" class="lk" onclick={closePanel}>cancel</button>
                <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Rename</button>
              </div>
            </form>
          </div>
        {:else}
          {@render row(p)}
        {/if}
      {:else}
        <div class="pk none"><span class="fx">{NO_PASSKEYS}</span></div>
      {/each}
    {/if}
  </div>

  {#if panel?.kind === 'add'}
    <div class="open new">
      <form class="frm" novalidate aria-busy={busy} onsubmit={add}>
        <Field label="Name" bind:el={nameEl} bind:value={name} oninput={() => (refusal = '')} />
        {#if askPassword}{@render passwordField()}{/if}
        {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
        <div class="do">
          <button type="button" class="lk" onclick={closePanel}>cancel</button>
          <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Add passkey</button>
        </div>
      </form>
    </div>
  {:else if canAdd}
    <div class="addrow"><button type="button" class="lk" disabled={list === null} onclick={() => openPanel({ kind: 'add' })}>+ add passkey</button></div>
  {/if}

  <div class="sfoot">
    <span>Authenticator app: <b>{hasTOTP ? 'on' : 'off'}</b></span>
    <button type="button" class="lk" onclick={oncodes}>new recovery codes…</button>
  </div>
  {/if}
</Sheet>
