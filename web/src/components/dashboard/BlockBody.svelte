<script lang="ts">
  // The body of a dashboard block, drawn by its form: indicator (the tile of the strip), line and bars (AnswerChart without frame),
  // flow (FlowChart in two columns). An empty series says so; the cell is a flex column so that the drawing takes its height.
  import type { DashboardBlock, DashboardBlockData, DashboardObject, FlowNode } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { curveLines, inkOf, objectLine, paintOf } from '../../lib/dashboardInk';
  import { blockChart, chartUnit, VALUE_UNITS } from '../../lib/dashboardChart';
  import { isPairs } from '../../lib/dashboardPage';
  import { compactNumber, titleNames, trendSense } from '../../lib/dashboardFit';
  import { atLeast } from '../../lib/dashboardPartial';
  import { commonPrefix } from '../../lib/dashboardNames';
  import { locale } from '../../lib/format';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { t } from '../../lib/i18n';
  import AnswerChart from '../AnswerChart.svelte';
  import FlowChart from '../FlowChart.svelte';
  import { spanWords } from '../../lib/heat';
  import BlockHeat from './BlockHeat.svelte';
  import BlockPeaks from './BlockPeaks.svelte';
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
  import BlockCumulative from './BlockCumulative.svelte';
  import BlockCandles from './BlockCandles.svelte';
  import BlockRidges from './BlockRidges.svelte';
  import BlockParallel from './BlockParallel.svelte';
  import BlockMarimekko from './BlockMarimekko.svelte';
  import Indicators, { type Indicateur } from '../frame/Indicators.svelte';

  let { block, data, wall = false }: { block: DashboardBlock; data: DashboardBlockData; wall?: boolean } = $props();

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const cluster = $derived(block.clusters[0] ?? '');
  const base = $derived(`/c/${encodeURIComponent(cluster)}`);
  const chart = $derived(block.form === 'line' || block.form === 'bars' ? blockChart(data, tr, titleOf(block, tr), isPairs(block)) : undefined);
  // The topics of a flow lose the prefix they share with the title ("topics orders": "created.v1").
  // The colour of the measure; for the curves and the bars, of each object.
  const last = (o: DashboardObject) => o.value ?? o.points?.at(-1)?.v;
  const curves = $derived(curveLines(block.measure, data.objects.map((o) => ({ name: o.name, value: last(o) }))));
  const racks = $derived(data.objects.map((o) => o.name).sort());
  const paint = $derived({
    style: [`--accent:${curves[0] ?? paintOf(inkOf(block.measure)).line}`, ...curves.slice(0, 4).map((c, i) => `--c${i + 1}:${c}`)].join(';'),
    item: (name: string, v: number) => objectLine(block.measure, name, v, racks),
  });
  const flowPrefix = $derived(data.flow ? commonPrefix((data.flow.topics ?? []).filter((n) => n.kind === 'topic').map((n) => n.name), titleOf(block, tr)) : '');

  // The words of the lines under a figure: the window of the block (« maintenant »: the trend is over 1 h), the measure said as a unit.
  const plain = $derived(!VALUE_UNITS.includes(chartUnit(data.unit)));
  const winOf = $derived(tr.t(`dashboard.window.${block.window === 'now' ? '1h' : block.window}`));
  const unitWord = $derived(tr.t(`dashboard.measure.${block.measure}`).replace(/\s*\(.*\)$/, '').toLowerCase());
  // A figure as short as its unit allows: a plain count is compacted, a size, a duration or a percentage is already short.
  const brief = (v: number) => (plain ? compactNumber(v, locale()) : figure(v, chartUnit(data.unit)));
  // A rate of messages is a bare number for `figure`: the unit is said, a title given by hand or by the assistant may not name it.
  const perSecond = $derived(chartUnit(data.unit) === 'messages/s');
  const said = (v: number) => (perSecond ? t('dashboard.ranking.rate', { v: brief(v) }) : figure(v, chartUnit(data.unit)));
  const tile = (id: string, libelle: string, v: number, trend?: number, points?: { t: number; v: number }[], of?: string, since?: number): Indicateur => {
    // A history shorter than the window says its real length: « en 31 h », not « en 7 j ».
    const win = since && Date.now() / 1000 - since >= 3600 ? spanWords(Math.round((Date.now() / 1000 - since) / 3600) * 3600) : winOf;
    const step = points && points.length > 1 ? (points[points.length - 1].t - points[0].t) / (points.length - 1) : 0;
    const sens = trendSense(trend, brief);
    return {
      id,
      valeur: said(v),
      // Only a plain count and a rate of messages have a short form: a size, a duration or a percentage is already short.
      court: plain || perSecond ? brief(v) : undefined,
      exacte: plain ? `${unitWord} · ${said(v)}` : perSecond ? said(v) : undefined,
      porteur: of,
      pastille: sens ? { sens, texte: sens === 'flat' ? t('dashboard.ind.flat', { window: win }) : t('dashboard.ind.trend', { arrow: sens === 'up' ? '▲' : '▼', delta: `${sens === 'up' ? '+' : '−'}${brief(Math.abs(trend as number))}`, window: win }) } : undefined,
      repere: points && points.length > 1 ? t('dashboard.ind.ref', { window: win, value: brief(points[0].v) }) : undefined,
      libelle,
      tendance: sens,
      serie: points && points.length > 1 ? { cells: points.map((p) => p.v), from: points[0].t - step / 2, step, read: (x: number) => (plain ? `${said(x)} ${unitWord}` : said(x)) } : undefined,
      // No link of its own (empty href): the ↗ of the block opens its object, and a second row of ↗ pushed the value out of a block one row high.
      href: '',
      testid: `dashboard-indicator-${id}`,
    };
  };
  const measured = (p: DashboardObject['value_partial']) => (p ? tr.t('dashboard.partial.measured', { n: p.measured, of: p.of }) : undefined);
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
    return objs.map((o) => {
      const it = tile(o.name, objs.length < 2 ? '' : o.name === 'sum' || o.name === 'max' ? title : o.name, o.value as number, o.trend, o.points, bearer(o), o.since);
      if (!o.value_partial) return it;
      return { ...it, valeur: atLeast(o, it.valeur), court: it.court && atLeast(o, it.court), porteur: [it.porteur, measured(o.value_partial)].filter(Boolean).join(' · ') };
    });
  });
  // Both forms of hours are drawn from the same grid.
  const inHours = $derived(block.form === 'heat' || block.form === 'peaks');
  const heat = $derived(inHours ? data.heat : undefined);
  // The forms multiples, treemap, topology, thread, events and saturation say their own empty state.
  const own = $derived(block.form === 'multiples' || block.form === 'treemap' || block.form === 'topology' || block.form === 'thread' || block.form === 'events' || block.form === 'saturation' || block.form === 'partitions' || block.form === 'matrix' || block.form === 'calendar' || block.form === 'quadrant' || block.form === 'ranking' || block.form === 'beforeafter' || block.form === 'waterfall' || block.form === 'deviation' || block.form === 'balance' || block.form === 'horizon' || block.form === 'cumulative' || block.form === 'candles' || block.form === 'ridges' || block.form === 'parallel' || block.form === 'marimekko');
  const empty = $derived(
    own
      ? false
      : block.form === 'indicator'
      ? items.length === 0
      : block.form === 'cluster_state'
        ? !data.clusters?.length
        : block.form === 'flow'
        ? !data.flow || !data.flow.topics?.length
        : inHours
          ? !heat || !heat.rows.some((r) => r.cells.some((c) => c !== null))
          : !data.objects.some((o) => (block.form === 'bars' ? !o.gone && o.value !== undefined : (o.points?.length ?? 0) > 0)),
  );
  const nodeHref = (n: FlowNode) => `${base}/${n.kind === 'group' ? 'g' : 't'}/${encodeURIComponent(n.name)}`;
