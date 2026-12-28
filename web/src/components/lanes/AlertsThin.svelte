<script lang="ts">
  // The thin lane of alerts: one bar a line, as many lines as `gather` leaves it, what followed the cause tied to it. `DrawDefs` is on the screen.
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import Bar from './Bar.svelte';
  import Link from './Link.svelte';
  import Cause from './Cause.svelte';
  import { BOX, LINE, counted, gather, place, type Line } from './layout';
  import type { TallCtx } from './types';

  let { ctx, origin }: { ctx: TallCtx; origin: (id: string | undefined) => { x: number; y: number; h?: number } | undefined } = $props();

  const FONT = '12px sans-serif';
  const BAR = LINE - 3;
  const items = $derived(ctx.lanes.alerts.items);

  // A cause whose object has no row of its own among the events stands here, over the lines.
  const box = $derived(ctx.focus?.kind === 'cause' && ctx.focus.row === 'alerts' ? BOX : 0);

  // What a line counts, said. All of the lane under an operation, or when no other line is drawn: « alerts », not « others ».
  function label(l: Line, only: boolean): string {
    if (l.kind === 'one') return l.marks[0].text;
    if (l.kind === 'group') return l.marks[0].group!.many(l.n);
    const said = counted(l, ctx.focus?.kind === 'operation' || (only && !box));
    return tn(said.key, said.n, { total: said.total });
  }

  const lines = $derived.by(() => {
    const y0 = ctx.y + box + (items.length > 1 || ctx.expected ? 5 : (ctx.h - box - LINE) / 2);
    // What is expected takes the line under the first.
    const gathered = gather(items, ctx.expected ? 1 : Math.max(1, Math.floor((ctx.h - box - 8) / LINE)));
    return gathered.map((l, i) => {
      const one = l.kind === 'one' ? l.marks[0] : undefined;
      const tie = l.marks.find((m) => m.tie === 'established')?.tie ?? l.marks.find((m) => m.tie)?.tie;
      const early = l.from < ctx.from;
      const x = ctx.x(l.from);
      const to = l.open ? ctx.x1 : ctx.x(l.to!);
      const y = y0 + i * LINE + 1.5;
      const full = label(l, gathered.length === 1);
      const words = place({ x, to, need: textWidth(full, FONT) + 10, x0: ctx.x0, x1: ctx.x1, lens: ctx.lens ? { a: ctx.a, b: ctx.b } : undefined, own: !!tie });
      const long = one?.short && textWidth(full, FONT) > words.room ? one.short : full;
      // Past the cut of a bar begun before the scale.
      const shift = early && words.anchor === 'start' && words.x < x + 18 ? x + 20 - words.x : 0;
      const said = fitMiddle(long, words.room - shift, FONT);
      // Words written beside a bar (one opened just now is a few pixels wide) stand on a ground of its colour that joins them to it.
      const wx = words.x + shift;
      const tw = textWidth(said, FONT) + 6;
      const chip = words.anchor === 'end' ? { x: wx - tw, w: x - wx + tw } : wx >= Math.max(to, x + 5) ? { x: Math.max(to, x + 5), w: wx + tw - Math.max(to, x + 5) } : undefined;
      return {
        chip,
        line: l,
        tie,
        x,
        to,
        y,
        before: early ? x + 12 : undefined,
        title: one ? one.title : full,
        said,
        words: { ...words, x: wx },
        id: l.kind === 'rest' ? undefined : l.marks[0].id,
      };
    });
  });

  // What an operation expects, and that nothing will ring for.
  const hoped = $derived.by(() => {
    const e = ctx.expected;
    if (!e) return undefined;
    const x = ctx.x(e.from);
    const to = ctx.x(e.to);
    const said = textWidth(e.text, FONT) + 18 < to - x ? e.text : e.short;
    return { x, to, y: ctx.y + (items.length ? 32 : 20), said, title: e.text, from: e.from_id };
  });
</script>

{#each lines as l (l.y)}
  {@const from = l.tie ? origin(l.line.marks.find((m) => m.tie)?.from ?? ctx.focus?.id) : undefined}
  {#if from}<Link {from} to={{ x: l.tie === 'effect' ? l.to : l.x, y: l.y + BAR / 2 }} tie={l.tie!} n={l.line.n} />{/if}
{/each}
{#each lines as l (l.y)}
  {#snippet drawn()}
    {#if l.chip}<rect class="chip {l.line.tone}" x={l.chip.x} y={l.y} width={Math.max(0, l.chip.w)} height={BAR} rx="4" />{/if}
    <Bar x={l.x} to={l.to} y={l.y} h={BAR} tone={l.line.tone} look={l.line.kind === 'one' ? l.line.marks[0].look : undefined} open={l.line.open} before={l.before} title={l.title} />
    <text x={l.words.x} y={l.y + BAR / 2 + 4.2} font-size="12" text-anchor={l.words.anchor}>{l.said}</text>
  {/snippet}
  {#if l.id}
    {@const picked = l.line.marks.some((m) => m.id === ctx.chosen)}
    <DrawPick label={l.title} pressed={picked} onpick={() => ctx.pick(l.id!)} zoom={ctx.zoom?.id === l.id ? { x: Math.max(l.to, l.x + 8), y: l.y, name: ctx.zoom.name } : undefined} data-testid="lane-mark" data-id={l.id} data-tone={l.line.tone}>
      {@render drawn()}
      {#if picked}<rect class="chosen" x={l.x - 2} y={l.y - 2} width={Math.max(5, l.to - l.x) + 4} height={BAR + 4} rx="5" />{/if}
    </DrawPick>
  {:else}
    <g data-testid="lane-mark" data-tone={l.line.tone}>{@render drawn()}</g>
  {/if}
{/each}

{#if box}<Cause {ctx} y={ctx.y + BOX / 2} h={BOX - 8} />{/if}

{#if hoped}
  {@const from = origin(hoped.from)}
  {#if from}<Link {from} to={{ x: hoped.x, y: hoped.y }} tie="expected" />{/if}
  <Bar x={hoped.x} to={hoped.to} y={hoped.y - 8} h={16} tone="expected" title={hoped.title} />
  <text x={hoped.x + 8} y={hoped.y + 4.2} font-size="12">{hoped.said}</text>
{/if}

<style>
  .chip {
    --ink: var(--muted);
    fill: color-mix(in srgb, var(--ink) 9%, var(--surface));
  }
  .chip.bad {
    --ink: var(--bad);
  }
  .chip.warn {
    --ink: var(--warn);
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
