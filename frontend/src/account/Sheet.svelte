<script lang="ts">
  // The account sheets' one shell (round 25, direction AX): a modal dialog
  // centred over the dimmed dashboard. It keeps Tab inside, closes on
  // Escape, the close button or a click on the dim, and takes focus when
  // nothing inside has. The owner of the open state hands focus back.
  import { onMount, type Snippet } from 'svelte'

  let { title, onclose, children }: { title: string; onclose: () => void; children: Snippet } = $props()

  const uid = $props.id()
  const titleId = `t-${uid}`
  let sheetEl: HTMLElement | undefined = $state()

  onMount(() => {
    if (sheetEl && !sheetEl.contains(document.activeElement)) sheetEl.focus()
  })

  function key(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      onclose()
    } else if (e.key === 'Tab' && sheetEl) {
      const items = Array.from(sheetEl.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), a[href], [tabindex]:not([tabindex="-1"])'))
      if (items.length === 0) return
      const first = items[0]
      const last = items[items.length - 1]
      const at = document.activeElement
      if (at !== sheetEl && !sheetEl.contains(at)) (e.preventDefault(), (e.shiftKey ? last : first).focus())
      else if (e.shiftKey && (at === first || at === sheetEl)) (e.preventDefault(), last.focus())
      else if (!e.shiftKey && at === last) (e.preventDefault(), first.focus())
    }
  }
</script>

<svelte:document onkeydown={key} />
<div class="dim" role="presentation" onclick={onclose}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby={titleId} tabindex="-1" bind:this={sheetEl}>
  <button type="button" class="x" aria-label="close" onclick={onclose}>esc &middot; close</button>
  <h2 id={titleId}>{title}</h2>
  {@render children()}
</div>

<style>
  /* Ported from the round-25 mock-up: .dim, .sheet, .sheet.acct and children. */
  /* Fixed, not absolute: the mock-up's scene is the window, and a modal
     stays centred in the window however far the page has scrolled. */
  .dim {
    position: fixed;
    inset: 0;
    background: rgba(6, 8, 14, 0.72);
    z-index: 20;
  }
  .sheet {
    position: fixed;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    width: 520px;
    max-width: calc(100vw - 16px);
    max-height: calc(100vh - 16px);
    overflow: auto;
    box-sizing: border-box;
    padding: 24px 30px 24px;
    background: var(--raised);
    border: 1px solid var(--hair-2);
    border-radius: 10px;
    z-index: 21;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .sheet h2 {
    margin: 0 0 14px;
    font: 600 17px var(--sans);
    letter-spacing: 0;
    color: var(--ink);
  }
  .sheet .x {
    position: absolute;
    right: 14px;
    top: 12px;
    background: none;
    border: 0;
    padding: 0;
    font: 11px var(--mono);
    color: var(--ink-3);
    cursor: pointer;
  }
  .sheet .x:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }
</style>
