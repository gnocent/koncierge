<script lang="ts">
  // What goes from one object to another, a translucent ribbon through as many points as needed: `strong` for what the drawing is about, the
  // rest stays pale; `on`: chosen; `missing`: not measured, hatched; `dashed`: late but not measured, a thin dashed amber line.
  import { ribbon, tint as paint, type Tint } from '../../../lib/groupDraw';
  import { tip } from '../../../lib/tip';

  let {
    points,
    tint = 'plain',
    strong = false,
    on = false,
    missing = false,
    dashed = false,
    bubble,
  }: { points: { x: number; y: number; w: number }[]; tint?: Tint; strong?: boolean; on?: boolean; missing?: boolean; dashed?: boolean; bubble?: string } = $props();

  const shape = $derived(ribbon(points));
</script>

<g use:tip={bubble}>
  {#if dashed}<path class="dashed" d={shape.body} />{:else}<path d={shape.body} fill={missing ? 'url(#gd-missing)' : tint === 'plain' ? 'url(#gd-plain)' : paint(tint, 'flow')} opacity={strong ? 0.9 : 0.4} />{/if}
  {#if on}<path class="on" d={shape.sides} />{/if}
</g>

<style>
  .dashed {
    fill: none;
    stroke: var(--warn);
    stroke-width: 1.6;
    stroke-dasharray: 4 3;
  }
  .on {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.6;
  }
</style>
