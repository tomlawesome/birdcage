<script lang="ts">
  // #276: the sheet that shows a secret once (people's one-time code, a new key's value): the value in a
  // dark well with Copy, the words under it as `children`, and Done. The value lives only in this
  // sheet's owner until Done.
  import type { Snippet } from 'svelte'
  import Sheet from '../account/Sheet.svelte'
  import './kit.css'

  let { title, value, onclose, children }: { title: string; value: string; onclose: () => void; children: Snippet } = $props()

  let copied = $state(false)
  let copyFailed = $state(false)
  let doneEl: HTMLButtonElement | undefined = $state()
  $effect(() => {
    if (doneEl) doneEl.focus({ preventScroll: true })
  })

  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      copied = true
      copyFailed = false
    } catch {
      copied = false
      copyFailed = true
    }
  }
</script>

<Sheet {title} {onclose}>
  <div class="setkit">
    <div class="codebox">
      <span class="onecode">{value}</span>
      <button type="button" class="ghost" onclick={copy}>Copy</button>
    </div>
    <p class="note" role="status">{#if copied}Copied.{:else if copyFailed}Not copied. Select the code and copy it by hand.{/if}</p>
    {@render children()}
    <div class="do"><button type="button" class="go" bind:this={doneEl} onclick={onclose}>Done</button></div>
  </div>
</Sheet>
