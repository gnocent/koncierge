<script lang="ts">
  // One object of a drawing, in its box: its pictogram, its name, a line under it, `on` for the chosen one; `right` and `rightSub` are
  // written at the other end. `level`: `bad` or `warn` for the one at fault, `off` for what is paused, `stale` for what no longer answers and
  // shows its last reading. A name too long is cut in the middle to the room it has, and a bubble says it.
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import type { Picto } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import DrawPicto from './DrawPicto.svelte';

  let {
    x,
    y,
    w,
    h,
    icon,
    title,
    sub,
    right,
    rightSub,
    level,
    on = false,
    size = 15,
  }: { x: number; y: number; w: number; h: number; icon?: Picto; title: string; sub?: string; right?: string; rightSub?: string; level?: 'bad' | 'warn' | 'off' | 'stale'; on?: boolean; size?: number } = $props();

  const wide = (text: string | undefined, font: string) => (text ? Math.ceil(textWidth(text, font)) + 8 : 0);

  const centre = $derived(y + h / 2);
  const two = $derived(sub !== undefined);
  const pic = $derived(icon ? (h >= 40 ? 24 : 16) : 0);
  const textX = $derived(x + (icon ? pic + 19 : 12));
  const cut = $derived.by(() => {
    const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
    const room = w - (textX - x) - 12;
    const top = wide(right, `600 13px ${family}`);
    const low = wide(rightSub, `13px ${family}`);
    return {
      title: fitMiddle(title, room - (two ? top : Math.max(top, low)), `600 ${size}px ${family}`),
      sub: sub === undefined ? undefined : fitMiddle(sub, room - low, `13px ${family}`),
    };
  });
  const full = $derived(cut.title === title && cut.sub === sub ? '' : [title, sub].filter(Boolean).join('\n'));
</script>

<g class={level === 'stale' ? level : undefined} use:tip={full}>
  <rect class="box {level ?? ''}" class:on {x} {y} width={w} height={h} rx="9" />
  {#if icon}
    <DrawPicto name={icon} x={x + 10} y={centre - pic / 2} size={pic} />
  {/if}
  <text class="b" x={textX} y={two ? centre - 4 : centre + 5} font-size={size}>{cut.title}</text>
  {#if two}<text class="m" x={textX} y={centre + 14}>{cut.sub}</text>{/if}
  {#if right !== undefined}<text class="b" class:bad={level === 'bad'} class:warn={level === 'warn'} x={x + w - 12} y={rightSub !== undefined ? centre - 4 : centre + 5} text-anchor="end">{right}</text>{/if}
  {#if rightSub !== undefined}<text class="m" x={x + w - 12} y={centre + 14} text-anchor="end">{rightSub}</text>{/if}
</g>

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .box.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .box.warn {
    fill: color-mix(in srgb, var(--warn) 9%, var(--surface));
    stroke: var(--warn);
    stroke-width: 1.8;
  }
  .box.off {
    fill: url(#gd-off);
  }
  .stale {
    opacity: 0.6;
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
