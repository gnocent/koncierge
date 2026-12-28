<script lang="ts">
  // What lasted, from x to `to`, in pixels: the colour of its tone, the outline of its look, no right end while it goes on. `before`: where
  // a cut is drawn when it began before the scale. Its words are written by the caller. `DrawDefs` is on the screen.
  import type { Look, Tone } from './types';

  let { x, to, y, h, tone, look = 'solid', open = false, title, before }: { x: number; to: number; y: number; h: number; tone: Tone; look?: Look; open?: boolean; title: string; before?: number } = $props();

  const w = $derived(Math.max(5, to - x));
  const r = $derived(Math.min(4, w / 2));
  const shape = $derived(
    open
      ? `M${x + w} ${y}H${x + r}a${r} ${r} 0 0 0 ${-r} ${r}V${y + h - r}a${r} ${r} 0 0 0 ${r} ${r}H${x + w}`
      : `M${x + r} ${y}H${x + w - r}a${r} ${r} 0 0 1 ${r} ${r}V${y + h - r}a${r} ${r} 0 0 1 ${-r} ${r}H${x + r}a${r} ${r} 0 0 1 ${-r} ${-r}V${y + r}a${r} ${r} 0 0 1 ${r} ${-r}z`,
  );
  // Closed by itself: hatched in its own colour, pale enough to be written on.
  const hatch = $derived(`ln-alone-${tone}`);
</script>

<g class="bar {tone} {look}" data-tone={tone}>
  <title>{title}</title>
  {#if look === 'alone'}
    <pattern id={hatch} width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect class="paper" width="7" height="7" />
      <rect class="stripe" width="3" height="7" />
    </pattern>
  {/if}
  <path class="body" d={shape} style:fill={look === 'alone' ? `url(#${hatch})` : undefined} />
  {#if before !== undefined}
    <path class="cut" d="M{before - 4} {y + h + 2}l4 {-h - 4}m3 {h + 4}l4 {-h - 4}" />
  {/if}
</g>

<style>
  .bar {
    --ink: var(--disk);
    --soft: url(#gt-plain-chip);
  }
  .bad,
  .refused,
  .nobody {
    --ink: var(--bad);
    --soft: color-mix(in srgb, var(--bad) 9%, var(--surface));
  }
  .warn,
  .off {
    --ink: var(--warn);
    --soft: color-mix(in srgb, var(--warn) 11%, var(--surface));
  }
  .expected {
    --ink: color-mix(in srgb, var(--warn) 65%, var(--surface));
    --soft: color-mix(in srgb, var(--warn) 16%, var(--surface));
  }
  .info {
    --ink: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .person,
  .read,
  .pending {
    --ink: color-mix(in srgb, var(--series-2) 45%, var(--accent));
    --soft: url(#gt-read-chip);
  }
  .body {
    fill: var(--soft);
    stroke: var(--ink);
    stroke-width: 1.3;
  }
  .seen .body,
  .cancelled .body,
  .expected .body,
  .nobody .body,
  .pending .body {
    stroke-dasharray: 3 3;
  }
  .cancelled .body,
  .outside .body,
  .read .body {
    fill: var(--surface);
  }
  .paper {
    fill: var(--surface);
  }
  .stripe {
    fill: color-mix(in srgb, var(--ink) 40%, var(--surface));
  }
  .cut {
    fill: none;
    stroke: var(--ink);
    stroke-width: 1.3;
  }
</style>
