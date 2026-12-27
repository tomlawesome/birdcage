<script lang="ts">
  // The escape code (#189, round 33): birdcage's log has a one-time code
  // for a lone admin whose sign-in was held, and this is where it goes.
  // The held browser's own cookie ties the code to it. After an SSO hold
  // no code was written, so there is no field, only what to do instead.
  //
  // The code lives in this component's memory only: never in storage,
  // the address or the log, and gone when the screen goes.
  import { onMount, tick } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { readLoginReply } from '../lib/auth'
  import Alert from './Alert.svelte'
  import {
    BACK_TO_SIGN_IN,
    ENTER_ESCAPE_CODE,
    ESCAPE_HEADING,
    ESCAPE_WHY,
    ESCAPE_WHY_SSO,
    FAILED,
    INCORRECT_CODE,
    kindOf,
    SIGN_IN_WITH_CODE,
    statusOf,
    tooMany,
    type Message,
  } from './messages'
  import { pressed, useMotion } from './motion'

  let {
    sso,
    ssoAvailable,
    onaccount,
    ontimedout,
    onsignin,
  }: {
    /** The held sign-in came by SSO: no code exists. */
    sso: boolean
    ssoAvailable: boolean
    /** Signed in. Busy until the promise it returns settles. */
    onaccount: () => void | Promise<void>
    /** The code is too old or already used: sign in again from the start. */
    ontimedout: () => void
    onsignin: () => void
  } = $props()

  let code = $state('')
  let busy = $state(false)
  let msg: Message | null = $state(null)
  let codeEl: HTMLInputElement | undefined = $state()
  let headingEl: HTMLHeadingElement | undefined = $state()
  const motion = useMotion()

  // The field's description says where the code is; with no field, the
  // heading takes focus, so a screen reader has the screen either way.
  onMount(() => (codeEl ?? headingEl)?.focus({ preventScroll: true }))

  async function submit(e: Event) {
    e.preventDefault()
    if (busy || sso) return
    const button = pressed(e)
    if (!code) return void (msg = { text: ENTER_ESCAPE_CODE })
    busy = true
    msg = null
    motion.ask(button)
    try {
      const reply = readLoginReply(await sendJSON('POST', '/api/auth/login/escape', { code }))
      if (reply.kind === 'account') await onaccount()
      else msg = { text: FAILED }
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
        if (statusOf(err) === 401 && kindOf(err) === 'step-expired') ontimedout()
        else msg = statusOf(err) === 429 ? tooMany(ssoAvailable) : { text: FAILED }
      }
    } finally {
      busy = false
    }
  }
</script>

<form class="f-wide" novalidate aria-busy={busy} onsubmit={submit}>
  <h1 bind:this={headingEl} tabindex="-1">{ESCAPE_HEADING}</h1>
  <p class="subtitle" id="door-escape-why">{sso ? ESCAPE_WHY_SSO : ESCAPE_WHY}</p>
  {#if !sso}
    <label
      ><span class="sr-only">escape code</span><input
        bind:this={codeEl}
        bind:value={code}
        class="code-field escape-field"
        placeholder="escape code"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        aria-describedby="door-escape-why"
      /></label
    >
    <Alert {msg} />
    <button class="submit" disabled={busy}>{SIGN_IN_WITH_CODE}</button>
  {/if}
  <button type="button" class="link" disabled={busy} onclick={onsignin}>{BACK_TO_SIGN_IN}</button>
</form>
