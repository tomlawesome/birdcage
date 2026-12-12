<script lang="ts">
  // The authenticator app (#276 slice 2, round 28): set it up (the password
  // unless it was typed in the last five minutes, then a QR and a typed
  // code, then the ten codes when this is the first second step), or turn it
  // off. One sheet whose title follows the step.
  import { onDestroy, onMount, tick } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { drawQR } from '../door/qr'
  import { ENTER_APP_CODE, ENTER_PASSWORD, INCORRECT_CODE, INCORRECT_PASSWORD, kindOf, SETUP_TIMED_OUT, statusOf, TOO_MANY } from '../door/messages'
  import Codes from './Codes.svelte'
  import Field from './Field.svelte'
  import { AUTH_OFF_LAST_LEAD, AUTH_OFF_LEAD, CONFLICT, SECOND_FAILED, STARTING, TOTP_LEAD, TOTP_NOTE } from './messages'
  import Sheet from './Sheet.svelte'

  let {
    on,
    fresh,
    passkeys,
    onclose,
    onchanged,
    onsignedout,
  }: {
    /** The account has an authenticator app now: the sheet turns it off. */
    on: boolean
    /** The password was typed in the last five minutes (session.passwordFresh). */
    fresh: boolean
    /** How many passkeys the account holds, for the turn-off sentence. */
    passkeys: number
    onclose: () => void
    /** The account's second steps changed: read the session again. */
    onchanged: () => void
    /** Turning it off ended this session. */
    onsignedout: () => void
  } = $props()

  type Stage = 'password' | 'wait' | 'qr' | 'codes' | 'off'
  // svelte-ignore state_referenced_locally
  let stage = $state<Stage>(on ? 'off' : fresh ? 'wait' : 'password')
  let password = $state('')
  let held = ''
  let code = $state('')
  let enrolment = $state<{ uri: string; secret: string } | null>(null)
  let codes = $state<string[]>([])
  let pending = $state(false)
  let busy = $state(false)
  let refusal = $state('')
  let passwordEl: HTMLInputElement | undefined = $state()
  let codeEl: HTMLInputElement | undefined = $state()
  let qrEl: HTMLCanvasElement | undefined = $state()
  let submitEl: HTMLButtonElement | undefined = $state()
  let open = true
  onDestroy(() => (open = false))

  const title = $derived(
    stage === 'password' ? 'Set up authenticator app' : stage === 'off' ? 'Turn off authenticator app' : stage === 'codes' ? 'Recovery codes' : 'Authenticator app',
  )
  const secretGroups = $derived((enrolment?.secret ?? '').replace(/\s+/g, '').match(/.{1,4}/g)?.join(' ') ?? '')

  $effect(() => {
    if (qrEl && enrolment) drawQR(qrEl, enrolment.uri)
  })

  async function show(next: Stage) {
    stage = next
    await tick()
    ;(next === 'qr' ? codeEl : passwordEl)?.focus({ preventScroll: true })
  }

  function refuseWith(text: string, at?: HTMLInputElement) {
    refusal = text
    // With no field to go back to, focus stays on the button that was pressed.
    if (at) at.focus({ preventScroll: true })
    else void tick().then(() => submitEl?.focus({ preventScroll: true }))
  }

  /** The password step's refusals; true when handled. */
  function passwordRefusal(err: unknown): boolean {
    if (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials') refuseWith(INCORRECT_PASSWORD, passwordEl)
    else if (statusOf(err) === 429) refuseWith(TOO_MANY, passwordEl)
    else return false
    return true
  }

  async function enrol(pw: string | undefined) {
    const r = await sendJSON<{ uri: string; secret: string }>('POST', '/api/auth/totp/enrol', pw === undefined ? undefined : { password: pw })
    if (!open) return
    enrolment = { uri: r.uri, secret: r.secret }
    held = pw ?? ''
    password = ''
    code = ''
    refusal = ''
    await show('qr')
  }

  // Signed in with the password a moment ago: no password asked, unless the
  // server says the window has closed.
  onMount(async () => {
    if (stage === 'password') return void passwordEl?.focus({ preventScroll: true })
    if (stage === 'off') return void passwordEl?.focus({ preventScroll: true })
    try {
      await enrol(undefined)
    } catch (err) {
      if (!open) return
      if (statusOf(err) === 401 && kindOf(err) === 'password-required') await show('password')
      else {
        await show('password')
        refusal = statusOf(err) === 409 ? CONFLICT : statusOf(err) === 429 ? TOO_MANY : SECOND_FAILED
      }
    }
  })

  async function submitPassword(e: Event) {
    e.preventDefault()
    if (busy) return
    if (!password) return refuseWith(ENTER_PASSWORD, passwordEl)
    busy = true
    refusal = ''
    try {
      await enrol(password)
    } catch (err) {
      if (!open) return
      if (!passwordRefusal(err)) refuseWith(statusOf(err) === 409 ? CONFLICT : SECOND_FAILED)
    } finally {
      busy = false
    }
  }

  async function confirm(e: Event) {
    e.preventDefault()
    if (busy) return
    if (!code.trim()) return refuseWith(ENTER_APP_CODE, codeEl)
    busy = true
    refusal = ''
    try {
      const r = await sendJSON<{ recoveryCodes?: string[] | null; pendingConfirmation?: boolean }>('POST', '/api/auth/totp/confirm', { code: code.trim() })
      if (!open) return
      held = ''
      if (Array.isArray(r?.recoveryCodes) && r.recoveryCodes.length) {
        codes = r.recoveryCodes
        pending = r.pendingConfirmation === true
        enrolment = null
        await show('codes')
      } else {
        onchanged()
        onclose()
      }
    } catch (err) {
      if (!open) return
      if (statusOf(err) === 400 || (statusOf(err) === 401 && kindOf(err) === 'invalid-credentials')) {
        code = ''
        refuseWith(INCORRECT_CODE, codeEl)
      } else if (statusOf(err) === 401 && kindOf(err) === 'step-expired') {
        // The pending secret ran out: a new one is shown.
        try {
          await enrol(held || undefined)
          refusal = SETUP_TIMED_OUT
        } catch (again) {
          if (!open) return
          // The five minutes ran out too: the password is asked, as at the start.
          if (statusOf(again) === 401 && kindOf(again) === 'password-required') await show('password')
          else refuseWith(SECOND_FAILED)
        }
      } else if (statusOf(err) === 429) refuseWith(TOO_MANY, codeEl)
      else if (statusOf(err) === 409) refuseWith(CONFLICT, codeEl)
      else refuseWith(SECOND_FAILED, codeEl)
    } finally {
      busy = false
    }
  }

  async function turnOff(e: Event) {
    e.preventDefault()
    if (busy) return
    if (!password) return refuseWith(ENTER_PASSWORD, passwordEl)
    busy = true
    refusal = ''
    try {
      const r = await sendJSON<{ signedOut?: boolean }>('DELETE', '/api/auth/totp', { password })
      password = ''
      if (!open) return
      if (r?.signedOut) return onsignedout()
      onchanged()
      onclose()
    } catch (err) {
      if (!open) return
      if (!passwordRefusal(err)) refuseWith(SECOND_FAILED)
    } finally {
      busy = false
    }
  }

  function codesSaved() {
    codes = []
    onchanged()
    onclose()
  }
  // The hold on the first second step ran out and it went with it: start again.
  function codesExpired() {
    codes = []
    enrolment = null
    void show('password')
    refusal = SETUP_TIMED_OUT
  }
</script>

<Sheet {title} {onclose} closable={stage !== 'codes'}>
  {#if stage === 'wait'}
    <p class="lead" role="status">{STARTING}</p>
  {:else if stage === 'password'}
    <form novalidate aria-busy={busy} onsubmit={submitPassword}>
      <Field label="Password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
      {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
      <div class="do">
        <button type="button" class="lk" onclick={onclose}>cancel</button>
        <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Continue</button>
      </div>
    </form>
  {:else if stage === 'qr'}
    <form novalidate aria-busy={busy} onsubmit={confirm}>
      <p class="lead">{TOTP_LEAD}</p>
      <div class="qrw">
        <!-- svelte-ignore a11y_no_interactive_element_to_noninteractive_role -->
        <canvas bind:this={qrEl} width="232" height="232" role="img" aria-label="QR code"></canvas>
        <div><span class="cap">Secret</span><span class="secret">{secretGroups}</span></div>
      </div>
      <Field label="Code from the app" mono autocomplete="one-time-code" inputmode="numeric" maxlength={6} bind:el={codeEl} bind:value={code} oninput={() => (refusal = '')} />
      {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
      <p class="note">{TOTP_NOTE}</p>
      <div class="do">
        <button type="button" class="lk" onclick={onclose}>cancel</button>
        <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Confirm</button>
      </div>
    </form>
  {:else if stage === 'codes'}
    <Codes {codes} {pending} onsaved={codesSaved} onexpired={codesExpired} />
  {:else if stage === 'off'}
    <form novalidate aria-busy={busy} onsubmit={turnOff}>
      <p class="lead">{passkeys > 0 ? AUTH_OFF_LEAD : AUTH_OFF_LAST_LEAD}</p>
      <Field label="Password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
      {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
      <div class="do">
        <button type="button" class="lk" onclick={onclose}>cancel</button>
        <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Turn off</button>
      </div>
    </form>
  {/if}
</Sheet>
