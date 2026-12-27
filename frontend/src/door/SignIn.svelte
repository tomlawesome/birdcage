<script lang="ts">
  // Sign in (ADR-0017 decision 1): two underlined fields, the outlined
  // pill, then `or` and the SSO link when SSO is configured. After a held
  // sign-in (#189) the same form stands under what happened and what to
  // do; signing in again from there is a normal sign-in.
  import { onMount, tick } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { readLoginReply } from '../lib/auth'
  import Alert from './Alert.svelte'
  import {
    ASK_AN_ADMIN,
    ENTER_ACCOUNT,
    ENTER_PASSWORD,
    FAILED,
    HAVE_ESCAPE_CODE,
    HELD_HEADING,
    HELD_WHY,
    HELD_WHY_SSO,
    isHeld,
    kindOf,
    statusOf,
    tooMany,
    type Message,
  } from './messages'
  import { pressed, useMotion } from './motion'

  let {
    ssoAvailable,
    notice = null,
    hold = null,
    onaccount,
    onsecondfactor,
    onheld,
    onescape,
  }: {
    ssoAvailable: boolean
    /** A message carried in from elsewhere (an SSO error, a timed-out step). */
    notice?: Message | null
    /** The last sign-in was held, and how it was made. */
    hold?: 'password' | 'sso' | null
    /** Signed in by the password: the password, for a second step owed
     * next. Busy until the promise it returns settles. */
    onaccount: (password: string) => void | Promise<void>
    onsecondfactor: (methods: string[], password: string) => void
    /** The password was right and the sign-in was held. */
    onheld: () => void
    /** To the escape-code screen. */
    onescape: () => void
  } = $props()

  let username = $state('')
  let password = $state('')
  let busy = $state(false)
  let msg: Message | null = $state(null)
  let accountEl: HTMLInputElement | undefined = $state()
  let passwordEl: HTMLInputElement | undefined = $state()
  const motion = useMotion()

  // door.js focuses the password; with no account typed yet, the account.
  // After a held sign-in its description is what happened and what to do,
  // so a screen reader says so on arrival.
  onMount(() => accountEl?.focus({ preventScroll: true }))

  async function submit(e: Event) {
    e.preventDefault()
    if (busy) return
    const button = pressed(e)
    notice = null
    if (!username) return void (msg = { text: ENTER_ACCOUNT })
    if (!password) return void (msg = { text: ENTER_PASSWORD })
    busy = true
    msg = null
    motion.ask(button)
    try {
      const reply = readLoginReply(await sendJSON('POST', '/api/auth/login', { username, password }))
      if (reply.kind === 'account') await onaccount(password)
      else if (reply.kind === 'secondFactor') onsecondfactor(reply.methods, password)
      // A confirmation code (#189) is not built yet.
      else msg = { text: FAILED }
      motion.answered()
    } catch (err) {
      if (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials') {
        // The same words whether or not the account exists.
        msg = { text: 'Incorrect account or password.' }
        password = ''
        motion.answered(err, passwordEl)
        await tick()
        passwordEl?.focus()
      } else if (isHeld(err)) {
        motion.answered(err)
        onheld()
      } else {
        msg = statusOf(err) === 429 ? tooMany(ssoAvailable) : { text: FAILED }
        motion.answered(err)
      }
    } finally {
      busy = false
    }
  }
</script>

<form class={hold ? 'f-wide f-held' : 'f-signin'} novalidate aria-busy={busy} onsubmit={submit}>
  {#if hold}
    <h1>{HELD_HEADING}</h1>
    <p class="subtitle" id="door-held-why">{hold === 'sso' ? HELD_WHY_SSO : HELD_WHY}</p>
    <p class="subtitle" id="door-held-next">{ASK_AN_ADMIN}</p>
  {/if}
  <!-- Above the form: an SSO refusal, or a code step that timed out. -->
  <Alert msg={notice} />
  <label
    ><span class="sr-only">Account</span><input
      bind:this={accountEl}
      bind:value={username}
      placeholder="account"
      autocomplete="username"
      aria-describedby={hold ? 'door-held-why door-held-next' : undefined}
    /></label
  >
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
  <button class="submit" disabled={busy}>Enter</button>
  {#if ssoAvailable}
    <div class="divider"><span>or</span></div>
    <a class="sso" href="/api/auth/oidc/login">Sign in with SSO</a>
  {/if}
  {#if hold}
    <button type="button" class="link" disabled={busy} onclick={onescape}>{HAVE_ESCAPE_CODE}</button>
  {/if}
</form>
