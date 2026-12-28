<script lang="ts">
  // A sentence whose names stand out in bold. A short name is never cut, a longer one after a dot, a dash or an underscore only.
  import { bolded, breakable, held } from '../../lib/boldNames';

  let { text, names = [] }: { text: string; names?: (string | null | undefined)[] } = $props();

  // What a line of the column holds.
  const SHORT = 26;
  const parts = $derived(bolded(held(text), names));
</script>

{#each parts as part, i (i)}{#if i % 2}<b class:short={part.length <= SHORT}>{#each breakable(part) as p, j (j)}{#if j}<wbr />{/if}{p}{/each}</b>{:else}{part}{/if}{/each}

<style>
  .short {
    white-space: nowrap;
  }
</style>
