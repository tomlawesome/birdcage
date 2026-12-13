<script lang="ts">
  // The ten recovery codes, shown once (round 25/28): `Copy all` and `I have
  // saved these`. When the codes are on hold (`pending`, a first second
  // step), saving them is what confirms them with gauntlet. They live in the
  // caller's memory only: never in storage, the address or the log.
  import { onDestroy, onMount } from 'svelte'
  import { sendJSON } from '../lib/api'
  import { kindOf, statusOf } from '../door/messages'
  import { CODES_LEAD, SECOND_FAILED } from './messages'

  let { codes, pending = false, onsaved, onexpired }: { codes: string[]; pending?: boolean; onsaved: () => void; onexpired?: () => void } = $props()

  let busy = $state(false)
  let copied = $state(false)
  let refusal = $state('')
  let open = true
  let saveEl: HTMLButtonElement | undefined = $state()
  // The codes are the whole point of this stage: focus goes to the button that ends it.
  onMount(() => saveEl?.focus({ preventScroll: true }))
  onDestroy(() => (open = false))

  async function copyAll() {
    try {
      await navigator.clipboard.writeText(codes.join('\n'))
      copied = true
    } catch {
      copied = false
    }
  }

  async function saved(e: Event) {
    e.preventDefault()
    if (busy) return
    busy = true
    refusal = ''
    try {
      if (pending) await sendJSON('POST', '/api/auth/recovery-codes/confirm')
      if (open) onsaved()
    } catch (err) {
      if (!open) return
      busy = false
      // The hold ran out and the second step went with it; or it was confirmed already.
      if (statusOf(err) === 401 && kindOf(err) === 'step-expired') onexpired?.()
      else if (statusOf(err) === 409) onsaved()
      else refusal = SECOND_FAILED
    }
  }
</script>

<form novalidate aria-busy={busy} onsubmit={saved}>
  <p class="lead">{CODES_LEAD}</p>
  <div class="codes" aria-label="ten recovery codes">
    {#each codes as c, i (i)}<span>{c}</span>{/each}
  </div>
  <div class="do start">
    <button type="button" class="ghost" onclick={copyAll}>{copied ? 'Copied' : 'Copy all'}</button>
  </div>
  {#if refusal}<p class="refuse" role="alert">{refusal}</p>{/if}
  <div class="do"><button type="submit" class="go" bind:this={saveEl} disabled={busy}>I have saved these</button></div>
</form>