</script>

<div class="body" class:grey={data.state !== 'ok'} data-testid="dashboard-body">
  {#if empty}
    <p class="muted" data-testid="dashboard-empty-series">{inHours ? t('dashboard.heat.empty') : t('dashboard.noPoint')}</p>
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
  {:else if block.form === 'cumulative'}
    <BlockCumulative {block} {data} />
  {:else if block.form === 'candles'}
    <BlockCandles {block} {data} />
  {:else if block.form === 'ridges'}
    <BlockRidges {block} {data} />
  {:else if block.form === 'parallel'}
    <BlockParallel {block} {data} />
  {:else if block.form === 'marimekko'}
    <BlockMarimekko {block} {data} />
  {:else if block.form === 'indicator'}
    <div class="inked" style={paint.style}><Indicators {items} testid="dashboard-indicators" compact maxFont={wall ? undefined : 24} /></div>
  {:else if block.form === 'cluster_state' && data.clusters}
    <BlockClusters rows={data.clusters} />
  {:else if heat && block.form === 'peaks'}
    <BlockPeaks {block} {data} />
  {:else if heat}
    <BlockHeat {block} {data} />
  {:else if chart}
    <div class="draw"><AnswerChart {chart} bare {paint} {wall} /></div>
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
    font-size: var(--t2);
  }
  .grey {
    opacity: 0.5;
  }
  .inked {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }
  .draw {
    flex: 1;
    min-height: 0;
  }
  .more {
    font-size: var(--t2);
    opacity: 0.8;
  }
</style>
