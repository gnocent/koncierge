<script lang="ts">
  // The body of a dashboard block, drawn by its form: indicator (the tile of the strip), line and bars (AnswerChart without frame),
  // flow (FlowChart in two columns). An empty series says so; the cell is a flex column so that the drawing takes its height.
  import type { DashboardBlock, DashboardBlockData, FlowNode } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { blockChart, chartUnit } from '../../lib/dashboardChart';
  import { compactNumber, fitRows } from '../../lib/dashboardFit';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { locale } from '../../lib/format';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { t } from '../../lib/i18n';
  import AnswerChart from '../AnswerChart.svelte';
  import FlowChart from '../FlowChart.svelte';
  import Heat, { type HeatBlock, type HeatRow, type Said } from '../Heat.svelte';
  import { cruiseScale, hourWhen } from '../../lib/heat';
  import BlockClusters from './BlockClusters.svelte';
  import Indicators, { type Indicateur } from '../frame/Indicators.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const cluster = $derived(block.clusters[0] ?? '');
  const base = $derived(`/c/${encodeURIComponent(cluster)}`);
  const chart = $derived(block.form === 'line' || block.form === 'bars' ? blockChart(data, tr, titleOf(block, tr)) : undefined);
  // The topics of a flow lose the prefix they share with the title ("topics orders": "created.v1").
  const flowPrefix = $derived(data.flow ? commonPrefix((data.flow.topics ?? []).filter((n) => n.kind === 'topic').map((n) => n.name), titleOf(block, tr)) : '');

  const tile = (id: string, libelle: string, v: number, trend?: number, points?: { t: number; v: number }[]): Indicateur => {
    const step = points && points.length > 1 ? (points[points.length - 1].t - points[0].t) / (points.length - 1) : 0;
    return {
      id,
      valeur: figure(v, chartUnit(data.unit)),
      // Only a plain count has a short form: a size, a duration or a percentage is already short.
      court: ['bytes', 'bytes/s', 'seconds', 'percent', 'messages/s'].includes(chartUnit(data.unit)) ? undefined : compactNumber(v, locale()),
      libelle,
      tendance: trend === undefined ? undefined : trend > 0 ? 'up' : trend < 0 ? 'down' : 'flat',
      serie: points && points.length > 1 ? { cells: points.map((p) => p.v), from: points[0].t - step / 2, step } : undefined,
      // No link of its own (empty href): the ↗ of the block opens its object, and a second row of ↗ pushed the value out of a block one row high.
      href: '',
      testid: `dashboard-indicator-${id}`,
    };
  };
  const items = $derived.by(() => {
    if (block.form !== 'indicator') return [];
    if (data.cluster) return [tile('cluster', '', data.cluster.value)];
    const objs = data.objects.filter((o) => !o.gone && o.value !== undefined);
    // One tile: its label would repeat the title of the block.
    return objs.map((o) => tile(o.name, objs.length < 2 ? '' : o.name === 'sum' || o.name === 'max' ? titleOf(block, tr) : o.name, o.value as number, o.trend, o.points));
  });
  const heat = $derived(block.form === 'heat' ? data.heat : undefined);
  const empty = $derived(
    block.form === 'indicator'
      ? items.length === 0
      : block.form === 'cluster_state'
        ? !data.clusters?.length
        : block.form === 'flow'
        ? !data.flow || !data.flow.topics?.length
        : block.form === 'heat'
          ? !heat || !heat.rows.some((r) => r.cells.some((c) => c !== null))
          : !data.objects.some((o) => (block.form === 'bars' ? !o.gone && o.value !== undefined : (o.points?.length ?? 0) > 0)),
  );
  // The heatmap: one block, a row by object, the scale cruising around the median of the block.
  const heatUnit = $derived(chartUnit(data.unit));
  // The rows share the height of the body (pitch = height / rows, 9 px at least: 8 px of cell and the gap of 1 px), the axis of the days takes
  // 17 px; what does not fit is cut from the end and said in a last row « + N autres » (N counts what the server set aside).
  let heatH = $state(0);
  const AXIS_PX = 17;
  const HEAT_MIN = 9;
  const heatFit = $derived(heat ? fitRows(heatH - AXIS_PX, heat.rows.length, HEAT_MIN, data.more) : undefined);
  const heatPrefix = $derived(heat ? commonPrefix(heat.rows.map((r) => r.name), titleOf(block, tr)) : '');
  const heatRows = $derived(heat && heatFit ? heat.rows.slice(0, heatFit.shown).map((r) => ({ ...r, label: shortName(r.name, heatPrefix) })) : []);
  // The column of the names fits the names shown (9 px monospace, 5.4 px a character), between 2.6 and 9 rem.
  const heatLabelRem = $derived(Math.min(9, Math.max(2.6, (Math.max(0, ...heatRows.map((r) => r.label.length)) * 5.4 + 8) / 16)));
  const heatBlocks = $derived<HeatBlock[]>(
    heat
      ? [{ key: 'all', rows: heatRows.map((r): HeatRow => ({ key: r.name, label: r.label, title: r.name, cells: r.cells, sub: r.gone ? t('dashboard.gone.nodate', { name: r.name }) : undefined })) }]
      : [],
  );
  const heatScale = $derived(heat ? cruiseScale(heat.median, figure(heat.median, heatUnit)) : undefined);
  const describeHeat = (row: HeatRow, i: number, v: number): Said => ({ title: row.title, when: hourWhen(heat?.from ?? 0, heat?.step ?? 3600, i), value: figure(v, heatUnit) });
  const nodeHref = (n: FlowNode) => `${base}/${n.kind === 'group' ? 'g' : 't'}/${encodeURIComponent(n.name)}`;
