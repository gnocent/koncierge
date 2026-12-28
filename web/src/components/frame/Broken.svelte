<script lang="ts">
  // A name of a first cell: it goes to the next line after a dot, a dash or an underscore. A <wbr> and no sign in the text: names are copied.
  import { breakable } from '../../lib/boldNames';

  let { text }: { text: string } = $props();
</script>

{#each breakable(text) as part, i (i)}{#if i}<wbr />{/if}{part}{/each}
