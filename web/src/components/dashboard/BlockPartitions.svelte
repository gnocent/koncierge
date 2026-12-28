<script lang="ts">
  // The body of a block of the form partitions: at present a bar per partition of a topic (or per run of consecutive partitions beyond 200), as tall as
  // its size; amber from twice the median; hatched when a replica is out of the ISR; the mean dashed; a sentence under the bars.
  // The layout is dashboardPartitions.ts. A click opens the topic.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { layoutPartitions, runEnd } from '../../lib/dashboardPartitions';
  import { objectPath } from '../../lib/dashboardPage';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { bytes, num } from '../../lib/format';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { current, grouped, lastKnown, twice, weigh } from '../../lib/dashboardTimeRows';
  import { span } from '../../lib/readout';
  import TimeRows, { type RowPlace, type TimeRow } from './TimeRows.svelte';
  import { t, tn } from '../../lib/i18n';
  import { hideTip, showTip } from '../../lib/tip';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `pa${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);

  // The runs of measured columns: [column, value].
  function runs(values: (number | null)[]): [number, number][][] {
    const out: [number, number][][] = [];
    values.forEach((v, c) => {
      if (v === null || v === undefined) return;
      if (values[c - 1] === null || values[c - 1] === undefined || !out.length) out.push([]);
      out[out.length - 1].push([c, v]);
    });
    return out;
  }

  const SUMMARY_H = 20; // the line of the sentence, under the drawing
  const layout = $derived(layoutPartitions(data.partitions, { w, h: Math.max(0, h - SUMMARY_H) }));
  const run = $derived(data.partitions?.packed ?? 0);
  const name = $derived(block.selection.names?.[0] ?? '');
  const href = $derived(objectPath(block.clusters[0] ?? '', 'topic', name));
  const mean = $derived(data.partitions?.mean ?? 0);

  const said = (id: number, size: number, under: boolean) =>
    [
      run > 0 ? t('dashboard.partitions.range', { from: id, to: runEnd(id, run, data.partitions?.last) }) : t('dashboard.partitions.one', { id }),
      bytes(size),
      under ? t('dashboard.partitions.under') : t('dashboard.partitions.insync'),
    ].join(' · ');

  // With a measure over time (data.partitions.time): a small area per partition (or range), one scale from zero for all.
  const tm = $derived(data.partitions?.time ?? undefined);
  const tCols = $derived(tm?.values[0]?.length ?? 0);
  const tUnit = $derived(chartUnit(tm?.unit ?? ''));
  const tMax = $derived(Math.max(0, ...(tm?.values ?? []).flat().map((v) => v ?? 0)));
  const tNow = $derived((tm?.values ?? []).map((row) => current(row)?.v));
  const weights = $derived(weigh(tNow));
  const ink = $derived(paintOf(inkOf(block.measure || 'topic_size')));
  const amber = paintOf('late', 60);
  const tPaint = (v: number | undefined) => (v !== undefined && twice(v, weights?.median) ? amber : ink);
  const tName = (i: number) => {
    const r = tm?.ranges[i];
    return !r ? '' : r.first === r.last ? `p${r.first}` : `p${r.first}–p${r.last}`;
  };
  const timesSaid = (name: string, times: number, others: number) => {
    const vars = { name, k: num(Math.round(times * 10) / 10) };
    return others ? tn('dashboard.partitions.timesOthers', others, vars) : t('dashboard.partitions.times', vars);
  };
  const tRows = $derived<TimeRow[]>(
    (tm?.ranges ?? []).map((r, i) => {
      const v = tNow[i];
      const old = v === undefined ? lastKnown(tm!.values[i]) : undefined;
      const step = tm!.step * 1000;
      return {
        name: tName(i),
        label: tName(i),
        title: tName(i),
        value: v === undefined ? '—' : figure(v, tUnit),
        valueTip: old && t('dashboard.horizon.last', { v: figure(old.v, tUnit), when: span(tm!.from * 1000 + old.i * step, step) }),
        colour: v !== undefined && twice(v, weights?.median) ? amber.text : undefined,
        attrs: { 'data-first': String(r.first), 'data-last': String(r.last) },
      };
    }),
  );
  const heaviest = $derived(tNow.map((v, i) => [v ?? -1, i]).sort((a, b) => b[0] - a[0]).map(([, i]) => i));
  const rest = (left: number[]) => {
    const packs = grouped(tm?.ranges ?? [], tNow, left);
    if (packs) return tn('dashboard.partitions.restRanges', left.length, { min: figure(packs.min, tUnit), max: figure(packs.max, tUnit) });
    const known = left.flatMap((i) => tNow[i] ?? []);
    return known.length ? tn('dashboard.partitions.rest', left.length, { min: figure(Math.min(...known), tUnit), max: figure(Math.max(...known), tUnit) }) : t('dashboard.more', { n: left.length });
  };
  // All the partitions of the topic, whatever the ranges group.
  const count = $derived((tm?.ranges ?? []).reduce((n, r) => n + r.last - r.first + 1, 0));
  const verdict = $derived.by(() => {
    const g = weights;
    if (!g || g.n < 2) return '';
    if (g.heavy) return timesSaid(tName(g.heavy.i), g.heavy.times, g.heavy.others);
    const packs = grouped(tm?.ranges ?? [], tNow);
    if (packs) return tn('dashboard.partitions.spreadRanges', tm!.ranges.length, { k: packs.k, min: figure(packs.min, tUnit), max: figure(packs.max, tUnit) });
    return tn('dashboard.partitions.spread', count, { min: figure(g.min, tUnit), max: figure(g.max, tUnit) });
  });
  const tSaid = (i: number, c: number) => {
    const v = tm?.values[i]?.[c];
    const step = (tm?.step ?? 0) * 1000;
    return `${tName(i)} · ${v === null || v === undefined ? t('dashboard.partitions.nomeasure') : figure(v, tUnit)} · ${span((tm?.from ?? 0) * 1000 + c * step, step)}`;
  };

  // The present: amber from twice the median, and the heaviest of them is named.
  const present = $derived(weigh((data.partitions?.parts ?? []).map((p) => p.bytes)));
  const heavy = (size: number) => twice(size, present?.median);

  const summary = $derived.by(() => {
    const s = layout.summary;
    if (layout.empty) return '';
    const sizes = s.single ? bytes(s.max) : t('dashboard.partitions.sizes', { min: bytes(s.min), max: bytes(s.max) });
    const what = s.packed > 0 ? t('dashboard.partitions.packs', { n: s.count, k: s.packed }) : t('dashboard.partitions.count', { n: s.count });
    const rep = s.under === 0 ? t('dashboard.partitions.all') : t(s.packed > 0 ? 'dashboard.partitions.nPacks' : 'dashboard.partitions.n', { n: s.under });
    const g = present;
    const id = g?.heavy && data.partitions?.parts[g.heavy.i].id;
    const named = g?.heavy && !s.packed ? timesSaid(`p${id}`, g.heavy.times, g.heavy.others) : '';
    return [named, what, sizes, rep].filter(Boolean).join(' · ');
  });
</script>

{#snippet areas(i: number, p: RowPlace)}
  {@const values = tm!.values[i]}
  {@const base = p.y + p.rh}
  {@const paint = tPaint(tNow[i])}
  {#each runs(values) as run (run[0][0])}
    {@const line = run.map(([c, v]) => `${p.x0 + c * p.cw},${base - (tMax > 0 ? (v / tMax) * (p.rh - 1) : 0)}`)}
    {@const from = p.x0 + run[0][0] * p.cw}
    {@const to = p.x0 + (run[run.length - 1][0] + 1) * p.cw}
    {@const first = line[0].split(',')[1]}
    {@const lastY = line[line.length - 1].split(',')[1]}
    {@const crest = `M${from},${first}L${run.map(([c], k) => `${p.x0 + (c + 0.5) * p.cw},${line[k].split(',')[1]}`).join('L')}L${to},${lastY}`}
    <path d="{crest}L{to},{base}L{from},{base}Z" fill={paint.chip} fill-opacity="0.7" />
    <path d={crest} fill="none" stroke={paint.line} stroke-width="1.4" />
  {/each}
  <line class="base" x1={p.x0} x2={p.x1} y1={base} y2={base} />
  {#each values as v, c (c)}
    <rect
      data-testid="partitions-time-cell"
      data-col={c}
      data-v={v === null || v === undefined ? '' : v}
      x={p.x0 + c * p.cw}
      y={p.y}
      width={p.cw}
      height={p.rh}
      fill={v === null || v === undefined ? `url(#${uid}-none)` : 'transparent'}
      role="presentation"
      onpointerenter={(e) => showTip(e.currentTarget, tSaid(i, c))}
      onpointerleave={(e) => hideTip(e.currentTarget)}
    />
  {/each}
{/snippet}

<div class="fill" class:time={!!tm} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-partitions" data-form={block.form} data-id={block.id}>
  {#if tm}
    <svg class="defs" width="0" height="0" aria-hidden="true">
      <defs>
        <pattern id="{uid}-none" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="5" stroke="var(--muted)" stroke-opacity="0.45" stroke-width="1" />
        </pattern>
      </defs>
    </svg>
    <TimeRows
      rows={tRows}
      cols={tCols}
      span={tCols * tm.step}
      draw={areas}
      testid="partitions-time"
      label={t('dashboard.partitions.timeDesc')}
      rowTestid="partitions-time-row"
      head={verdict}
      headTestid="partitions-time-verdict"
      notes={[t('dashboard.partitions.scale', { max: figure(tMax, tUnit) })]}
      noteTestid="partitions-time-legend"
      noteFrom={150}
      cut
      minPitch={16}
      gap={3}
      order={heaviest}
      others={rest}
    />
  {:else if layout.empty}
    <p class="muted" data-testid="dashboard-partitions-empty">{t('dashboard.partitions.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h - SUMMARY_H} viewBox="0 0 {w} {h - SUMMARY_H}" role="group" aria-label={t('dashboard.form.partitions')}>
      <defs>
        <pattern id="{uid}-hatch" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="5" style="stroke: var(--surface)" stroke-opacity="0.75" stroke-width="1.6" />
        </pattern>
      </defs>
      <a {href} aria-label={summary} data-testid="dashboard-partitions-link">
        {#each layout.bars as b (b.id)}
          <g
            class="bar"
            role="img"
            data-testid="dashboard-partitions-bar"
            data-id={b.id}
            data-under={b.under ? '1' : undefined}
            aria-label={said(b.id, b.bytes, b.under)}
            onpointerenter={(e) => showTip(e.currentTarget, said(b.id, b.bytes, b.under))}
            onpointerleave={(e) => hideTip(e.currentTarget)}
          >
            <rect x={b.x} y={layout.top} width={b.w} height={layout.bottom - layout.top} fill="transparent" />
            {#if b.h > 0}
              {@const paint = b.under ? paintOf('unread') : heavy(b.bytes) ? amber : ink}
              <rect x={b.x} y={b.y} width={b.w} height={b.h} rx="1.5" fill={paint.chip} stroke={paint.line} stroke-width={b.w > 4 ? 0.8 : 0} />
              {#if b.under}
                <rect x={b.x} y={b.y} width={b.w} height={b.h} rx="1.5" fill="url(#{uid}-hatch)" />
              {/if}
            {/if}
          </g>
        {/each}
      </a>
      {#if layout.mean !== null}
        <line x1="0" x2={w} y1={layout.mean} y2={layout.mean} class="mean" data-testid="dashboard-partitions-mean" />
        <text class="tick" x={w - 6} y={layout.mean - 4} text-anchor="end">{t('dashboard.partitions.mean', { size: bytes(mean) })}</text>
      {/if}
      {#each layout.ticks as k}
        <text class="tick" x={k.x} y={layout.bottom + 14} text-anchor="middle">{k.label}</text>
      {/each}
    </svg>
    <p class="summary" data-testid="dashboard-partitions-summary">{summary}</p>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  .time {
    display: flex;
    flex-direction: column;
  }
  .defs {
    width: 0;
    height: 0;
  }
  .base {
    stroke: var(--muted);
    stroke-opacity: 0.25;
  }
  svg {
    position: absolute;
    left: 0;
    top: 0;
    display: block;
  }
  text {
    font-size: var(--t1);
  }
  .tick {
    fill: var(--muted);
  }
  .mean {
    stroke: var(--text);
    stroke-width: 1.2;
    stroke-dasharray: 4 3;
    opacity: 0.7;
    pointer-events: none;
  }
  .summary {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    margin: 0;
    font-size: var(--t1);
    line-height: 20px;
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  a {
    cursor: pointer;
    outline: none;
  }
  .bar:hover rect:nth-child(2) {
    stroke: var(--text);
    stroke-width: 1.2;
  }
</style>
