<script lang="ts">
  // The open lane of the history of the alerts: one row for each object, what followed the cause tied to it, silences under the rows, who
  // took and what nobody saw on the bars; the objects left over in one row, as a curve. `DrawDefs` is on the screen.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Bar from '../../../components/lanes/Bar.svelte';
  import LaneRow from '../../../components/lanes/LaneRow.svelte';
  import Link from '../../../components/lanes/Link.svelte';
  import { GAP, place } from '../../../components/lanes/layout';
  import type { Mark, TallCtx } from '../../../components/lanes/types';
  import type { AlertEpisode } from '../../../lib/api/alerts';
  import { fitLines, textWidth } from '../../../lib/fitText';
  import { t, tk, tn } from '../../../lib/i18n';
  import { REST_ROW, ROW_LINE, barWords, tallRows, type TallRow } from './lanes';

  let { ctx, episodes }: { ctx: TallCtx; episodes: AlertEpisode[] } = $props();

  const FONT = '12px sans-serif';
  const HEAD = 32;
  const BAR = ROW_LINE - 2;
  const words = { t, tn, tk };
  const marks = $derived(ctx.lanes.alerts.items);
  const said = $derived(barWords(episodes, ctx.now, words));
  const unseen = $derived(new Set(episodes.filter((e) => e.closed && !e.seen.length).map((e) => `alert:${e.id}`)));
  const fit = $derived(tallRows(episodes, marks, ctx.h - HEAD - 6, ctx.x, ctx.x1, ctx.now, words));
  const spare = $derived(Math.max(0, Math.min(12, (ctx.h - HEAD - 6 - fit.rows.reduce((s, r) => s + r.need, fit.rest ? REST_ROW : 0)) / Math.max(1, fit.rows.length + (fit.rest ? 1 : 0)))));

  const rows = $derived.by(() => {
    let y = ctx.y + HEAD;
    return fit.rows.map((row) => {
      const h = row.need + spare;
      const at = { y, h };
      y += h;
      return { ...drawn(row, at.y + h / 2 - (row.lines.length * ROW_LINE) / 2), ...at, row };
    });
  });

  function drawn(row: TallRow, top: number) {
    const bars = row.lines.flatMap((line, i) =>
      line.map((m, j) => {
        // A bar is 5 px wide at least: one that just opened stays inside the drawing.
        const x = Math.min(ctx.x(m.at), ctx.x1 - 5);
        const to = m.open ? ctx.x1 : ctx.x(m.to!);
        const y = top + i * ROW_LINE + 1;
        const taken = m.taken !== undefined && m.taken >= ctx.from ? ctx.x(m.taken) : undefined;
        const dot = taken !== undefined && taken > x + 4 && taken < to - 3 ? taken : undefined;
        const eye = unseen.has(m.id);
        const edge = j + 1 < line.length ? ctx.x(line[j + 1].at) - 4 : ctx.x1;
        const text = said.get(m.id) ?? m.text;
        const need = textWidth(text, FONT) + 10;
        const prev = j ? Math.max(ctx.x(line[j - 1].to!), ctx.x(line[j - 1].at) + 5) : ctx.x0;
        const p = place({ x, to: eye ? to + 16 : to, need, x0: prev, x1: edge, lens: ctx.lens ? { a: ctx.a, b: ctx.b } : undefined, own: !!m.tie });
        const shift = dot !== undefined && p.anchor === 'start' && p.x < dot + 8 && p.x > dot - need ? dot + 8 - p.x : 0;
        const room = p.room - shift;
        return { m, x, to, y, dot, eye, words: { x: p.x + shift, anchor: p.anchor }, said: room < 40 ? '' : fitLines(text, room, FONT, 1) };
      }),
    );
    // One link for each way the row is tied to the cause.
    const links = (['established', 'time'] as const).flatMap((tie) => {
      const tied = bars.filter((b) => b.m.tie === tie);
      if (!tied.length) return [];
      const ys = tied.map((b) => b.y + BAR / 2);
      const x = Math.min(...tied.map((b) => b.x));
      const [low, high] = [Math.min(...ys), Math.max(...ys)];
      return [{ tie, x: high > low ? x - 5 : x, y: (low + high) / 2, n: tied.length, low, high }];
    });
    const silences = [...new Map(row.marks.flatMap((m) => m.silences ?? []).map((s) => [`${s.from}-${s.to}`, s])).values()].filter((s) => s.to > ctx.from && s.from < ctx.to);
    return { bars, links, silences };
  }

  // The cause stands in the lane under this one, on the line of its date.
  const from = $derived(ctx.focus?.kind === 'cause' ? { x: ctx.x(ctx.focus.at), y: ctx.y + ctx.h + GAP } : undefined);

  // How many of the objects left over rang at once, as a curve of steps.
  const rest = $derived.by(() => {
    const r = fit.rest;
    if (!r) return undefined;
    const y = ctx.y + HEAD + fit.rows.reduce((s, row) => s + row.need + spare, 0);
    const h = REST_ROW + spare;
    const base = y + h - 4;
    const edges = r.marks.flatMap((m): [number, number][] => [[Math.max(m.at, ctx.from), 1], ...(m.to === undefined ? [] : ([[m.to, -1]] as [number, number][]))]).sort((p, q) => p[0] - q[0] || p[1] - q[1]);
    const unit = (h - 11) / Math.max(1, r.most);
    let n = 0;
    let was = base;
    let line = `M${ctx.x0} ${base}`;
    for (const [at, step] of edges) {
      const x = ctx.x(at);
      n += step;
      line += `L${x} ${was}L${x} ${(was = base - n * unit)}`;
    }
    line += `L${ctx.x1} ${was}`;
    return { y, h, base, line, total: r.marks.length, name: tn('apast.rest.objects', r.objects), most: t('apast.rest.most', { most: r.most }) };
  });

  const bar = (m: Mark) => ({ label: m.title, pressed: m.id === ctx.chosen, onpick: () => ctx.pick(m.id) });
