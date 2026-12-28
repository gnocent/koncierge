<script module lang="ts">
  export type Change = 'plus' | 'minus' | 'mod';
  export { badge };
</script>

<script lang="ts">
  // A sign of the legend of the list of subjects, painted as in the drawing (`DrawDefs` is in the same card).
  import { tint } from '../../lib/groupDraw';

  let { kind }: { kind: 'bars' | 'lost' | 'kept' | 'changed' | 'same' | 'none' | Change } = $props();
</script>

<!-- A field that comes in, goes out or changes, at `x`, `y` of a drawing. -->
{#snippet badge(kind: Change, x: number, y: number)}
  <circle cx={x} cy={y} r="7" class="badge" class:out={kind === 'minus'} />
  <path d={kind === 'minus' ? `M${x - 3.5} ${y}h7` : kind === 'plus' ? `M${x - 3.5} ${y}h7m-3.5 -3.5v7` : `M${x - 3.5} ${y - 2}h7m-7 4h7m-5.5 1.8l4 -7.6`} class="sign" class:out={kind === 'minus'} />
{/snippet}

<svg width={kind === 'bars' ? 21 : 16} height="14" aria-hidden="true" focusable="false">
  {#if kind === 'plus' || kind === 'minus' || kind === 'mod'}
    {@render badge(kind, 8, 7)}
  {:else if kind === 'bars'}
    {#each [[0, 7, 0], [7, 9, 3], [14, 13, 4]] as [x, h, added] (x)}
      <rect {x} y={14 - h} width="5" height={h} rx="1.5" class="bar" />
      {#if added}<rect {x} y={14 - added} width="5" height={added} rx="1.5" class="added" />{/if}
    {/each}
  {:else if kind === 'kept'}
    <rect x="0" y="4" width="16" height="6" class="kept" />
  {:else if kind === 'lost'}
    <rect x="1" y="2" width="14" height="10" rx="3" class="lost" />
  {:else}
    <rect x="2" y="1" width="12" height="12" rx="3" fill={tint(kind === 'changed' ? 'produced' : 'plain', 'chip')} class={kind === 'none' ? 'none' : 'edge'} />
  {/if}
</svg>

<style>
  .badge {
    fill: var(--surface);
    stroke: var(--series-1);
    stroke-width: 1.5;
  }
  .sign {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.8;
    stroke-linecap: round;
  }
  .badge.out,
  .sign.out {
    stroke: var(--muted);
  }
  .bar {
    fill: var(--border-strong);
  }
  .added {
    fill: var(--series-1);
  }
  .kept {
    fill: var(--border);
  }
  .lost {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .edge {
    stroke: var(--border-strong);
  }
  .none {
    stroke: var(--warn);
    stroke-width: 1.6;
  }
</style>
