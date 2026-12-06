<!-- Test only (#282 review, R5): draws, then throws from an effect while a flag is set. -->
<script lang="ts">
  import { fails } from '../App.failure.mocks'
  let { ...rest }: Record<string, unknown> = $props()
  $effect(() => {
    void rest
    if (fails.tiles) throw fails.tiles
  })
</script>

<div class="tiles">drawn</div>
