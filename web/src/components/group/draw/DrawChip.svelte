<script lang="ts">
  // A small object among many (a partition, a copy, a task): a pale box edged with its colour; `y` is its middle. `level`: late or at fault,
  // `ghost`: awaited or gone, hollow and dashed, `missing`: not read, hatched, `on`: chosen. `right`: a second word, at the other end.
  // `bubble` says it whole.
  import { TINTS, tint as paint, type Tint } from '../../../lib/groupDraw';
  import { tip } from '../../../lib/tip';

  let {
    x,
    y,
    w,
    h = 20,
    tint = 'rackn',
    text,
    right,
    size = 13,
    level,
    ghost = false,
    missing = false,
    on = false,
    bubble,
  }: { x: number; y: number; w: number; h?: number; tint?: Tint; text?: string; right?: string; size?: number; level?: 'bad' | 'warn'; ghost?: boolean; missing?: boolean; on?: boolean; bubble?: string } = $props();

  const rx = $derived(Math.min(5, h / 3));
</script>

<g use:tip={bubble}>
  <rect class="paper" {x} y={y - h / 2} width={w} height={h} {rx} />
  <rect
    class:on
    {x}
    y={y - h / 2}
    width={w}
    height={h}
    {rx}
    fill={missing ? 'url(#gd-missing)' : ghost ? 'transparent' : paint(level ?? tint, 'chip')}
    stroke={missing ? 'var(--border-strong)' : TINTS[level ?? tint]}
    stroke-width={level ? 1.8 : 1.2}
    stroke-dasharray={ghost ? '3 3' : undefined}
  />
  {#if text}<text class="b" class:halo={missing} x={right ? x + 7 : x + w / 2} y={y + size / 3 + 0.2} text-anchor={right ? 'start' : 'middle'} font-size={size}>{text}</text>{/if}
  {#if right}<text class="m" class:halo={missing} x={x + w - 7} y={y + size / 3 + 0.2} text-anchor="end" font-size={size}>{right}</text>{/if}
</g>

<style>
  .paper {
    fill: var(--surface);
  }
  /* On the hatching, a letter keeps the paper around it. */
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3;
    stroke-linejoin: round;
  }
  .on {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
