<script lang="ts">
  // The cause of the moment opened, standing on its hour: its box, the time it was gone, hatched and said, and when it came back. `y`: the
  // middle of its row; `h`: the height of its box. It is the anchor of what followed. Too near the edge for its return to stand after it,
  // the box says it. `DrawDefs` is on the screen.
  import { textWidth } from '../../lib/fitText';
  import DrawObject from '../group/draw/DrawObject.svelte';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import Bar from './Bar.svelte';
  import type { TallCtx } from './types';

  let { ctx, y, h }: { ctx: TallCtx; y: number; h: number } = $props();

  const f = $derived(ctx.focus!);
  const at = $derived(ctx.x(f.at));
  // Back after the frame: said at its edge, not drawn out there.
  const beyond = $derived(f.end !== undefined && f.end > f.to ? f.beyond : undefined);
  const edge = $derived(ctx.lens ? ctx.b : ctx.x1);
  const said = $derived(beyond ?? (f.end === undefined ? undefined : f.back));
  const room = $derived(said ? textWidth(said, '600 13px sans-serif') + 20 : 0);
  const near = $derived(!!said && !beyond && edge - room - 4 < at + 6);
  const back = $derived(near ? undefined : said);
  const bw = $derived(back ? room : 0);
  const end = $derived(f.end === undefined || beyond ? edge : ctx.x(f.end));
  const bx = $derived(Math.min(end, edge - bw - 4));
  const stop = $derived(back ? bx : end);
  const words = $derived(f.words && textWidth(f.words, '600 13px sans-serif') + 16 < stop - at ? f.words : undefined);
  const ww = $derived(words ? textWidth(words, '600 13px sans-serif') + 16 : 0);
  const sub = $derived(near ? `${f.sub}, ${said}` : f.sub);
  // As wide as its words, over the left edge of the frame when the cause stands near it.
  const w = $derived(Math.max(96, Math.min(260, Math.max(textWidth(f.title, '600 15px sans-serif'), textWidth(sub, '13px sans-serif')) + 64, at - ctx.x0 - 8)));
  const title = $derived(`${f.title}, ${sub}`);

  // Two lines need 44 px: a low row does not shrink the box under them.
  const bh = $derived(Math.max(44, h));

  $effect(() => ctx.anchor(f.id, at, y, bh));
  const later = $derived(beyond === undefined || !ctx.focusAt ? undefined : () => ctx.focusAt!(f.end!));
</script>

<g class="cause {f.tone}" class:alert={f.icon === 'bell'}>
  {#if stop > at}<rect class="gone" x={at} y={y - 9} width={stop - at} height="18" />{/if}
  {#if words}
    <rect class="paper" x={(at + stop) / 2 - ww / 2} y={y - 10} width={ww} height="20" rx="6" />
    <text class="b bad" x={(at + stop) / 2} y={y + 4.5} text-anchor="middle">{words}</text>
  {/if}
  <DrawPick label={title} pressed={ctx.chosen === f.id} onpick={() => ctx.pick(f.id)} zoom={ctx.zoom?.id === f.id ? { x: at - 2, y: y - bh / 2, name: ctx.zoom.name } : undefined} data-testid="lane-mark" data-id={f.id} data-tone={f.tone}>
    <DrawObject x={at - w} y={y - bh / 2} {w} h={bh} icon={f.icon} title={f.title} {sub} level={f.tone === 'bad' || f.tone === 'warn' ? f.tone : undefined} on />
  </DrawPick>
  {#snippet returned(words: string)}
    <Bar x={bx} to={bx + bw} y={y - 11} h={22} tone="grey" title={words} />
    <text class="b" x={bx + bw / 2} y={y + 4.5} text-anchor="middle">{words}</text>
  {/snippet}
  {#if back && later}
    <DrawPick label={back} pressed={false} onpick={later} data-testid="lane-beyond">{@render returned(back)}</DrawPick>
  {:else if back}
    {@render returned(back)}
  {/if}
</g>

<style>
  .gone {
    fill: url(#gd-stuck);
    opacity: 0.55;
  }
  /* An alert still rings: nothing stopped, so no hatching. */
  .alert .gone {
    fill: color-mix(in srgb, var(--bad) 14%, var(--surface));
    stroke: var(--bad);
    opacity: 1;
  }
  .paper {
    fill: var(--surface);
  }
</style>
