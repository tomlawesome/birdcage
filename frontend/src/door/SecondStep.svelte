<script lang="ts">
  // Add a second step: choose a key, prove it works, keep the codes. Every
  // local-password account must hold one, so there is no skip or cancel;
  // the one way out is "Sign in as someone else". gauntlet holds a first factor and its ten recovery
  // codes until "I have saved these" confirms them (its #58).
  //
  // The recovery codes live in this component's memory only: never in
  // storage, the address or the log, and gone when the screen goes.
  import { onMount, tick } from 'svelte'
  import { sendJSON } from '../lib/api'
  import type { SessionState } from '../lib/auth'
  import { CeremonyError, createCredential } from '../lib/webauthn'
  import Alert from './Alert.svelte'
  import { drawQR } from './qr'
  import {
    ENTER_APP_CODE,
    ENTER_PASSWORD,
    FAILED,
    INCORRECT_CODE,
    INCORRECT_PASSWORD,
    kindOf,
    PASSKEY_BUSY,
    PASSKEY_ONLY_STUCK,
    PASSKEY_REFUSED,
    passkeyLine,
    SETUP_TIMED_OUT,
    SIGN_IN_AS_SOMEONE_ELSE,
    statusOf,
    TOO_MANY,
    type Message,
  } from './messages'
  import { pressed, useMotion } from './motion'

  let {
    session,
    password: held = '',
    onpassword,
    ondone,
    onsignin,
  }: {
    session: SessionState
    /** The password typed earlier in this visit, if the door holds one. */
    password?: string
    /** A password typed here, for the door to hold for this visit; ''
     * when the held one turned out wrong. */
    onpassword: (password: string) => void
    /** The factor is live (or the step must be read again): re-read the
     * session. Busy until the promise it returns settles. */
    ondone: () => void | Promise<void>
    /** Signed out: the full sign-in. */
    onsignin: () => void
  } = $props()

  type Key = 'totp' | 'passkey'
  type Stage = 'choose' | 'password' | 'prove-totp' | 'prove-passkey' | 'codes'
  let stage: Stage = $state('choose')
  let target: Key = $state('totp')

  const passkeyReady = $derived(session.passkeys?.status === 'ready')
  const totpOffered = $derived(!session.mustEnrolPasskey)
  const stuck = $derived(session.mustEnrolPasskey && !passkeyReady)

  let typed = $state('')
  let code = $state('')
  let name = $state('')
  let enrolment = $state<{ uri: string; secret: string } | null>(null)
  let codes: string[] = $state([])
  let copied = $state(false)
  let busy = $state(false)
  let prompting = $state(false)
  let msg: Message | null = $state(null)
  let fieldEl: HTMLInputElement | undefined = $state()
  let qrEl: HTMLCanvasElement | undefined = $state()
  const motion = useMotion()

  const secretGroups = $derived((enrolment?.secret ?? '').replace(/\s+/g, '').match(/.{1,4}/g)?.join(' ') ?? '')

  $effect(() => {
    if (qrEl && enrolment) drawQR(qrEl, enrolment.uri)
  })

  async function show(next: Stage) {
    await motion.swap(() => void (stage = next))
    await tick()
    fieldEl?.focus({ preventScroll: true })
  }
  onMount(() => fieldEl?.focus({ preventScroll: true }))

  /** Forget the held password and ask for it again. */
  function askPassword(for_: Key, why: Message | null) {
    held = ''
    onpassword('')
    typed = ''
    target = for_
    msg = why
    void show('password')
  }

  async function enrolTotp(pw: string) {
    const r = await sendJSON<{ uri: string; secret: string }>('POST', '/api/auth/totp/enrol', { password: pw })
    enrolment = { uri: r.uri, secret: r.secret }
    code = ''
  }

  function failed(err: unknown, key: Key) {
    if (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials') askPassword(key, { text: INCORRECT_PASSWORD })
    else if (statusOf(err) === 429) msg = { text: TOO_MANY }
    else if (statusOf(err) === 409) msg = { text: PASSKEY_BUSY }
    else msg = { text: FAILED }
  }

  async function someoneElse() {
    if (busy) return
    busy = true
    try {
      await sendJSON('POST', '/api/auth/logout')
    } catch {
      // Signed out or not, the full sign-in is what comes next.
    } finally {
      busy = false
    }
    onsignin()
  }

  async function pick(key: Key, e?: Event) {
    if (busy) return
    const button = e ? pressed(e) : null
    msg = null
    if (!held) return askPassword(key, null)
    if (key === 'passkey') return void show('prove-passkey')
    busy = true
    motion.ask(button)
    try {
      await enrolTotp(held)
      void show('prove-totp')
    } catch (err) {
      motion.answered(err)
      failed(err, 'totp')
    } finally {
      busy = false
    }
  }

  async function submitPassword(e: Event) {
    e.preventDefault()
    if (busy) return
    const button = pressed(e)
    if (!typed) return void (msg = { text: ENTER_PASSWORD })
    msg = null
    const pw = typed
    if (target === 'passkey') {
      held = pw
      onpassword(pw)
      return void show('prove-passkey')
    }
    busy = true
    motion.ask(button)
    try {
      await enrolTotp(pw)
      held = pw
      onpassword(pw)
      void show('prove-totp')
    } catch (err) {
      motion.answered(err, fieldEl)
      failed(err, 'totp')
    } finally {
      busy = false
    }
  }

  async function gotCodes(list: string[] | null | undefined) {
    if (Array.isArray(list) && list.length) {
      codes = list
      msg = null
      void show('codes')
    } else await ondone() // a later factor: live at once, no codes
  }

  async function confirmTotp(e: Event) {
    e.preventDefault()
    if (busy) return
    const button = pressed(e)
    if (!code) return void (msg = { text: ENTER_APP_CODE })
    busy = true
    msg = null
    motion.ask(button)
    try {
      const r = await sendJSON<{ recoveryCodes: string[] | null }>('POST', '/api/auth/totp/confirm', { code })
      await gotCodes(r.recoveryCodes)
      motion.answered()
    } catch (err) {
      motion.answered(err)
      if (statusOf(err) === 400) {
        msg = { text: INCORRECT_CODE }
        code = ''
        await tick()
        fieldEl?.focus()
      } else if (statusOf(err) === 401 && kindOf(err) === 'step-expired') {
        // The pending secret ran out: start the step again with a new one.
        try {
          await enrolTotp(held)
          code = ''
          msg = { text: SETUP_TIMED_OUT }
        } catch (again) {
          motion.answered(again)
          failed(again, 'totp')
        }
      } else failed(err, 'totp')
    } finally {
      busy = false
    }
  }

  async function addPasskey(e: Event) {
    e.preventDefault()
    if (busy) return
    const button = pressed(e)
    busy = true
    msg = null
    let finishing = false
    try {
      let options
      try {
        options = await sendJSON('POST', '/api/auth/passkeys/register/begin', { password: held })
      } catch (err) {
        // A passkey enrolment already under way for this account.
        if (statusOf(err) === 409) return void (msg = { text: PASSKEY_BUSY })
        throw err
      }
      prompting = true
      const credential = await createCredential(options).finally(() => (prompting = false))
      finishing = true
      // The wait for the person is over; now the server is asked.
      motion.ask(button)
      const r = await sendJSON<{ recoveryCodes: string[] | null }>('POST', '/api/auth/passkeys/register/finish', { credential, name })
      await gotCodes(r.recoveryCodes)
      motion.answered()
    } catch (err) {
      motion.answered(err)
      if (err instanceof CeremonyError) msg = { text: FAILED }
      // The browser's answer was refused: the next press begins afresh.
      else if (finishing && statusOf(err) === 400) msg = { text: PASSKEY_REFUSED }
      else failed(err, 'passkey')
    } finally {
      busy = false
    }
  }

  async function copyAll() {
    try {
      await navigator.clipboard.writeText(codes.join('\n'))
      copied = true
    } catch {
      copied = false
    }
  }

  function download() {
    const url = URL.createObjectURL(new Blob([codes.join('\n') + '\n'], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'birdcage-recovery-codes.txt'
    a.click()
    // Firefox can lose a download whose URL is revoked straight away.
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  async function saved(e: Event) {
    e.preventDefault()
    if (busy) return
    const button = pressed(e)
    busy = true
    msg = null
    motion.ask(button)
    try {
      await sendJSON('POST', '/api/auth/recovery-codes/confirm')
      codes = []
      await ondone()
      motion.answered()
    } catch (err) {
      motion.answered(err)
      if (statusOf(err) === 401 && kindOf(err) === 'step-expired') {
        // The hold ran out and the factor went with it: set it up again.
        codes = []
        enrolment = null
        void show('choose')
      } else if (statusOf(err) === 409) await ondone()
      else msg = { text: FAILED }
    } finally {
      busy = false
    }
  }
</script>

{#snippet out()}
  <button type="button" class="link" disabled={busy} onclick={someoneElse}>{SIGN_IN_AS_SOMEONE_ELSE}</button>
{/snippet}

{#if stage === 'choose'}
  <form class="f-choose f-wide" novalidate aria-busy={busy} onsubmit={(e) => e.preventDefault()}>
    <p class="thread"><b>choose</b> · prove it · keep the codes · enter</p>
    <h1>Add a second step</h1>
    <p class="subtitle">Every account needs one. Pick a key and prove it works.</p>
    {#if totpOffered}
      <button type="button" class="key" disabled={busy} onclick={(e) => pick('totp', e)}
        ><span class="g" aria-hidden="true">428<br />116</span>Authenticator app<i>set it up <span aria-hidden="true">▸</span></i><small>A code from your phone.</small></button
      >
    {/if}
    <button type="button" class="key" disabled={!passkeyReady || busy} onclick={() => pick('passkey')}
      ><span class="g" aria-hidden="true"
        ><svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"
          ><path
            d="M12 11v4a8 8 0 0 0 1 4M8.5 20a12 12 0 0 1-1-5v-4a4.5 4.5 0 0 1 9 0v3a12 12 0 0 0 .8 4.3M4.5 16.5a16 16 0 0 1-.5-4V11a8 8 0 0 1 13-6.2M20 11v2.5"
          /></svg
        ></span
      >Passkey<i>set it up <span aria-hidden="true">▸</span></i><small>{passkeyLine(session.passkeys?.status)}</small></button
    >
    <Alert msg={msg ?? (stuck ? { text: PASSKEY_ONLY_STUCK } : null)} />
    {@render out()}
  </form>
{:else if stage === 'password'}
  <form class="f-prove f-wide" novalidate aria-busy={busy} onsubmit={submitPassword}>
    <p class="thread">choose · <b>prove it</b> · keep the codes · enter</p>
    <label
      ><span class="sr-only">Password</span><input
        bind:this={fieldEl}
        bind:value={typed}
        type="password"
        placeholder="password"
        autocomplete="current-password"
      /></label
    >
    <Alert {msg} />
    <button class="submit" disabled={busy}>Continue</button>
    {@render out()}
  </form>
{:else if stage === 'prove-totp'}
  <form class="f-prove f-wide" novalidate aria-busy={busy} onsubmit={confirmTotp}>
    <p class="thread">choose · <b>prove it</b> · keep the codes · enter</p>
    <h1>Prove it works</h1>
    <p class="subtitle">Scan this with your authenticator app, then enter the code it shows.</p>
    <canvas class="qr" bind:this={qrEl} width="232" height="232" aria-label="QR code"></canvas>
    <span class="cap">Secret</span><span class="secret">{secretGroups}</span>
    <label
      ><span class="sr-only">Code from the app</span><input
        bind:this={fieldEl}
        bind:value={code}
        inputmode="numeric"
        maxlength="6"
        placeholder="6-digit code"
        autocomplete="one-time-code"
      /></label
    >
    <Alert {msg} />
    <button class="submit" disabled={busy}>Confirm</button>
    <p class="note">Confirming signs this account out everywhere else.</p>
    {#if passkeyReady}
      <button type="button" class="link" disabled={busy} onclick={() => ((msg = null), show('prove-passkey'))}>Use a passkey instead</button>
    {/if}
    {@render out()}
  </form>
{:else if stage === 'prove-passkey'}
  <form class="f-prove f-wide" novalidate aria-busy={busy && !prompting} onsubmit={addPasskey}>
    <p class="thread">choose · <b>prove it</b> · keep the codes · enter</p>
    <h1>Prove it works</h1>
    <p class="subtitle">Name this passkey. Your browser asks for the fingerprint, face or PIN.</p>
    <label><span class="sr-only">Passkey name</span><input bind:this={fieldEl} bind:value={name} placeholder="name" autocomplete="off" /></label>
    <Alert {msg} />
    <button class="submit" disabled={busy}>{prompting ? 'Waiting…' : 'Add passkey'}</button>
    {#if totpOffered}
      <button type="button" class="link" disabled={busy} onclick={(e) => ((msg = null), pick('totp', e))}>Use an authenticator app instead</button>
    {/if}
    {@render out()}
  </form>
{:else}
  <form class="f-codes f-wide" novalidate aria-busy={busy} onsubmit={saved}>
    <p class="thread">choose · prove it · <b>keep the codes</b> · enter</p>
    <h1>Keep the codes</h1>
    <p class="subtitle">Ten recovery codes. Each works once in place of your second step. They are not shown again.</p>
    <div class="grid">
      {#each codes as c, i (i)}<span>{c}</span>{/each}
    </div>
    <div class="row">
      <button type="button" class="ghost" onclick={copyAll}>{copied ? 'Copied' : 'Copy all'}</button><button
        type="button"
        class="ghost"
        onclick={download}>Download</button
      >
    </div>
    <Alert {msg} />
    <button class="submit" disabled={busy}>I have saved these</button>
  </form>
{/if}
