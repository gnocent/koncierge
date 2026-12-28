<script lang="ts">
  // The thin lane of operations: a bar each, its name in it, after it, before it, or under it where the neighbour leaves no room. More than a
  // dozen: the minor ones are small strips under the others. `DrawDefs` is on the screen.
  import { fitLines, fitMiddle, textWidth } from '../../lib/fitText';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import Bar from './Bar.svelte';
  import Link from './Link.svelte';
  import type { Mark, TallCtx } from './types';

  let { ctx, origin }: { ctx: TallCtx; origin: (id: string | undefined) => { x: number; y: number; h?: number } | undefined } = $props();

  const H = 15;
  const items = $derived(ctx.lanes.operations.items);
  const crowd = $derived(items.length > 12);
  const top = $derived(ctx.y + (ctx.h - 34) / 2 + (crowd ? -3 : 2));
  const end = (m: Mark) => (m.open || m.to === undefined ? ctx.x1 : ctx.x(m.to));

  const drawn = $derived.by(() => {
    const { a, b, x0, x1, lens } = ctx;
    const list = items.filter((m) => !crowd || !m.minor).sort((p, q) => p.at - q.at);
    // How far each of the two rows of words is taken: beside the bars, and under them.
    const taken = [x0, x0];
    return list.map((m, i) => {
      const x = ctx.x(m.at);
      const to = end(m);
      const w = Math.max(6, to - x);
      const text = ctx.inside(m.at) ? m.text : (m.short ?? m.text);
      const tw = textWidth(text, '12px sans-serif') + 6;
      const next = i + 1 < list.length ? ctx.x(list[i + 1].at) - 6 : x1;
      const lim = lens && x < a ? Math.min(a - 6, next) : next;
      let at: number;
      let anchor: 'start' | 'middle' | 'end' = 'start';
      let row = 0;
      let room = tw;
      if (m.look === 'seen') {
        if (w > tw) [at, anchor, room] = [x + w / 2, 'middle', w];
        else {
          at = Math.max(taken[1], lens && x < a && to > a ? a + 6 : x + 4);
          // From where it is written: a neighbour may have pushed it far from its bar.
          [row, room] = [1, Math.min(b - x - 12, (lens ? b : x1) - at - 8)];
        }
      } else if (lim - to > tw + 4) at = to + 6;
      else if (x - (lens && x > b ? Math.max(taken[0], b) : taken[0]) > tw + 26) [at, anchor] = [x - 6, 'end'];
      else {
        // A margin: a name that ends on the edge is cut by it.
        // Under a bar that starts in the frame, they stay in the frame when they hold there.
        const within = lens && x >= a && x <= b && b - 8 - tw >= Math.max(a + 6, taken[1] + 8);
        const right = lens && x < a ? a - 6 : within ? b - 8 : x1 - 8;
        at = Math.max(lens && x > b ? b + 6 : 0, taken[1] + 8, Math.min(x + w / 2 - tw / 2, right - tw));
        [row, room] = [1, right - at];
      }
      taken[row] = Math.max(taken[row], anchor === 'start' ? at + Math.min(tw, room) : to);
      taken[0] = Math.max(taken[0], to);
      // A sentence too long loses its aside before anything is cut.
      const brief = m.tight && room < tw - 6 ? m.tight : undefined;
      const need = brief ? textWidth(brief, '12px sans-serif') + 6 : tw;
      const said = room < need * 0.6 ? '' : (brief ? fitLines(brief, room + 2, '12px sans-serif', 1) : fitMiddle(text, room + 2, '12px sans-serif'));
      return { m, x, to: x + w, words: { at, anchor, y: top + (row ? 28 : 11.5), said } };
    });
  });

  $effect(() => {
    const off = drawn.map((d) => ctx.anchor(d.m.id, d.x, top + H / 2, H));
    return () => off.forEach((take) => take());
  });
</script>

{#if crowd}
  {#each items.filter((m) => m.minor) as m (m.id)}
    {@const x = ctx.x(m.at)}
    <rect class="minor" class:seen={m.look === 'seen'} {x} y={ctx.y + ctx.h - 9} width={Math.max(3, Math.min(end(m), ctx.lens && x < ctx.a ? ctx.a : ctx.x1) - x)} height="4" rx="1.5" />
  {/each}
{/if}
{#each drawn as d (d.m.id)}
  {@const from = d.m.tie ? origin(d.m.from ?? ctx.focus?.id) : undefined}
  {#if from}<Link {from} to={{ x: d.m.tie === 'effect' ? d.to : d.x, y: top + H / 2 }} tie={d.m.tie!} n={d.m.count} />{/if}
{/each}
{#each drawn as d (d.m.id)}
  {@const picked = ctx.chosen === d.m.id}
  <DrawPick label={d.m.title} pressed={picked} onpick={() => ctx.pick(d.m.id)} data-testid="lane-mark" data-id={d.m.id} data-tone={d.m.tone}>
    <Bar x={d.x} to={d.to} y={top} h={H} tone={d.m.tone} look={d.m.look === 'seen' ? 'cancelled' : d.m.look} open={d.m.open} title={d.m.title} />
    <text x={d.words.at} y={d.words.y} font-size="12" text-anchor={d.words.anchor}>{d.words.said}</text>
    {#if picked}<rect class="chosen" x={d.x - 2} y={top - 2} width={d.to - d.x + 4} height={H + 4} rx="5" />{/if}
  </DrawPick>
{/each}

<style>
  /* The line of the moment passes behind the words, not through them. */
  text {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .minor {
    fill: color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  .minor.seen {
    fill: var(--warn);
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
