<script lang="ts">
  // The thin lane of events: everything counted by columns 5 px wide, the grave on top in its colour, and the cause standing in the frame.
  // What a gesture changed is labelled above them. `DrawDefs` is on the screen.
  import { textWidth } from '../../lib/fitText';
  import Cause from './Cause.svelte';
  import Link from './Link.svelte';
  import { KINDS, columns } from './columns';
  import type { TallCtx } from './types';

  let { ctx, origin }: { ctx: TallCtx; origin: (id: string | undefined) => { x: number; y: number; h?: number } | undefined } = $props();

  const cause = $derived(ctx.focus?.kind === 'cause');

  // Inside the frame of a cause, the cause is drawn instead.
  const paths = $derived.by(() => {
    const lane = ctx.lanes.events;
    return columns(ctx, [...(lane.cells ?? []), ...(cause && ctx.lens ? [] : (lane.inner ?? []))], ctx.y + ctx.h - 7, ctx.h - 18);
  });

  const TIE = { good: 'effect', warn: 'established', unknown: 'unknown' } as const;
  const said = (text: string) => textWidth(text, '12px sans-serif') + 18;

  // What somebody did and what it changed: a label on the hour it was seen, on a second row where the first is taken.
  const effects = $derived.by(() => {
    const taken = [0, 0];
    return [...(ctx.effects ?? [])]
      .sort((p, q) => p.at - q.at)
      .map((e) => {
        const at = ctx.x(e.at) + 16;
        const words = e.short && said(e.text) > (ctx.lens ? ctx.b : ctx.x1) - 8 - at ? e.short : e.text;
        const w = said(words);
        const x = Math.min(at, ctx.x1 - w);
        const row = taken[0] > x && taken[1] <= x ? 1 : 0;
        taken[row] = x + w + 4;
        return { e, x, w, words, y: ctx.y + 17 + row * 23 };
      });
  });
</script>

{#each KINDS as kind (kind)}
  {#if paths[kind]}<path class={kind} d={paths[kind]} />{/if}
{/each}
{#each effects as f (f.e.id)}
  {@const from = origin(f.e.from ?? ctx.focus?.id)}
  {#if from}<Link from={{ x: from.x, y: from.y }} to={{ x: f.x, y: f.y }} tie={TIE[f.e.tone]} n={6} />{/if}
{/each}
{#each effects as f (f.e.id)}
  <g class="effect {f.e.tone}" data-testid="lane-effect" data-id={f.e.id}>
    <rect x={f.x} y={f.y - 10} width={f.w} height="20" rx="6" />
    <text x={f.x + 9} y={f.y + 4.2} font-size="12">{f.words}</text>
  </g>
{/each}
{#if cause && ctx.focus?.row !== 'alerts'}<Cause {ctx} y={ctx.y + ctx.h / 2} h={Math.min(44, ctx.h - 12)} />{/if}

<style>
  .normal {
    fill: color-mix(in srgb, var(--muted) 36%, var(--surface));
  }
  .expected {
    fill: color-mix(in srgb, var(--warn) 40%, var(--surface));
  }
  .off {
    fill: color-mix(in srgb, var(--warn) 65%, var(--surface));
  }
  .warn {
    fill: var(--warn);
  }
  .bad {
    fill: var(--bad);
  }
  .effect rect {
    stroke: var(--disk);
    fill: var(--surface);
    stroke-dasharray: 3 3;
  }
  .effect.good rect {
    stroke: var(--ok);
    fill: color-mix(in srgb, var(--ok) 9%, var(--surface));
    stroke-dasharray: none;
  }
  .effect.warn rect {
    stroke: var(--warn);
    fill: color-mix(in srgb, var(--warn) 11%, var(--surface));
    stroke-dasharray: none;
  }
</style>
