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
      else if (status === 409) refuse(NO_PASSWORD_HERE, currentEl)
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

<style>
  /* Ported from the round-25 mock-up: the door's form kit in the sheet. */
  .fld {
    display: flex;
    flex-direction: column;
    gap: 3px;
    width: 300px;
    max-width: 100%;
    margin-bottom: 14px;
  }
  .fld .lb {
    font: 11.5px var(--sans);
    color: var(--ink-2);
  }
  .fld input {
    background: transparent;
    border: 0;
    border-bottom: 1px solid var(--hair-2);
    border-radius: 0;
    color: var(--ink);
    padding: 6px 2px;
    font: 13.5px var(--sans);
  }
  .fld input:focus-visible {
    outline: none;
    border-bottom-color: var(--accent);
  }
  .note {
    margin: 4px 0 6px;
    font: 12px/1.55 var(--sans);
    color: var(--ink-2);
    max-width: 660px;
  }
  .refuse {
    margin: 0 0 14px;
    font: 13px/1.5 var(--sans);
    color: var(--ink);
  }
  .do {
    display: flex;
    gap: 22px;
    align-items: center;
    justify-content: flex-end;
    margin-top: 22px;
  }
  .lk {
    background: none;
    border: 0;
    padding: 0;
    font: 12.5px var(--sans);
    color: var(--ink-2);
    text-decoration: underline;
    text-decoration-color: rgba(157, 184, 232, 0.45);
    text-underline-offset: 3px;
    cursor: pointer;
    white-space: nowrap;
  }
  .lk:hover {
    color: var(--ink);
  }
  .go {
    background: transparent;
    border: 1px solid var(--hair-2);
    color: var(--accent);
    font: 600 12.5px var(--sans);
    letter-spacing: 0.03em;
    border-radius: 999px;
    padding: 5px 22px;
    cursor: pointer;
    white-space: nowrap;
  }
  .go:hover {
    border-color: var(--accent);
  }
  .lk:focus-visible,
  .go:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }
</style>
