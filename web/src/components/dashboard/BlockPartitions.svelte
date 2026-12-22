<script lang="ts">
  // The body of a block of the form partitions: a bar per partition of a topic (or per run of consecutive partitions beyond 200), as tall as
  // its size, in a gradient (never a flat colour); hatched when a replica is out of the ISR; the mean dashed; a sentence under the bars.
  // The layout is dashboardPartitions.ts. A click opens the topic.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { layoutPartitions, runEnd } from '../../lib/dashboardPartitions';
  import { objectPath } from '../../lib/dashboardPage';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { bytes, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { hideTip, showTip } from '../../lib/tip';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `pa${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);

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

  // With a measure over time (data.partitions.time): a heat map, a row per range of partitions, a column per step, one scale for the block.
  const tm = $derived(data.partitions?.time ?? undefined);
  const TLABEL_MIN = 44;
  const TLEGEND_H = 16;
  const tSmall = $derived(w < 240 || h < 130);
  const tLegend = $derived(!tSmall && h >= 150);
  // The label column follows the longest label (monospaced, 12 px), kept to a third of the block.
  const tLabelW = $derived(
    tSmall ? 0 : Math.min(Math.max(TLABEL_MIN, Math.ceil(Math.max(0, ...(tm?.ranges ?? []).map((_, i) => tName(i).length)) * 12 * 0.62) + 8), Math.max(TLABEL_MIN, w / 3)),
  );
  const tRows = $derived(tm?.ranges.length ?? 0);
  const tCols = $derived(tm?.values[0]?.length ?? 0);
  const tAreaH = $derived(Math.max(0, h - (tLegend ? TLEGEND_H + 4 : 0)));
  // The rows share the whole height: a topic of few partitions gives tall bands rather than an empty block.
  const tRowH = $derived(tRows > 0 ? Math.max(2, tAreaH / tRows) : 0);
  const tGap = $derived(tRowH >= 5 ? 1 : 0);
  const tCellW = $derived(tCols > 0 ? Math.max(0, (w - tLabelW) / tCols) : 0);
  const tUnit = $derived(chartUnit(tm?.unit ?? ''));
  const tRange = $derived.by(() => {
    let lo = Infinity;
    let hi = -Infinity;
    for (const row of tm?.values ?? []) for (const v of row) if (v !== null && v !== undefined) (lo = Math.min(lo, v)), (hi = Math.max(hi, v));
    return lo <= hi ? { lo, hi } : undefined;
  });
  const tCls = (v: number) => {
    const r = tRange;
    const pos = r && r.hi > r.lo ? (v - r.lo) / (r.hi - r.lo) : 0.5;
    return `var(--hm-a${Math.min(39, Math.max(0, Math.floor(pos * 40)))})`;
  };
  const tName = (i: number) => {
    const r = tm?.ranges[i];
    return !r ? '' : r.first === r.last ? `p${r.first}` : `p${r.first}–p${r.last}`;
  };
  const tSaid = (i: number, c: number) => {
    const v = tm?.values[i]?.[c];
    const when = timeOfDay(((tm?.from ?? 0) + c * (tm?.step ?? 0)) * 1000);
    return `${tName(i)} · ${v === null || v === undefined ? t('dashboard.partitions.nomeasure') : figure(v, tUnit)} · ${when}`;
  };
  function tMove(e: PointerEvent) {
    const el = e.currentTarget as SVGElement;
    const r = el.getBoundingClientRect();
    const c = Math.floor((e.clientX - r.left - tLabelW) / (tCellW || 1));
    const i = Math.floor((e.clientY - r.top) / (tRowH || 1));
    if (c < 0 || c >= tCols || i < 0 || i >= tRows) hideTip(el);
    else showTip(el, tSaid(i, c));
  }

  const summary = $derived.by(() => {
    const s = layout.summary;
    if (layout.empty) return '';
    const sizes = s.single ? bytes(s.max) : t('dashboard.partitions.sizes', { min: bytes(s.min), max: bytes(s.max) });
    const what = s.packed > 0 ? t('dashboard.partitions.packs', { n: s.count, k: s.packed }) : t('dashboard.partitions.count', { n: s.count });
    const rep = s.under === 0 ? t('dashboard.partitions.all') : t(s.packed > 0 ? 'dashboard.partitions.nPacks' : 'dashboard.partitions.n', { n: s.under });
    return `${what} · ${sizes} · ${rep}`;
  });
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-partitions" data-form={block.form} data-id={block.id}>
  {#if tm}
    {#if w > 0 && h > 0}
      <svg width={w} height={h} viewBox="0 0 {w} {h}" role="img" aria-label={t('dashboard.partitions.timeDesc')} data-testid="partitions-time" onpointermove={tMove} onpointerleave={(e) => hideTip(e.currentTarget)}>
        <defs>
          <pattern id="{uid}-none" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <line x1="0" y1="0" x2="0" y2="4" style="stroke: var(--muted)" stroke-opacity="0.35" stroke-width="1" />
          </pattern>
          <linearGradient id="{uid}-scale" x1="0" y1="0" x2="1" y2="0">
            {#each [0, 10, 20, 30, 39] as k}<stop offset={k / 39} style="stop-color: var(--hm-a{k})" />{/each}
          </linearGradient>
        </defs>
        {#each tm.values as row, i (i)}
          <g data-testid="partitions-time-row" data-first={tm.ranges[i].first} data-last={tm.ranges[i].last}>
            {#if tLabelW > 0 && tRowH >= 10}
              <text class="tick" x={tLabelW - 4} y={i * tRowH + tRowH / 2 + 4} text-anchor="end">{tName(i)}</text>
            {/if}
            {#each row as v, c (c)}
              <rect
                data-testid="partitions-time-cell"
                data-col={c}
                data-v={v === null || v === undefined ? '' : v}
                x={tLabelW + c * tCellW}
                y={i * tRowH}
                width={tCellW}
                height={Math.max(1, tRowH - tGap)}
                fill={v === null || v === undefined ? `url(#${uid}-none)` : tCls(v)}
              />
            {/each}
          </g>
        {/each}
        {#if tLegend && tRange}
          <g data-testid="partitions-time-legend">
            <text class="tick" x={tLabelW} y={h - 4}>{figure(tRange.lo, tUnit)}</text>
            <rect x={tLabelW + 56} y={h - TLEGEND_H + 2} width={Math.max(0, w - tLabelW - 112)} height="8" rx="3" fill="url(#{uid}-scale)" />
            <text class="tick" x={w} y={h - 4} text-anchor="end">{figure(tRange.hi, tUnit)}</text>
          </g>
        {/if}
      </svg>
    {/if}
  {:else if layout.empty}
    <p class="muted" data-testid="dashboard-partitions-empty">{t('dashboard.partitions.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h - SUMMARY_H} viewBox="0 0 {w} {h - SUMMARY_H}" role="group" aria-label={t('dashboard.form.partitions')}>
      <defs>
        <linearGradient id="{uid}-ok" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: color-mix(in srgb, var(--series-1) 90%, white 20%)" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--series-1) 35%, var(--surface))" />
        </linearGradient>
        <linearGradient id="{uid}-bad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: color-mix(in srgb, var(--bad) 85%, white 20%)" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--bad) 35%, var(--surface))" />
        </linearGradient>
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
              <rect x={b.x} y={b.y} width={b.w} height={b.h} rx="1.5" fill="url(#{uid}-{b.under ? 'bad' : 'ok'})" />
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
