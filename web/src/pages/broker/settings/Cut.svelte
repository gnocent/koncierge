<script lang="ts">
  // A name of a setting, which may only go to the next line after a dot, a dash or an underscore.
  import { breakable } from '../../../lib/boldNames';

  let { name }: { name: string } = $props();
</script>

{#each breakable(name) as part, i (i)}{#if i}<wbr />{/if}{part}{/each}
