<script lang="ts">
  // From a cause to what followed it: plain when the link is known, as thick as what it carried; dotted red when only the hour brings them
  // together, grey when nothing was seen; green to an effect, amber to what was expected. `h`: the height of what it leaves from.
  import type { Tie } from './types';

  let { from, to, tie, n = 1 }: { from: { x: number; y: number; h?: number }; to: { x: number; y: number }; tie: Tie; n?: number } = $props();

  const width = $derived(tie === 'established' ? Math.max(2, Math.min(9, 1.5 + Math.sqrt(n) * 0.75)) : tie === 'effect' || tie === 'expected' ? 4 : 2);
  // It leaves the box it starts from on the side of what it goes to.
  const y0 = $derived(from.y + ((to.y < from.y ? -1 : 1) * (from.h ?? 0) * 0.55) / 2);
  const d = $derived(`M${from.x} ${y0}C${from.x} ${y0 + (to.y - y0) * 0.75} ${from.x + (to.x - from.x) * 0.2} ${to.y} ${to.x} ${to.y}`);
</script>

<path class={tie} {d} stroke-width={width} data-testid="lane-link" data-tie={tie} />

<style>
  path {
    fill: none;
    stroke-linecap: round;
    pointer-events: none;
  }
  .established {
    stroke: color-mix(in srgb, var(--bad) 55%, var(--surface));
  }
  .time {
    stroke: var(--bad);
    stroke-dasharray: 4 4;
    stroke-linecap: butt;
  }
  .unknown {
    stroke: var(--disk);
    stroke-dasharray: 4 4;
    stroke-linecap: butt;
    opacity: 0.75;
  }
  .effect {
    stroke: color-mix(in srgb, var(--ok) 70%, var(--surface));
  }
  .expected {
    stroke: color-mix(in srgb, var(--warn) 60%, var(--surface));
  }
</style>
