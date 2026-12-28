<script lang="ts">
  // The thin lane of what people did: a sign each, named inside the frame when there is room; more than forty, columns of lilac outside it.
  // `DrawDefs` is on the screen.
  import { textWidth } from '../../lib/fitText';
  import DrawPick from '../group/draw/DrawPick.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Glyph from './Glyph.svelte';
  import Link from './Link.svelte';
  import type { TallCtx } from './types';

  let { ctx, origin }: { ctx: TallCtx; origin: (id: string | undefined) => { x: number; y: number; h?: number } | undefined } = $props();

  const lane = $derived(ctx.lanes.gestures);
  const mid = $derived(ctx.y + ctx.h / 2);
  const many = $derived((lane.total ?? 0) > 40 && !!lane.cells?.length);

  const drawn = $derived.by(() => {
    const signs = [...lane.items]
      .sort((p, q) => p.at - q.at)
      .filter((m) => !many || ctx.inside(m.at))
      .map((m) => ({ m, x: ctx.x(m.at), words: undefined as { at: number; anchor: 'start' | 'end'; said: string } | undefined }));
    // Words stand beside their sign, on the side that is free: over no other sign, over no other words.
    const busy = signs.filter((s) => ctx.inside(s.m.at)).map((s) => [s.x - 7, s.x + 7]);
    let row: string | undefined;
    for (const s of signs) {
      if (!ctx.inside(s.m.at) || s.m.minor || s.m.note) continue;
      // The account is named once for what it did in a row.
      const said = s.m.row !== undefined && s.m.row === row ? (s.m.short ?? s.m.text) : s.m.text;
      const w = textWidth(said, '12px sans-serif') + 2;
      for (const [from, anchor, at] of [[s.x + 10, 'start', s.x + 10], [s.x - 10 - w, 'end', s.x - 10]] as const) {
        if (from < ctx.a + 4 || from + w > ctx.b - 4 || busy.some(([p, q]) => from < q && from + w > p)) continue;
        busy.push([from, from + w]);
        s.words = { at, anchor, said };
        row = s.m.row;
        break;
      }
    }
    return signs;
  });

  const columns = $derived.by(() => {
    const top = Math.max(1, ...(lane.cells ?? []).map((c) => c.n));
    return (lane.cells ?? []).map((c) => {
      const h = 4 + ((ctx.h - 18) * c.n) / top;
      return { at: c.at, x: ctx.x(c.at), y: ctx.y + ctx.h - 7 - h, h };
    });
  });

  $effect(() => {
    const off = drawn.map((d) => ctx.anchor(d.m.id, d.x, mid));
    return () => off.forEach((take) => take());
  });
</script>

{#if many}
  {#each columns as c (c.at)}
    <rect class="column" x={c.x} y={c.y} width="5.5" height={c.h} rx="2" />
  {/each}
{/if}
{#each drawn as d (d.m.id)}
  {@const from = d.m.tie ? origin(d.m.from ?? ctx.focus?.id) : undefined}
  {#if from}<Link {from} to={{ x: d.x - 7, y: mid }} tie={d.m.tie!} n={d.m.count} />{/if}
{/each}
{#each drawn as d (d.m.id)}
  {@const picked = ctx.chosen === d.m.id}
  <DrawPick label={d.m.title} pressed={picked} onpick={() => ctx.pick(d.m.id)} zoom={ctx.zoom?.id === d.m.id ? { x: d.x + 8, y: mid - 8, name: ctx.zoom.name } : undefined} data-testid="lane-mark" data-id={d.m.id} data-tone={d.m.tone}>
    <title>{d.m.title}</title>
    {#if d.m.note}
      <!-- The pictogram has holes: the whole square takes the click. -->
      <rect x={d.x - 9} y={mid - 9} width="18" height="18" fill="transparent" />
      <DrawPicto name="annotation" x={d.x - 8} y={mid - 8} />
    {:else}
      <g class:faint={d.m.minor}><Glyph tone={d.m.tone} x={d.x} y={mid} r={d.m.minor ? 4 : 5.5} /></g>
    {/if}
    {#if d.words}<text x={d.words.at} y={mid + 4.2} font-size="12" text-anchor={d.words.anchor}>{d.words.said}</text>{/if}
    {#if picked}<circle class="chosen" cx={d.x} cy={mid} r="9" />{/if}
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
  .column {
    fill: url(#gt-read-chip);
    stroke: color-mix(in srgb, var(--series-2) 45%, var(--accent));
    stroke-width: 0.8;
  }
  .faint {
    opacity: 0.55;
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
