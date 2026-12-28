<script lang="ts">
  // One instance: a machine, or the dashed square of one that is no longer there.
  import { pictos } from '../../lib/pictos';

  let { x, y, size, here = true }: { x: number; y: number; size: number; here?: boolean } = $props();
</script>

{#if here}
  <svg {x} {y} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.machine}</svg>
{:else}
  <rect x={x + 1.5} y={y + 1.5} width={size - 3} height={size - 3} rx="4" />
{/if}

<style>
  rect {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.4;
    stroke-dasharray: 3 2.5;
  }
</style>
