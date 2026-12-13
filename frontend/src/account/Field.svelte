<script lang="ts">
  // One labelled line of an account sheet (styles: Sheet.svelte's form kit).
  import type { FullAutoFill } from 'svelte/elements'
  let {
    label,
    value = $bindable(''),
    el = $bindable(),
    type = 'text',
    autocomplete = 'off' as FullAutoFill,
    mono = false,
    inputmode,
    maxlength,
    oninput,
  }: {
    label: string
    value?: string
    el?: HTMLInputElement
    type?: 'text' | 'password'
    autocomplete?: FullAutoFill
    mono?: boolean
    inputmode?: 'numeric'
    maxlength?: number
    oninput?: () => void
  } = $props()
</script>

<label class="fld"
  ><span class="lb">{label}</span><input class:m={mono} {type} {autocomplete} {inputmode} {maxlength} bind:this={el} bind:value {oninput} /></label
>
