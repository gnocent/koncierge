<script lang="ts">
  // A sentence with the names it advises on in bold.
  let { texte, strong }: { texte: string; strong: string } = $props();
  const parts = $derived(strong ? texte.split(strong) : [texte]);
</script>

{#each parts as part, i (i)}{#if i}<strong>{strong}</strong>{/if}{part}{/each}
