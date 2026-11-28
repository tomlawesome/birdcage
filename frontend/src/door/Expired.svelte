<script lang="ts">
  // Session expired, over the dimmed dashboard: the timed-out session is
  // resumed with the password (or a passkey, when passkey sign-in is on),
  // keeping its original sign-in time.
  import { onMount, tick } from 'svelte'
  import { sendJSON } from '../lib/api'
  import type { SessionState } from '../lib/auth'
  import { CeremonyError, getAssertion } from '../lib/webauthn'
  import Alert from './Alert.svelte'
  import { ENTER_PASSWORD, FAILED, INCORRECT_PASSWORD, kindOf, statusOf, tooMany, type Message } from './messages'
  import { pressed, useMotion } from './motion'

  let {
    session,
    onresumed,
    onsignin,
  }: {
    session: SessionState
    /** Resumed. Busy until the promise it returns settles. */
    onresumed: () => void | Promise<void>
    /** Nothing to resume, or someone else: the full sign-in. */
    onsignin: () => void
  } = $props()

  let passkey = $state(false)
  let password = $state('')
  let busy = $state(false)
  let prompting = $state(false)
  let msg: Message | null = $state(null)
  let passwordEl: HTMLInputElement | undefined = $state()
  const motion = useMotion()

  onMount(() => passwordEl?.focus({ preventScroll: true }))

  function refused(err: unknown) {
    if (statusOf(err) === 401 && kindOf(err) === 'sign-in-required') onsignin()
    else if (statusOf(err) === 429) msg = tooMany(session.ssoAvailable)
    else msg = { text: FAILED }
  }

  async function submit(e: Event) {
    e.preventDefault()
    if (busy || passkey) return
    const button = pressed(e)
    if (!password) return void (msg = { text: ENTER_PASSWORD })
    busy = true
    msg = null
    motion.ask(button)
    try {
      await sendJSON('POST', '/api/auth/reauthenticate', { password })
      await onresumed()
      motion.answered()
    } catch (err) {
      if (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials') {
        msg = { text: INCORRECT_PASSWORD }
        password = ''
        motion.answered(err, passwordEl)
        await tick()
        passwordEl?.focus()
      } else {
        motion.answered(err)
        refused(err)
      }
    } finally {
      busy = false
    }
  }

  async function usePasskey(e: Event) {
    if (busy) return
    const button = pressed(e)
    busy = true
    msg = null
    try {
      const options = await sendJSON('POST', '/api/auth/login/passkey/begin')
      prompting = true
      const assertion = await getAssertion(options).finally(() => (prompting = false))
      // The wait for the person is over; now the server is asked.
      motion.ask(button)
      await sendJSON('POST', '/api/auth/reauthenticate', { assertion })
      await onresumed()
      motion.answered()
    } catch (err) {
      motion.answered(err)
      if (err instanceof CeremonyError) msg = { text: FAILED }
      else refused(err)
    } finally {
      busy = false
    }
  }

  /** Between the password and the passkey; the password field takes
   * focus when it comes back. */
  async function usePassword(yes: boolean) {
    passkey = !yes
    msg = null
    if (!yes) return
    await tick()
    passwordEl?.focus({ preventScroll: true })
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
</script>

<form class="f-expired f-wide" novalidate aria-busy={busy && !prompting} onsubmit={submit}>
  <h1>{passkey ? 'Use your passkey' : 'Session expired'}</h1>
  {#if !passkey}
    <p class="subtitle">Enter your password to continue.</p>
    {#if session.username}<p class="who">{session.username}</p>{/if}
    <label
      ><span class="sr-only">Password</span><input
        bind:this={passwordEl}
        bind:value={password}
        type="password"
        placeholder="password"
        autocomplete="current-password"
      /></label
    >
    <Alert {msg} />
    <button class="submit" disabled={busy}>Continue</button>
    {#if session.passkeys?.signIn}
      <button type="button" class="link" disabled={busy} onclick={() => usePassword(false)}>Use your passkey instead</button>
    {/if}
  {:else}
    <Alert {msg} />
    <button type="button" class="submit" disabled={busy} onclick={usePasskey}
      >{prompting ? 'Waiting…' : 'Use your passkey'}</button
    >
    <button type="button" class="link" disabled={busy} onclick={() => usePassword(true)}>Use your password instead</button>
  {/if}
  <button type="button" class="link" disabled={busy} onclick={someoneElse}>Sign in as someone else</button>
</form>
