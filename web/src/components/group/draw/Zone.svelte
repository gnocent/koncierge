<script lang="ts">
  // A place that holds others (a rack, a broker, a family): a very pale ground of its colour and a bar of it on one edge, its name and what
  // is written at the other end. `level` replaces the colour when the place itself is at fault, `rightLevel` colours what is written at the end. A name too long is cut, a bubble says it.
  import { TINTS, type Tint } from '../../../lib/groupDraw';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import type { Picto } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import DrawPicto from './DrawPicto.svelte';

  let {
    x,
    y,
    w,
    h,
    tint = 'rackn',
    icon,
    title,
    right,
    rightLevel,
    edge = 'left',
    level,
    on = false,
  }: { x: number; y: number; w: number; h: number; tint?: Tint; icon?: Picto; title?: string; right?: string; rightLevel?: 'bad' | 'warn'; edge?: 'left' | 'right' | 'top'; level?: 'bad' | 'warn'; on?: boolean } = $props();

  const colour = $derived(TINTS[level ?? tint]);
  const bar = $derived(edge === 'right' ? { x: x + w - 4, y, w: 4, h } : edge === 'top' ? { x, y, w, h: 4 } : { x, y, w: 4, h });
  const at = $derived(x + (icon ? 34 : 14));
  const said = $derived.by(() => {
    const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
    return fitMiddle(title ?? '', x + w - at - 14 - (right ? textWidth(right, `13px ${family}`) + 12 : 0), `600 13px ${family}`);
  });
</script>

<g use:tip={said === (title ?? '') ? '' : title}>
  <rect {x} {y} width={w} height={h} rx="10" fill={colour} opacity="0.08" />
  <rect x={bar.x} y={bar.y} width={bar.w} height={bar.h} rx="2" fill={colour} opacity="0.75" />
  {#if on}<rect class="on" x={x + 1} y={y + 1} width={w - 2} height={h - 2} rx="9" />{/if}
  {#if icon}<DrawPicto name={icon} x={x + 12} y={y + 8} />{/if}
  {#if title}<text class="b" x={at} y={y + 21}>{said}</text>{/if}
  {#if right}<text class={rightLevel ?? 'm'} x={x + w - 14} y={y + 21} text-anchor="end">{right}</text>{/if}
</g>

<style>
  .on {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
