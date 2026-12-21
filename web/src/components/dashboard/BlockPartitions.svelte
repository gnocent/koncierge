<script lang="ts">
  // The body of a block of the form partitions: a bar per partition of a topic (or per run of consecutive partitions beyond 200), as tall as
  // its size, in a gradient (never a flat colour); hatched when a replica is out of the ISR; the mean dashed; a sentence under the bars.
  // The layout is dashboardPartitions.ts. A click opens the topic.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { layoutPartitions, runEnd } from '../../lib/dashboardPartitions';
  import { objectPath } from '../../lib/dashboardPage';
  import { bytes } from '../../lib/format';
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
  {#if layout.empty}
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
