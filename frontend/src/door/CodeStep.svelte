<script lang="ts">
  // The second step of a sign-in: an authenticator code, a recovery
  // code or a passkey, whichever the server listed (a recovery code is
  // always accepted). Switching between them is this screen's own state;
  // the pending-login cookie carries the sign-in whichever is used.
  import { onMount, tick, untrack } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { readLoginReply } from '../lib/auth'
  import { CeremonyError, getAssertion } from '../lib/webauthn'
  import Alert from './Alert.svelte'
  import {
    ENTER_APP_CODE,
    ENTER_RECOVERY_CODE,
    FAILED,
    HAVE_ESCAPE_CODE,
    INCORRECT_CODE,
    isHeld,
    kindOf,
    NO_PASSKEY,
    PROVE_HEADING,
    PROVE_WHY,
    PROVE_WHY_SSO,
    statusOf,
    TOO_MANY,
    type Message,
  } from './messages'
  import { pressed, useMotion } from './motion'

  let {
    methods,
    ssoProve = false,
    onaccount,
    ontimedout,
    onheld,
    onescape,
  }: {
    methods: string[]
    /** An SSO sign-in that owes a passkey (?prove=1): straight to it. */
    ssoProve?: boolean
    /** Signed in. Busy until the promise it returns settles. */
    onaccount: () => void | Promise<void>
    /** The pending login is gone: sign in again from the start. */
    ontimedout: () => void
    /** Everything was right and the sign-in was held. */
    onheld: () => void
    /** To the escape-code screen. */
    onescape: () => void
  } = $props()

  type Mode = 'totp' | 'recovery' | 'passkey'
  const hasTotp = $derived(methods.includes('totp'))
  const hasPasskey = $derived(methods.includes('passkey'))
  let mode: Mode = $state(untrack(() => (ssoProve ? 'passkey' : methods.includes('totp') ? 'totp' : methods.includes('passkey') ? 'passkey' : 'recovery')))
  // A sign-in held for a passkey after its code or after SSO (`prove`):
  // finished with the prove routes. Without the passkey, an admin or the
  // escape code is the way; no other second step is offered.
  let prove = $state(untrack(() => ssoProve))

  let code = $state('')
  let busy = $state(false)
  let prompting = $state(false)
  let msg: Message | null = $state(null)
  let codeEl: HTMLInputElement | undefined = $state()
  let headingEl: HTMLHeadingElement | undefined = $state()
  const motion = useMotion()

  const subtitle = $derived(
    prove
      ? ssoProve
        ? PROVE_WHY_SSO
        : PROVE_WHY
      : mode === 'passkey'
        ? 'Your password was right. Use your passkey to finish signing in.'
        : mode === 'recovery'
          ? 'Your password was right. Enter one of your recovery codes to finish signing in.'
          : 'Your password was right. Enter the current code from your authenticator app to finish signing in.',
  )

  // Proving it has no field: the heading takes focus, so a screen reader
  // hears where it is.
  onMount(() => (prove ? headingEl : codeEl)?.focus({ preventScroll: true }))

  async function switchTo(next: Mode) {
    mode = next
    msg = null
    code = ''
    await tick()
    codeEl?.focus({ preventScroll: true })
  }

  function refused(err: unknown) {
    if (statusOf(err) === 401 && kindOf(err) === 'step-expired') ontimedout()
    else if (isHeld(err)) onheld()
    else if (statusOf(err) === 429) msg = { text: TOO_MANY }
    else msg = { text: FAILED }
  }

  async function submitCode(e: Event) {
    e.preventDefault()
    if (busy || mode === 'passkey') return
    const button = pressed(e)
    if (!code) return void (msg = { text: mode === 'recovery' ? ENTER_RECOVERY_CODE : ENTER_APP_CODE })
    busy = true
    msg = null
    motion.ask(button)
    try {
      const reply = readLoginReply(await sendJSON('POST', '/api/auth/login/factor', { code }))
      if (reply.kind === 'account') await onaccount()
      else if (reply.kind === 'prove') {
        prove = true
        mode = 'passkey'
        code = ''
        await tick()
        headingEl?.focus({ preventScroll: true })
      } else msg = { text: FAILED }
      motion.answered()
    } catch (err) {
      if (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials') {
        msg = { text: INCORRECT_CODE }
        code = ''
        motion.answered(err, codeEl)
        await tick()
        codeEl?.focus()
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
    const [begin, finish] = prove ? ['/api/auth/login/prove/begin', '/api/auth/login/prove'] : ['/api/auth/login/factor/begin', '/api/auth/login/factor']
    let finishing = false
    try {
      const options = await sendJSON('POST', begin)
      prompting = true
      const assertion = await getAssertion(options).finally(() => (prompting = false))
      finishing = true
      // The wait for the person is over; now the server is asked.
      motion.ask(button)
      const reply = readLoginReply(await sendJSON('POST', finish, { assertion }))
      if (reply.kind === 'account') await onaccount()
      else msg = { text: FAILED }
      motion.answered()
    } catch (err) {
      motion.answered(err)
      // A cancelled prompt, or a refused or dead ceremony at the finish:
      // the next press begins a fresh one. A pending login that has gone
      // says so at begin, and that is the timed-out case.
      if (err instanceof CeremonyError || (finishing && statusOf(err) === 401)) msg = { text: FAILED }
      else refused(err)
    } finally {
      busy = false
    }
  }
</script>

<form class="f-code" novalidate aria-busy={busy && !prompting} onsubmit={submitCode}>
  <h1 bind:this={headingEl} tabindex="-1">{prove ? PROVE_HEADING : mode === 'passkey' ? 'Use your passkey' : 'Enter your code'}</h1>
  <p class="subtitle">{subtitle}</p>
  {#if mode === 'passkey'}
    <Alert {msg} />
    <button type="button" class="submit" disabled={busy} onclick={usePasskey}
      >{prompting ? 'Waiting…' : 'Use your passkey'}</button
    >
  {:else}
    <label
      ><span class="sr-only">{mode === 'recovery' ? 'Recovery code' : 'Code'}</span><input
        bind:this={codeEl}
        bind:value={code}
        class:code-field={mode === 'totp'}
        inputmode={mode === 'totp' ? 'numeric' : 'text'}
        maxlength={mode === 'totp' ? 6 : undefined}
        placeholder={mode === 'recovery' ? 'recovery code' : '6-digit code'}
        autocomplete="one-time-code"
      /></label
    >
    <Alert {msg} />
    <button class="submit" disabled={busy}>Continue</button>
  {/if}
  {#if prove}
    <p class="aside">{NO_PASSKEY}</p>
    <button type="button" class="link" disabled={busy} onclick={onescape}>{HAVE_ESCAPE_CODE}</button>
  {:else}
    {#if mode !== 'passkey' && hasPasskey}
      <button type="button" class="link" disabled={busy} onclick={() => switchTo('passkey')}>Use your passkey instead</button>
    {/if}
    {#if mode !== 'totp' && hasTotp}
      <button type="button" class="link" disabled={busy} onclick={() => switchTo('totp')}>Use your authenticator app instead</button>
    {/if}
    {#if mode !== 'recovery'}
      <button type="button" class="link" disabled={busy} onclick={() => switchTo('recovery')}>Use a recovery code instead</button>
    {/if}
  {/if}
</form>
