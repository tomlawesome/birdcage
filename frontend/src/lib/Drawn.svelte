<script lang="ts">
  // #282: draws nothing. Placed last inside the page's safety net, its
  // effect runs only when everything before it in the boundary drew, which
  // is how a retry of a failed page learns that it worked.
  let { onshown }: { onshown: () => void } = $props()
  $effect(() => {
    onshown()
  })
</script>
