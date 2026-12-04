<script lang="ts">
  // New recovery codes (#276 slice 2, round 28): the password, then the ten
  // new codes, shown once. The old set stops working at once.
  import { onDestroy, onMount, tick } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { ENTER_PASSWORD, INCORRECT_PASSWORD, kindOf, statusOf, TOO_MANY } from '../door/messages'
  import Codes from './Codes.svelte'
  import Field from './Field.svelte'
  import { CODES_NEW_LEAD, SECOND_FAILED } from './messages'
  import Sheet from './Sheet.svelte'

  let { onclose }: { onclose: () => void } = $props()

  let password = $state('')
  let codes = $state<string[]>([])
  let busy = $state(false)
  let refusal = $state('')
  let passwordEl: HTMLInputElement | undefined = $state()
  let submitEl: HTMLButtonElement | undefined = $state()
  let open = true
  onMount(() => passwordEl?.focus({ preventScroll: true }))
  onDestroy(() => (open = false))

  async function submit(e: Event) {
    e.preventDefault()
    if (busy) return
    if (!password) {
      refusal = ENTER_PASSWORD
      return passwordEl?.focus({ preventScroll: true })
    }
    busy = true
    refusal = ''
    try {
      const r = await sendJSON<{ recoveryCodes?: string[] | null }>('POST', '/api/auth/recovery-codes', { password })
      if (!open) return
      codes = r?.recoveryCodes ?? []
      password = ''
      if (!codes.length) refusal = SECOND_FAILED
    } catch (err) {
      if (!open) return
      refusal =
        statusOf(err) === 401 && kindOf(err) === 'invalid-credentials' ? INCORRECT_PASSWORD : statusOf(err) === 429 ? TOO_MANY : SECOND_FAILED
      passwordEl?.focus({ preventScroll: true })
    } finally {
      busy = false
    }
  }
</script>

<Sheet title={codes.length ? 'Recovery codes' : 'New recovery codes'} {onclose} closable={codes.length === 0}>
  {#if codes.length}
    <Codes {codes} onsaved={onclose} />
  {:else}
    <form novalidate aria-busy={busy} onsubmit={submit}>
      <p class="lead">{CODES_NEW_LEAD}</p>
      <Field label="Password" type="password" autocomplete="current-password" bind:el={passwordEl} bind:value={password} oninput={() => (refusal = '')} />
      {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
      <div class="do">
        <button type="button" class="lk" onclick={onclose}>cancel</button>
        <button type="submit" class="go" bind:this={submitEl} disabled={busy}>Generate new codes</button>
      </div>
    </form>
  {/if}
</Sheet>