</script>

{#each rows as r (r.row.key)}
  <LaneRow {ctx} y={r.y} h={r.h} icon={r.row.marks[0].icon ?? 'bell'} name={r.row.name} total={r.row.count} />
  {#if from}
    {#each r.links as l (l.tie)}
      <Link {from} to={l} tie={l.tie} n={l.n} />
      {#if l.high > l.low}<path class="bracket" d="M{l.x + 4} {l.low - 7}h-4V{l.high + 7}h4" />{/if}
    {/each}
  {/if}
  {#each r.silences as s (`${s.from}-${s.to}`)}
    <path class="silence" d="M{ctx.x(s.from)} {r.y + r.h - 2}H{ctx.x(Math.min(s.to, ctx.to))}">
      <title>{t('apast.silence')}{s.by ? `, ${s.by}` : ''}{s.why ? ` : ${s.why}` : ''}</title>
    </path>
  {/each}
  {#each r.bars as b (b.m.id)}
    <DrawPick {...bar(b.m)} zoom={ctx.zoom?.id === b.m.id ? { x: Math.max(b.to, b.x + 5), y: b.y, name: ctx.zoom.name } : undefined} data-testid="lane-mark" data-id={b.m.id} data-tone={b.m.tone}>
      <Bar x={b.x} to={b.to} y={b.y} h={BAR} tone={b.m.tone} look={b.m.look} open={b.m.open} before={b.m.at < ctx.from ? b.x + 12 : undefined} title={b.m.title} />
      {#if b.dot !== undefined}<circle class="taken" cx={b.dot} cy={b.y + BAR / 2} r="4" />{/if}
      {#if b.eye}<g data-testid="lane-unseen"><title>{t('apast.unseen')}</title><DrawPicto name="eye-off" x={Math.max(b.x + 5, b.to) + 2} y={b.y + 1} size={13} /></g>{/if}
      <text x={b.words.x} y={b.y + BAR / 2 + 4.2} font-size="12" text-anchor={b.words.anchor}>{b.said}</text>
      {#if b.m.id === ctx.chosen}<rect class="chosen" x={b.x - 2} y={b.y - 2} width={Math.max(5, b.to - b.x) + 4} height={BAR + 4} rx="5" />{/if}
    </DrawPick>
  {/each}
{/each}

{#if rest}
  <g data-testid="alerts-past-rest">
    <LaneRow {ctx} y={rest.y} h={rest.h} icon="bell" name={rest.name} total={rest.total} />
    <path class="bed" d="{rest.line}L{ctx.x1} {rest.base}Z" />
    <path class="curve" d={rest.line} />
    <text x={ctx.x0 + 8} y={rest.base - 6} font-size="12">{rest.most}</text>
  </g>
{/if}

<style>
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .bracket {
    fill: none;
    stroke: color-mix(in srgb, var(--bad) 55%, var(--surface));
    stroke-width: 1.6;
  }
  .silence {
    stroke: color-mix(in srgb, var(--series-2) 45%, var(--accent));
    stroke-width: 3;
    stroke-linecap: round;
  }
  .taken {
    fill: color-mix(in srgb, var(--series-2) 45%, var(--accent));
    stroke: var(--surface);
    stroke-width: 1.5;
  }
  .bed {
    fill: color-mix(in srgb, var(--warn) 18%, transparent);
  }
  .curve {
    fill: none;
    stroke: var(--warn);
    stroke-width: 1.5;
  }
</style>
