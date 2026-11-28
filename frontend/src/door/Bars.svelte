<script lang="ts">
  // The canvas behind the door: ./bars.ts draws it. Started once when the
  // canvas mounts and stopped when it goes; no prop restarts it, so the
  // simulation is never re-seeded mid-visit. oncage hands the door the
  // cage's controls as soon as it starts.
  import { untrack } from 'svelte'
  import { startBars, type Cage } from './bars'

  let { frozenAt, oncage }: { frozenAt?: number; oncage?: (cage: Cage) => void } = $props()

  let canvas: HTMLCanvasElement | undefined = $state()

  $effect(() => {
    const c = canvas
    if (!c) return
    return untrack(() => {
      const cage = startBars(c, { frozenAt })
      oncage?.(cage)
      return () => cage.stop()
    })
  })
</script>

<canvas class="bars" bind:this={canvas} aria-hidden="true"></canvas>