</script>

<div class="body" class:grey={data.state !== 'ok'} data-testid="dashboard-body">
  {#if empty}
    <p class="muted" data-testid="dashboard-empty-series">{block.form === 'heat' ? t('dashboard.heat.empty') : t('dashboard.noPoint')}</p>
  {:else if block.form === 'indicator'}
    <Indicators {items} testid="dashboard-indicators" compact />
  {:else if block.form === 'cluster_state' && data.clusters}
    <BlockClusters rows={data.clusters} />
  {:else if heat && heatScale}
    <div class="draw heatbox" bind:clientHeight={heatH}>
      <Heat blocks={heatBlocks} scale={heatScale} labelRem={heatLabelRem} rowPx={Math.max(8, (heatFit?.pitch ?? HEAT_MIN) - 1)} bare legendTip={heat.hours < 8} from={heat.from} step={heat.step} hours={heat.hours} label={titleOf(block, tr)} legend={titleOf(block, tr)} describe={describeHeat} noHistoryText={() => t('dashboard.heat.empty')} testid="dashboard-heat" />
      {#if heatFit && heatFit.more > 0}<p class="more heatmore" style:height="{heatFit.pitch}px" data-testid="dashboard-more">{t('dashboard.more', { n: heatFit.more })}</p>{/if}
    </div>
  {:else if chart}
    <div class="draw"><AnswerChart {chart} bare /></div>
    {#if chart.moreText}<p class="more" data-testid="dashboard-more">{chart.moreText}</p>{/if}
  {:else if block.form === 'flow' && data.flow}
    <div class="draw">
      <FlowChart flow={data.flow} columns="topics-groups" href={nodeHref} trouble={nodeHref} animate={false} over="flux" zoom={() => null} exits={() => []} panel={false} mute={data.state !== 'ok'} prefix={flowPrefix} />
    </div>
  {/if}
</div>

<style>
  .body {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  .grey {
    opacity: 0.5;
  }
  .draw {
    flex: 1;
    min-height: 0;
  }
  .heatbox {
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .heatmore {
    flex: none;
    margin: 0;
    padding-left: var(--s2);
    line-height: 1;
    display: flex;
    align-items: center;
  }
  .more {
    font-size: var(--t2);
    opacity: 0.8;
  }
</style>
