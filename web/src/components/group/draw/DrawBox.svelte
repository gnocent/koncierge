<script lang="ts">
  // The box of a drawing: it measures itself and hands its width and height to the drawing, one unit for one pixel, so the texts keep their
  // size. It takes the height the card leaves it (`Screen` with `tient`), or `h`; a screen that stops
  // holding says in `--draw-min` the least height it keeps. Under `minW` the drawing keeps `minW` and only its box
  // scrolls sideways, from its right end with `fromEnd` (a drawing of the time), or from the place it says. The <svg> is absolute: it never makes the box that measures it grow. `over`: HTML laid on the drawing, in its units.
  import type { Snippet } from 'svelte';
  import { room } from '../../../lib/room';

  let { label, h, minW = 900, minH = 320, fromEnd = false, children, over, foot, footH = 24 }: { label: string; h?: number; minW?: number; minH?: number; fromEnd?: boolean | number; children: Snippet<[number, number]>; over?: Snippet<[number, number]>; foot?: Snippet<[number, number]>; footH?: number } = $props();

  let box = $state<HTMLDivElement | null>(null);
  let seen = $state(0);
  let tall = $state(0);
  // The height a sideways scrollbar takes, added to a given height so the drawing keeps it whole.
  let bar = $state(0);
  // Something of the drawing is left under the foot.
  let more = $state(false);
  const mark = () => (more = !!box && box.scrollHeight - box.clientHeight - box.scrollTop > 0.5);

  $effect(() => {
    const el = box;
    if (!el) return;
    let frame = 0;
    const measure = () => {
      frame = 0;
      bar = el.offsetHeight - el.clientHeight;
    };
    const size = new ResizeObserver(() => (frame ||= requestAnimationFrame(measure)));
    size.observe(el);
    measure();
    return () => {
      cancelAnimationFrame(frame);
      size.disconnect();
    };
  });

  const width = $derived(Math.max(seen, minW));
  // Once, when the drawing is there: where the reader scrolled since is his.
  let ended = false;
  $effect(() => {
    if (!fromEnd || ended || !box || !(seen > 0 && height > 0)) return;
    ended = true;
    box.scrollLeft = fromEnd === true ? box.scrollWidth : fromEnd;
  });
  // With a `foot` (the hours of a drawing in time): where the card leaves less than `minH`, the box itself scrolls and the foot stays at its bottom.
  const height = $derived(h ?? (foot ? Math.max(tall, minH) : tall));
  const held = $derived(!!foot && height > tall);
  $effect(() => {
    void [held, height, tall];
    mark();
  });
</script>

<!-- A box that scrolls is a stop of the keyboard. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div class="box" class:fill={h === undefined} class:footed={!!foot} style:--min-h={`${minH}px`} style={h === undefined ? (foot ? undefined : `min-height: max(${minH}px, var(--draw-min, 0px))`) : `height: ${h + bar}px`} style:scroll-padding-bottom={held ? `${footH + 24}px` : undefined} bind:this={box} {@attach room((w, h) => { seen = w; tall = h; })} onscroll={mark} tabindex={width > seen || held ? 0 : undefined}>
  {#if seen > 0 && height > 0}
    <svg class="draw" {width} {height} viewBox={`0 0 ${width} ${height}`} font-size="13" role="group" aria-label={label}>
      {@render children(width, height)}
    </svg>
    {#if over}<div class="over" style="width: {width}px; height: {height}px">{@render over(width, height)}</div>{/if}
    {#if held}
      <div style="height: {height - footH}px"></div>
      <i class="more" class:on={more} style="bottom: {footH}px"></i>
      <svg class="draw foot" {width} height={footH} viewBox={`0 0 ${width} ${footH}`} font-size="13" aria-hidden="true">{@render foot!(width, footH)}</svg>
    {/if}
  {/if}
</div>

<style>
  .box {
    position: relative;
    width: 100%;
    min-width: 0;
    overflow: auto hidden;
  }
  .fill {
    flex: 1 1 0;
    height: 100%;
  }
  .footed {
    overflow: auto;
    min-height: max(var(--min-h), var(--draw-min, 0px));
  }
  /* Where the screen holds in the window (the media query of `Screen`), the box may be lower than its drawing. */
  @media (min-width: 1101px) and (min-height: 700px) {
    .footed {
      min-height: max(min(var(--min-h), 200px), var(--draw-min, 0px));
    }
  }
  svg.foot {
    position: sticky;
    pointer-events: none;
    bottom: 0;
    background: var(--surface);
  }
  svg.foot {
    display: block;
  }
  /* What goes on under the foot melts there, as in the column on the right. */
  .more {
    display: block;
    position: sticky;
    left: 0;
    height: 0;
    pointer-events: none;
  }
  .more.on::before {
    content: '';
    position: absolute;
    left: 0;
    bottom: 0;
    width: 100%;
    height: var(--s5);
    background: linear-gradient(to bottom, transparent, var(--surface));
  }
  svg:not(.foot) {
    position: absolute;
    top: 0;
    left: 0;
    display: block;
    font-variant-numeric: tabular-nums;
  }
  .over {
    position: absolute;
    top: 0;
    left: 0;
    pointer-events: none;
  }
  .over > :global(*) {
    pointer-events: auto;
  }
  svg :global(text) {
    fill: var(--text);
    font-family: var(--font);
  }
  svg :global(text.m) {
    fill: var(--muted);
  }
  svg :global(text.b) {
    font-weight: 600;
  }
  svg :global(text.bad) {
    fill: var(--bad-ink);
  }
  svg :global(text.warn) {
    fill: var(--warn-ink);
  }
  svg :global(text.ok) {
    fill: var(--ok-ink);
  }
</style>
