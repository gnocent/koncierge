<script lang="ts">
  // The mini-map of "Place" in the editor: the 12 columns of the board, the block in hand as a filled gradient, the blocks that would be shortened dotted with
  // "before → after", the others pale. Decorative: the text line of "Place" beside it says the same. The geometry is dashboardPlaceMap.ts.
  import { placeMap, type PlaceCell } from '../../lib/dashboardPlaceMap';

  let { cells, current, shortened, before }: { cells: PlaceCell[]; current: string; shortened: string[]; before?: Record<string, number> } = $props();

  const uid = `pm${Math.random().toString(36).slice(2, 8)}`;
  let width = $state(0);
  const map = $derived(placeMap(cells, current, shortened, before, width));
</script>

<div class="map" bind:clientWidth={width}>
  <svg width={width} height={map.height} aria-hidden="true" data-testid="editor-place-map">
    <defs>
      <linearGradient id="{uid}-c" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0" style="stop-color: color-mix(in srgb, var(--accent) 60%, white)" />
        <stop offset="1" style="stop-color: var(--accent)" />
      </linearGradient>
      <linearGradient id="{uid}-o" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" style="stop-color: var(--surface-2)" />
        <stop offset="1" style="stop-color: color-mix(in srgb, var(--surface-2) 70%, var(--border-strong))" />
      </linearGradient>
    </defs>
    {#each map.rects as r (r.id)}
      <rect data-kind={r.kind} x={r.x} y={r.y} width={r.w} height={r.h} rx="2" fill={r.kind === 'current' ? `url(#${uid}-c)` : r.kind === 'other' ? `url(#${uid}-o)` : 'none'} />
      {#if r.label && r.w >= 36 && r.h >= 12}
        <text x={r.x + r.w / 2} y={r.y + r.h / 2} text-anchor="middle" dominant-baseline="central">{r.label}</text>
      {/if}
    {/each}
  </svg>
</div>

<style>
  .map {
    width: 100%;
    min-width: 0;
  }
  svg {
    display: block;
  }
  rect[data-kind='other'] {
    stroke: var(--border);
  }
  rect[data-kind='shortened'] {
    stroke: var(--warn-ink);
    stroke-width: 1.5;
    stroke-dasharray: 3 2;
  }
  text {
    fill: var(--warn-ink);
    font-size: var(--t1);
    font-weight: 600;
  }
</style>
