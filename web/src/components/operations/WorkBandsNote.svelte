<script lang="ts">
  // What the bands of the work leave out or could not read, under the curves or the grid they mark.
  import type { WorkBandsRead } from '../../lib/workBandsRead.svelte';

  let { read }: { read: WorkBandsRead } = $props();
</script>

{#each read.notes as n (n.kind)}
  <p class="muted small" data-testid="work-bands-note" data-kind={n.kind}>{n.text}</p>
{/each}
