<script lang="ts">
  // A curve whose colour says the lag in time, column by column: its height is a number of messages, its colour an age. A veil keeps the
  // fill dense against the axis; where nothing is known, nothing is drawn.
  import { ageStops, area } from '../../../lib/groupDraw';
  import type { Cells } from '../../../lib/fil';

  let { cells, ages, x0, x1, base, k, curve }: { cells: Cells; ages: Cells; x0: number; x1: number; base: number; k: number; /** The `key` of its line in the `read` of the band. */ curve?: string } = $props();
  const uid = $props.id();
  const id = `gd-aged-${uid}`;
  const shapes = $derived(area(cells, { x0, x1, base, k }));
  // A stop cannot be a texture: an unknown age is plain grey.
  const stops = $derived(ageStops(ages, cells).map((s) => ({ at: s.at, paint: s.paint.startsWith('url') ? 'var(--muted)' : s.paint })));
</script>

<linearGradient {id} gradientUnits="userSpaceOnUse" x1={x0} x2={x1} y1="0" y2="0">
  {#each stops as s (s.at)}
    <stop offset={s.at} style={`stop-color: ${s.paint}`} />
  {/each}
</linearGradient>
{#each shapes as s (s.line)}
  <path d={s.fill} fill={`url(#${id})`} opacity="0.62" />
  <path d={s.fill} fill="url(#gd-veil)" />
  <path data-curve={curve} d={s.line} fill="none" stroke={`url(#${id})`} stroke-width="2.25" stroke-linejoin="round" />
{/each}
