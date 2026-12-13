<script lang="ts">
  // The account sheets' one shell (round 25, direction AX): a modal dialog
  // centred over the dimmed dashboard. It keeps Tab inside, closes on
  // Escape, the close button or a click on the dim, and takes focus when
  // nothing inside has. The owner of the open state hands focus back.
  import { onMount, type Snippet } from 'svelte'

  let { title, onclose, closable = true, children }: { title: string; onclose: () => void; closable?: boolean; children: Snippet } = $props()

  const uid = $props.id()
  const titleId = `t-${uid}`
  let sheetEl: HTMLElement | undefined = $state()

  onMount(() => {
    if (sheetEl && !sheetEl.contains(document.activeElement)) sheetEl.focus()
  })

  function key(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      if (closable) onclose()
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
<div class="dim" role="presentation" onclick={() => closable && onclose()}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby={titleId} tabindex="-1" bind:this={sheetEl}>
  {#if closable}<button type="button" class="x" aria-label="close" onclick={onclose}>esc &middot; close</button>{/if}
  <h2 id={titleId}>{title}</h2>
  {@render children()}
</div>

<style>
  /* Round 28's look (docs/design/concepts/round-28): the sheet hung from a
     fixed line, so its title stays put while the body grows. The form kit
     below (fields, note, refusal, verbs, the one button) is shared by every
     account sheet. */
  .dim {
    position: fixed;
    inset: 0;
    background: rgba(6, 8, 14, 0.66);
    backdrop-filter: blur(2px);
    z-index: 20;
  }
  .sheet {
    position: fixed;
    left: 50%;
    top: 208px;
    transform: translateX(-50%);
    width: 480px;
    max-width: calc(100vw - 16px);
    max-height: calc(100vh - 224px);
    overflow: auto;
    box-sizing: border-box;
    padding: 28px 32px;
    background: var(--raised);
    border: 1px solid var(--hair-2);
    border-radius: 12px;
    box-shadow:
      0 30px 90px rgba(0, 0, 0, 0.6),
      inset 0 1px 0 rgba(233, 238, 251, 0.05);
    z-index: 21;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .sheet h2 {
    margin: 0 0 22px;
    font: 600 18px/1.3 var(--sans);
    letter-spacing: -0.005em;
    color: var(--ink);
  }
  .sheet .x {
    position: absolute;
    right: 32px;
    top: 28px;
    background: none;
    border: 1px solid var(--hair-2);
    border-radius: 5px;
    padding: 1px 7px;
    font: 10.5px/1.5 var(--mono);
    color: var(--ink-2);
    cursor: pointer;
  }
  .sheet .x:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }

  :global(.sheet .fld) {
    display: flex;
    flex-direction: column;
    gap: 2px;
    width: 100%;
    margin-bottom: 18px;
  }
  :global(.sheet .fld .lb) {
    font: 12px var(--sans);
    color: var(--ink-2);
  }
  :global(.sheet .fld input) {
    background: transparent;
    border: 0;
    border-bottom: 1px solid var(--hair-2);
    border-radius: 0;
    color: var(--ink);
    padding: 7px 0 8px;
    font: 15px var(--sans);
  }
  :global(.sheet .fld input.m) {
    font: 15px var(--mono);
  }
  :global(.sheet .fld input:focus-visible) {
    outline: none;
    border-bottom-color: var(--accent);
    box-shadow: 0 1px 0 var(--accent);
  }
  :global(.sheet .fld:has(input:focus-visible) .lb) {
    color: var(--accent);
  }
  :global(.sheet .lead) {
    margin: 0 0 22px;
    font: 13.5px/1.55 var(--sans);
    color: var(--ink);
  }
  :global(.sheet h2 + .lead),
  :global(.sheet h2 + form > .lead:first-child) {
    margin-top: -10px;
  }
  :global(.sheet .note) {
    margin: 8px 0 0;
    font: 12px/1.55 var(--sans);
    color: var(--ink-2);
  }
  :global(.sheet .refuse) {
    margin: 0 0 14px;
    font: 13px/1.5 var(--sans);
    color: var(--ink);
  }
  :global(.sheet .do) {
    display: flex;
    gap: 20px;
    align-items: center;
    justify-content: flex-end;
    margin-top: 28px;
  }
  :global(.sheet .fld + .do),
  :global(.sheet .refuse + .do) {
    margin-top: 10px;
  }
  :global(.sheet .lk) {
    background: none;
    border: 0;
    padding: 0;
    font: 12.5px var(--sans);
    color: var(--ink-2);
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-decoration-color: rgba(157, 184, 232, 0.32);
    text-underline-offset: 4px;
    cursor: pointer;
    white-space: nowrap;
  }
  :global(.sheet .lk:hover) {
    color: var(--ink);
  }
  :global(.sheet .go),
  :global(.sheet .ghost) {
    background: rgba(157, 184, 232, 0.08);
    border: 1px solid rgba(157, 184, 232, 0.55);
    color: var(--accent);
    font: 600 13px var(--sans);
    letter-spacing: 0.01em;
    border-radius: 999px;
    padding: 8px 22px;
    cursor: pointer;
    white-space: nowrap;
  }
  :global(.sheet .ghost) {
    background: transparent;
    border-color: var(--hair-2);
    padding: 6px 14px;
    font-size: 12px;
  }
  :global(.sheet .go:hover),
  :global(.sheet .ghost:hover) {
    border-color: var(--accent);
  }
  :global(.sheet .go:disabled) {
    opacity: 0.6;
    cursor: default;
  }
  :global(.sheet .lk:focus-visible),
  :global(.sheet .go:focus-visible),
  :global(.sheet .ghost:focus-visible) {
    outline: 1px solid var(--accent);
    outline-offset: 3px;
  }

  /* the QR and the secret typed by hand */
  :global(.sheet .qrw) {
    display: flex;
    gap: 20px;
    align-items: center;
    margin: 0 0 22px;
  }
  :global(.sheet .qrw canvas) {
    width: 160px;
    height: 160px;
    flex: none;
    border-radius: 4px;
  }
  :global(.sheet .qrw .cap) {
    display: block;
    font: 10.5px var(--mono);
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--ink-3);
  }
  :global(.sheet .qrw .secret) {
    display: block;
    margin-top: 4px;
    font: 15px/1.5 var(--mono);
    color: var(--ink);
    word-spacing: 0.3em;
  }
  /* the ten codes */
  :global(.sheet .codes) {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px 18px;
    margin: 0 0 14px;
    padding: 14px 18px;
    border: 1px solid var(--hair-2);
    border-radius: 8px;
    background: rgba(6, 8, 14, 0.5);
    font: 15px var(--mono);
    color: var(--ink);
  }
  /* passkeys: rows as a list under the title, the foot as a band */
  :global(.sheet .pkl) {
    margin-top: -8px;
    border-top: 1px solid var(--hair);
  }
  :global(.sheet .dt) {
    color: var(--ink-3);
    margin: 0 9px;
  }
  :global(.sheet .pk) {
    display: grid;
    grid-template-columns: 1fr auto;
    align-items: center;
    gap: 16px;
    padding: 13px 0;
    border-bottom: 1px solid var(--hair);
  }
  :global(.sheet .pk .nm) {
    font: 14px var(--sans);
    color: var(--ink);
  }
  :global(.sheet .pk .fx) {
    display: block;
    margin-top: 3px;
    font: 11px var(--mono);
    color: var(--ink-2);
  }
  :global(.sheet .pk.none .fx) {
    margin: 0;
    font: 13px var(--sans);
  }
  :global(.sheet .addrow) {
    padding: 14px 0 0;
  }
  /* the thing being changed: one inset panel with the amber mark on its edge */
  :global(.sheet .open) {
    position: relative;
    margin: -1px -16px 0;
    padding: 0 15px;
    border: 1px solid var(--hair-2);
    border-radius: 8px;
    background: rgba(6, 8, 14, 0.5);
  }
  :global(.sheet .open::before) {
    content: '';
    position: absolute;
    left: -1px;
    top: 12px;
    bottom: 12px;
    width: 3px;
    border-radius: 2px;
    background: var(--now);
  }
  :global(.sheet .open > .pk) {
    border-bottom: 0;
  }
  :global(.sheet .open.new) {
    margin-top: 14px;
    padding-top: 16px;
  }
  :global(.sheet .open .frm) {
    padding: 4px 0 16px;
  }
  :global(.sheet .open.new .frm) {
    padding-top: 0;
  }
  :global(.sheet .open .frm .fld:last-of-type) {
    margin-bottom: 0;
  }
  :global(.sheet .open .lead) {
    margin: 0 0 18px;
  }
  :global(.sheet .open .do) {
    margin-top: 20px;
  }
  :global(.sheet .sfoot) {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    margin: 24px -32px -28px;
    padding: 14px 32px 15px;
    border-top: 1px solid var(--hair);
    background: rgba(6, 8, 14, 0.38);
    font: 12.5px var(--sans);
    color: var(--ink-2);
  }
  :global(.sheet .sfoot b) {
    color: var(--ink);
    font-weight: 600;
  }
</style>
