<script lang="ts">
  import { rowTone } from './rows';
  // The open lane of History: the four origins, one line each, an empty one too; a bar for each intervention, its name where there is
  // room. A bar opens its object, except what was done outside, which has no detail. `DrawDefs` is on the screen.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Bar from '../../../components/lanes/Bar.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import LaneRow from '../../../components/lanes/LaneRow.svelte';
  import type { TallCtx, Tone } from '../../../components/lanes/types';
  import { textWidth } from '../../../lib/fitText';
  import { span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { OperationDetail } from '../../../lib/api/operations';
  import { unitName } from '../live/top';
  import { lineShapes, places, stepsOf, tallLines, STEPS_MOST } from './lanes';
  import type { Row, Words } from './rows';

  let { ctx, rows, words, detail }: { ctx: TallCtx; rows: Row[]; words: Words; detail?: OperationDetail | undefined } = $props();

  const lines = $derived(tallLines(rows, words));
  // The operation the moment is opened on, once its units are read.
  const opened = $derived(ctx.focus?.kind === 'operation' && detail && `op:${detail.operation.id}` === ctx.focus.id ? detail : undefined);
  const units = $derived((opened?.units ?? []).filter((u) => u.down));
  const at = $derived(places(ctx.y, ctx.h, Math.min(STEPS_MOST, units.length), rows.length > 12));
  const stairs = $derived(units.length ? stepsOf(units, ctx.x, at[0], ctx.focus!.end ?? ctx.now) : undefined);

  const name = (r: Row, inside: boolean) =>
    r.failed ? t('opb.h.bar.failed', { n: r.failed, of: r.total ?? r.failed })
    : r.cancelled ? t('opb.h.bar.cancelled', { name: r.short })
    : r.seen && inside ? t('opb.h.state.seen')
    : r.short;
  const width = (s: string) => textWidth(s, '12px sans-serif');

  // The bar of the operation opened gives way to its stairs.
  const drawn = $derived(lines.map((line, i) => lineShapes(stairs && i === 0 ? { ...line, rows: line.rows.filter((r) => r.id !== ctx.focus!.id) } : line, at[i], ctx, name, width)));

  // The card of the operation, before its first stop; the branch of what is expected leaves it.
  const card = $derived.by(() => {
    const f = ctx.focus;
    if (!stairs || !f) return undefined;
    const w = Math.max(textWidth(f.title, '600 13px sans-serif'), textWidth(f.sub, '12px sans-serif')) + 44;
    const x = Math.max(ctx.x0 + 4, ctx.x(f.at) - w - 16);
    return { id: f.id, x, y: at[0].y + at[0].h / 2 - 21, w, title: f.title, sub: f.sub };
  });
  $effect(() => (card ? ctx.anchor(card.id, card.x + card.w, card.y + 21, 0) : undefined));
  const unitOf = (id: string) => unitName(opened?.defs?.find((d) => d.id === id), id, words);

  const tone = (r: Row): Tone => rowTone(r);
  const said = (r: Row) =>
    [r.what, when(r.from / 1000, ctx.now / 1000), r.from < ctx.from ? t('opb.h.bar.before') : '', span(((r.to ?? ctx.now) - r.from) / 1000), r.state.words, r.by].filter(Boolean).join(', ');
</script>

{#each lines as line, i (line.origin)}
  <LaneRow {ctx} y={at[i].y} h={at[i].h} icon={line.icon} name={line.name} total={line.rows.length} />
  {#each drawn[i] as s (s.row.id)}
    {#snippet bar()}
      <Bar x={s.x} to={s.x + s.w} y={s.y} h={s.h} tone={tone(s.row)} look={s.row.cancelled ? 'cancelled' : s.row.origin === 'outside' ? 'outside' : 'solid'} open={s.open} before={s.cut ? s.x + 7 : undefined} title={said(s.row)} />
      {#if s.text}<text class={s.row.failed ? 'b bad' : 'm'} x={s.text.x} y={s.text.y} font-size="12" text-anchor={s.text.anchor}>{s.text.said}</text>{/if}
    {/snippet}
    {#if line.origin === 'outside'}
      <g data-testid="lane-mark" data-id={s.row.id}>{@render bar()}</g>
    {:else}
      {@const picked = ctx.chosen === s.row.id}
      <DrawPick label={said(s.row)} pressed={picked} onpick={() => ctx.pick(s.row.id)} data-testid="lane-mark" data-id={s.row.id}>
        {@render bar()}
        {#if picked}<rect class="chosen" x={s.x - 2} y={s.y - 2} width={s.w + 4} height={s.h + 4} rx="5" />{/if}
      </DrawPick>
    {/if}
  {/each}
{/each}

{#if stairs && card}
  <g data-testid="lane-mark" data-id={card.id}>
    <DrawPick label={card.title} pressed={ctx.chosen === card.id} onpick={() => ctx.pick(card.id)} data-testid="operations-past-moment">
      <rect class="card" x={card.x} y={card.y} width={card.w} height="42" rx="8" />
      <DrawPicto name="operations" x={card.x + 10} y={card.y + 13} />
      <text class="b" x={card.x + 34} y={card.y + 17}>{card.title}</text>
      <text class="m" x={card.x + 34} y={card.y + 33} font-size="12">{card.sub}</text>
    </DrawPick>
  </g>
  {@const h = Math.max(6, Math.min(14, stairs.rowH - 4))}
  {#each stairs.steps as s (s.unit)}
    <g data-testid="operations-past-step" data-unit={s.unit}>
      <title>{unitOf(s.unit)}</title>
      {#if s.after}<path class="step" d="M{s.after.x} {s.after.y}H{s.x0 + 3}V{s.y - h / 2}" />{/if}
      {#each s.parts as p, i (i)}
        <rect class="seg {p.kind}" x={p.x} y={s.y - h / 2} width={p.w} height={h} fill={p.kind === 'down' ? 'url(#gd-stuck)' : p.kind === 'checked' ? 'url(#gd-ok)' : undefined} />
      {/each}
      {#if stairs.rowH >= 12}
        {@const right = s.x1 + 8 + width(unitOf(s.unit)) < ctx.x1}
        <text x={right ? s.x1 + 8 : s.x0 - 8} y={s.y + 4.2} font-size="12" text-anchor={right ? 'start' : 'end'}>{unitOf(s.unit)}</text>
      {/if}
    </g>
  {/each}
  {#if stairs.more}<text class="m" x={ctx.x(ctx.focus!.at)} y={at[0].y + at[0].h - 4} font-size="12">{tn('opb.h.steps.more', stairs.more)}</text>{/if}
{/if}

<style>
  .card {
    fill: var(--surface);
    stroke: var(--accent);
    stroke-width: 1.6;
  }
  .step {
    fill: none;
    stroke: var(--mute);
    stroke-width: 1.4;
  }
  .down {
    opacity: 0.75;
  }
  .catching {
    fill: color-mix(in srgb, var(--warn) 28%, var(--surface));
    stroke: var(--warn);
  }
  .checked {
    stroke: var(--ok);
  }
  .review {
    fill: color-mix(in srgb, var(--bad) 28%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
