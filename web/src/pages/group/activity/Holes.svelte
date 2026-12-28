<script lang="ts">
  // What was not collected in a band: hatched, never drawn as 0.
  import type { Cells } from '../../../lib/fil';
  import { holes } from '../../../lib/groupDraw';

  let { cells, x0, x1, y, h }: { cells: Cells; x0: number; x1: number; y: number; h: number } = $props();
  const w = $derived((x1 - x0) / (cells.length || 1));
</script>

{#each holes(cells) as p (p.from)}
  <rect x={x0 + p.from * w} {y} width={(p.to - p.from) * w} height={h} fill="url(#gd-missing)" opacity="0.55" />
{/each}
