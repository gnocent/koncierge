<script lang="ts">
  // The body of a dashboard block, drawn by its form: indicator (the tile of the strip), line and bars (AnswerChart without frame),
  // flow (FlowChart in two columns). An empty series says so; the cell is a flex column so that the drawing takes its height.
  import type { DashboardBlock, DashboardBlockData, FlowNode } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { blockChart, chartUnit, VALUE_UNITS } from '../../lib/dashboardChart';
  import { compactNumber, fitRows, heatLabelRem as heatLabelRemOf, heatValueRem, titleNames, trendSense } from '../../lib/dashboardFit';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { objectLabel } from '../../lib/dashboardPage';
  import { locale } from '../../lib/format';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { t } from '../../lib/i18n';
  import AnswerChart from '../AnswerChart.svelte';
  import FlowChart from '../FlowChart.svelte';
  import Heat, { type HeatBlock, type HeatRow, type Said } from '../Heat.svelte';
  import { cruiseScale, hourWhen, lastValue, rowScale } from '../../lib/heat';
  import BlockClusters from './BlockClusters.svelte';
  import BlockMultiples from './BlockMultiples.svelte';
  import BlockTreemap from './BlockTreemap.svelte';
  import BlockTopology from './BlockTopology.svelte';
  import BlockThread from './BlockThread.svelte';
  import BlockEvents from './BlockEvents.svelte';
  import BlockSaturation from './BlockSaturation.svelte';
  import BlockPartitions from './BlockPartitions.svelte';
  import BlockMatrix from './BlockMatrix.svelte';
  import BlockCalendar from './BlockCalendar.svelte';
  import BlockQuadrant from './BlockQuadrant.svelte';
  import BlockRanking from './BlockRanking.svelte';
  import BlockBeforeAfter from './BlockBeforeAfter.svelte';
  import BlockWaterfall from './BlockWaterfall.svelte';
  import BlockDeviation from './BlockDeviation.svelte';
  import BlockBalance from './BlockBalance.svelte';
  import BlockHorizon from './BlockHorizon.svelte';
  import Indicators, { type Indicateur } from '../frame/Indicators.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const cluster = $derived(block.clusters[0] ?? '');
  const base = $derived(`/c/${encodeURIComponent(cluster)}`);
  const chart = $derived(block.form === 'line' || block.form === 'bars' ? blockChart(data, tr, titleOf(block, tr)) : undefined);
  // The topics of a flow lose the prefix they share with the title ("topics orders": "created.v1").
  const flowPrefix = $derived(data.flow ? commonPrefix((data.flow.topics ?? []).filter((n) => n.kind === 'topic').map((n) => n.name), titleOf(block, tr)) : '');

  // The words of the lines under a figure: the window of the block (« maintenant »: the trend is over 1 h), the measure said as a unit.
  const plain = $derived(!VALUE_UNITS.includes(chartUnit(data.unit)));
  const win = $derived(tr.t(`dashboard.window.${block.window === 'now' ? '1h' : block.window}`));
  const unitWord = $derived(tr.t(`dashboard.measure.${block.measure}`).replace(/\s*\(.*\)$/, '').toLowerCase());
  // A figure as short as its unit allows: a plain count is compacted, a size, a duration or a percentage is already short.
  const brief = (v: number) => (plain ? compactNumber(v, locale()) : figure(v, chartUnit(data.unit)));
  const tile = (id: string, libelle: string, v: number, trend?: number, points?: { t: number; v: number }[], of?: string): Indicateur => {
    const step = points && points.length > 1 ? (points[points.length - 1].t - points[0].t) / (points.length - 1) : 0;
    const sens = trendSense(trend, brief);
    return {
      id,
      valeur: figure(v, chartUnit(data.unit)),
      // Only a plain count has a short form: a size, a duration or a percentage is already short.
      court: plain ? compactNumber(v, locale()) : undefined,
      exacte: plain ? `${unitWord} · ${figure(v, chartUnit(data.unit))}` : undefined,
      porteur: of,
      pastille: sens ? { sens, texte: sens === 'flat' ? t('dashboard.ind.flat', { window: win }) : t('dashboard.ind.trend', { arrow: sens === 'up' ? '▲' : '▼', delta: `${sens === 'up' ? '+' : '−'}${brief(Math.abs(trend as number))}`, window: win }) } : undefined,
      repere: points && points.length > 1 ? t('dashboard.ind.ref', { window: win, value: brief(points[0].v) }) : undefined,
      libelle,
      tendance: sens,
      serie: points && points.length > 1 ? { cells: points.map((p) => p.v), from: points[0].t - step / 2, step, read: (x: number) => (plain ? `${figure(x, chartUnit(data.unit))} ${unitWord}` : figure(x, chartUnit(data.unit))) } : undefined,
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
    // The bearer under the figure: the object that holds the maximum, or the only object drawn when the title does not name it
    // (a "top 1": « Le broker au plus fort disque » says which broker). A bare number gets its kind ("broker 2").
    const title = titleOf(block, tr);
    const bearer = (o: (typeof objs)[number]) => {
      const n = block.reduce === 'max' ? o.of : objs.length === 1 && o.name !== 'sum' && o.name !== 'max' ? o.name : undefined;
      if (!n || titleNames(title, n)) return undefined;
      return /^\d+$/.test(n) ? `${block.object} ${n}` : n;
    };
    return objs.map((o) => tile(o.name, objs.length < 2 ? '' : o.name === 'sum' || o.name === 'max' ? title : o.name, o.value as number, o.trend, o.points, bearer(o)));
  });
  const heat = $derived(block.form === 'heat' ? data.heat : undefined);
  // The forms multiples, treemap, topology, thread, events and saturation say their own empty state.
  const own = $derived(block.form === 'multiples' || block.form === 'treemap' || block.form === 'topology' || block.form === 'thread' || block.form === 'events' || block.form === 'saturation' || block.form === 'partitions' || block.form === 'matrix' || block.form === 'calendar' || block.form === 'quadrant' || block.form === 'ranking' || block.form === 'beforeafter' || block.form === 'waterfall' || block.form === 'deviation' || block.form === 'balance' || block.form === 'horizon');
  const empty = $derived(
    own
      ? false
      : block.form === 'indicator'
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
  // The legend is a line under the grid (16 px and its gap of 4); with less room than that line and two data rows it goes into a bubble.
  let heatH = $state(0);
  let heatW = $state(0);
  const AXIS_PX = 17;
  const HEAT_MIN = 9;
  const LEGEND_PX = 20;
  const legendLine = $derived(!!heat && heat.hours >= 8 && heatH - AXIS_PX >= LEGEND_PX + 2 * HEAT_MIN);
  const heatFit = $derived(heat ? fitRows(heatH - AXIS_PX - (legendLine ? LEGEND_PX : 0), heat.rows.length, HEAT_MIN, data.more) : undefined);
  const heatPrefix = $derived(heat ? commonPrefix(heat.rows.map((r) => objectLabel(r.name)), titleOf(block, tr)) : '');
  const heatRows = $derived(heat && heatFit ? heat.rows.slice(0, heatFit.shown).map((r) => ({ ...r, label: shortName(objectLabel(r.name), heatPrefix) })) : []);
  // The column of the names fits the longest name shown (9 px monospace, 5.4 px a character), 2.6 rem at least, 40 % of the block at most;
  // beyond, the name is cut at its end and the whole name is in its bubble (the title of the row).
  const heatLabelRem = $derived(heatLabelRemOf(heatW, Math.max(0, ...heatRows.map((r) => r.label.length))));
  const heatValueW = $derived(heatValueRem(Math.max(0, ...heatRows.map((r) => (lastValue(r.cells) === undefined ? 0 : figure(lastValue(r.cells) as number, heatUnit).length)))));
  const heatBlocks = $derived<HeatBlock[]>(
    heat
      ? [{ key: 'all', rows: heatRows.map((r): HeatRow => ({ key: r.name, label: r.label, title: objectLabel(r.name), cells: r.cells, scale: rowScale(r.cells), value: lastValue(r.cells) === undefined ? undefined : figure(lastValue(r.cells) as number, heatUnit), sub: r.gone ? t('dashboard.gone.nodate', { name: objectLabel(r.name) }) : undefined })) }]
      : [],
  );
  const heatScale = $derived(heat ? cruiseScale(heat.median, figure(heat.median, heatUnit)) : undefined);
  const describeHeat = (row: HeatRow, i: number, v: number): Said => ({ title: row.title, when: hourWhen(heat?.from ?? 0, heat?.step ?? 3600, i), value: figure(v, heatUnit) });
  const nodeHref = (n: FlowNode) => `${base}/${n.kind === 'group' ? 'g' : 't'}/${encodeURIComponent(n.name)}`;
</script>

<div class="body" class:grey={data.state !== 'ok'} data-testid="dashboard-body">
  {#if empty}
    <p class="muted" data-testid="dashboard-empty-series">{block.form === 'heat' ? t('dashboard.heat.empty') : t('dashboard.noPoint')}</p>
  {:else if block.form === 'multiples'}
    <BlockMultiples {block} {data} />
  {:else if block.form === 'treemap'}
    <BlockTreemap {block} {data} />
  {:else if block.form === 'topology'}
    <BlockTopology {block} {data} />
  {:else if block.form === 'thread'}
    <BlockThread {block} {data} />
  {:else if block.form === 'events'}
    <BlockEvents {block} {data} />
  {:else if block.form === 'saturation'}
    <BlockSaturation {block} {data} />
  {:else if block.form === 'partitions'}
    <BlockPartitions {block} {data} />
  {:else if block.form === 'matrix'}
    <BlockMatrix {block} {data} />
  {:else if block.form === 'calendar'}
    <BlockCalendar {block} {data} />
  {:else if block.form === 'quadrant'}
    <BlockQuadrant {block} {data} />
  {:else if block.form === 'ranking'}
    <BlockRanking {block} {data} />
  {:else if block.form === 'beforeafter'}
    <BlockBeforeAfter {block} {data} />
  {:else if block.form === 'waterfall'}
    <BlockWaterfall {block} {data} />
  {:else if block.form === 'deviation'}
    <BlockDeviation {block} {data} />
  {:else if block.form === 'balance'}
    <BlockBalance {block} {data} />
  {:else if block.form === 'horizon'}
    <BlockHorizon {block} {data} />
  {:else if block.form === 'indicator'}
    <Indicators {items} testid="dashboard-indicators" compact />
  {:else if block.form === 'cluster_state' && data.clusters}
    <BlockClusters rows={data.clusters} />
  {:else if heat && heatScale}
    <div class="draw heatbox" bind:clientHeight={heatH} bind:clientWidth={heatW}>
      <Heat blocks={heatBlocks} scale={heatScale} labelRem={heatLabelRem} valueRem={heatValueW} rowPx={Math.max(8, (heatFit?.pitch ?? HEAT_MIN) - 1)} bare legendTip={!legendLine} from={heat.from} step={heat.step} hours={heat.hours} label={titleOf(block, tr)} legend={titleOf(block, tr)} describe={describeHeat} noHistoryText={() => t('dashboard.heat.empty')} testid="dashboard-heat" />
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
