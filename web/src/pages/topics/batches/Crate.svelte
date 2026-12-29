<script lang="ts">
  // A crate: the room of one lot, a square for each message it could hold, those it holds lit. Amber when it is a lot as it is today.
  import { crateShape } from './batches';

  let { x, y, c, n, plein, amber = false }: { x: number; y: number; c: number; n: number; plein: number; amber?: boolean } = $props();
  const shape = $derived(crateShape(c, n, plein));
</script>

<g transform="translate({x} {y})" data-testid="batches-crate">
  <rect width={c} height={c} rx={c * 0.12} fill="url(#lt-papier)" stroke="var(--pic-line)" stroke-width="1" />
  {#each shape.cells as cell, i (i)}
    {#if cell.on}
      <rect x={cell.x + shape.g * 0.09} y={cell.y + shape.g * 0.09} width={shape.g * 0.82} height={shape.g * 0.82} rx={shape.g * 0.18} fill="url(#lt-{amber ? 'warn' : 'copies'})" stroke={amber ? 'var(--warn)' : 'var(--series-1)'} stroke-width="0.7" />
    {:else}
      <circle cx={cell.x + shape.g / 2} cy={cell.y + shape.g / 2} r={Math.max(0.6, shape.g * 0.08)} fill="var(--border-strong)" />
    {/if}
  {/each}
</g>
