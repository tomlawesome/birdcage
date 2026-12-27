<script lang="ts">
  // Change your password (#276 slice 1, round 25 scene 2): the sheet's
  // body. Three fields, one refusal sentence above the note, `cancel` and
  // the pill. Nothing typed outlives the sheet: closing unmounts it.
  import { onDestroy, onMount } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { CONFIRM_PASSWORD, ENTER_PASSWORD, kindOf, MISMATCH, statusOf, TOO_MANY, detailOf } from '../door/messages'
  import { CHANGE_FAILED, CURRENT_NOT_RIGHT, NO_PASSWORD_HERE } from './messages'
  import { reasonSentence } from './reason'
  import Sheet from './Sheet.svelte'

  let { onclose, onsignedout }: { onclose: () => void; onsignedout: () => void } = $props()

  let current = $state('')
  let next = $state('')
  let again = $state('')
  let busy = $state(false)
  let refusal = $state('')
  let currentEl: HTMLInputElement | undefined = $state()
  let nextEl: HTMLInputElement | undefined = $state()
  let againEl: HTMLInputElement | undefined = $state()

  onMount(() => currentEl?.focus({ preventScroll: true }))
  // An answer that arrives after the sheet closed is ignored.
  let open = true
  onDestroy(() => (open = false))

  function refuse(text: string, at?: HTMLInputElement) {
    refusal = text
    at?.focus({ preventScroll: true })
  }

  async function submit(e: Event) {
    e.preventDefault()
    if (busy) return
    if (!current) return refuse(ENTER_PASSWORD, currentEl)
    if (!next) return refuse(ENTER_PASSWORD, nextEl)
    if (!again) return refuse(CONFIRM_PASSWORD, againEl)
    if (next !== again) return refuse(MISMATCH, againEl)
    busy = true
    refusal = ''
    try {
      await sendJSON('POST', '/api/auth/password', { currentPassword: current, newPassword: next })
      if (!open) return
      onclose()
    } catch (err) {
      if (!open) return
      const status = statusOf(err)
      const kind = kindOf(err)
      busy = false
      if (status === 401 && kind === 'sign-in-required') return onsignedout()
      if (status === 401 && kind === 'invalid-credentials') refuse(CURRENT_NOT_RIGHT, currentEl)
      else if (status === 400 && kind === 'invalid-request') refuse(reasonSentence(detailOf(err)), nextEl)
      else if (status === 429) refuse(TOO_MANY, currentEl)
      else if (status === 409) {
        // gauntlet's 409 is either "no local password" or "reset during the change"; only detail differs.
        const detail = detailOf(err)
        refuse(!detail || /no local password/i.test(detail) ? NO_PASSWORD_HERE : reasonSentence(detail), currentEl)
      }
      else refuse(CHANGE_FAILED, currentEl)
    }
  }
</script>

<Sheet title="Change your password" {onclose}>
  <form novalidate aria-busy={busy} onsubmit={submit}>
    <label class="fld"
      ><span class="lb">Current password</span><input type="password" autocomplete="current-password" bind:this={currentEl} bind:value={current} oninput={() => (refusal = '')} /></label
    >
    <label class="fld"
      ><span class="lb">New password</span><input type="password" autocomplete="new-password" bind:this={nextEl} bind:value={next} oninput={() => (refusal = '')} /></label
    >
    <label class="fld"
      ><span class="lb">New password again</span><input type="password" autocomplete="new-password" bind:this={againEl} bind:value={again} oninput={() => (refusal = '')} /></label
    >
    {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
    <p class="note">Everywhere else this account is signed in will be signed out. You'll stay signed in here.</p>
    <div class="do">
      <button type="button" class="lk" onclick={onclose}>cancel</button>
      <button type="submit" class="go" disabled={busy}>Change password</button>
    </div>
  </form>
</Sheet>
