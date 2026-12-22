<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `beforeafter`: two columns, the period before and the last one, one stroke per object from the left to the right, climbing or
  // falling on a common scale; the name and the change are written at the right, an object new in the last period only has its right end.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { insideAnchor, spreadLabels } from '../../lib/dashboardLabels';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { locale, tz } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `ba${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state('ui-monospace, monospace');
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const PX = 12; // the smallest size of the charter
  const LINE = 15; // the height one label takes
  const HEAD = 20;
  const FOOT = 20;
  const font = $derived(`${PX}px ${mono}`);

  const ba = $derived(data.beforeafter);
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(ba?.unit ?? ''));
  const exact = (v: number) => figure(v, unit);

  // The age of the first column: the start of its hour against the end of the last one, in hours or in days.
  const ago = $derived.by(() => {
    if (!ba) return '';
    const hours = Math.max(1, Math.round((ba.after[1] - ba.before[0]) / 3600));
    return hours >= 48 && hours % 24 === 0 ? t('dashboard.beforeafter.agoDays', { n: hours / 24 }) : t('dashboard.beforeafter.agoHours', { n: hours });
  });

  const isNew = (r: { before: number | null; change: number | null }) => r.change == null || r.before == null || r.before === 0;
  const changeText = (c: number | null) => {
    if (c == null) return t('dashboard.beforeafter.new');
    if (c > 4) return `× ${Math.round(1 + c)}`;
    const n = Math.round(Math.abs(c) * 100);
    return `${c < 0 ? '−' : '+'} ${n} %`;
  };

  const plot = $derived({ top: HEAD + 8, bottom: Math.max(HEAD + 8, h - FOOT) });
  // One label per line, the first on the top of the body, the last on its bottom.
  const cap = $derived(Math.max(0, Math.floor((plot.bottom - plot.top) / LINE) + 1));
  const shown = $derived((ba?.rows ?? []).filter((r) => r.after != null).slice(0, cap));
  // The rows that do not fit are the weakest of the route (it comes by strength), counted in the foot with the "under 25 %" ones.
  const hidden = $derived(Math.max(0, (ba?.rows ?? []).filter((r) => r.after != null).length - shown.length));
  // The common scale: logarithmic so that a small object next to a big one stays on the drawing.
  const scale = $derived.by(() => {
    const vs = shown.flatMap((r) => [r.before, r.after]).filter((v): v is number => v != null && v >= 0);
    const max = Math.max(...vs, 0);
    const k = max > 0 ? max / 100 : 1;
    const top = Math.log1p(max / k) || 1;
    return (v: number) => plot.bottom - (Math.log1p(Math.max(0, v) / k) / top) * (plot.bottom - plot.top);
  });
  // The right labels, kept apart by one line each, in the order of their strokes.
  const placed = $derived.by(() => {
    const ys = spreadLabels(shown.map((r) => scale(r.after ?? 0)), LINE, plot.top, plot.bottom).ys;
    return shown.map((r, i) => ({ r, y: ys[i] }));
  });

  const xL = $derived(Math.min(80, w * 0.12));
  const xR = $derived(Math.max(xL + 40, w * 0.5));
  const labelX = $derived(xR + 8);
  const headAgo = $derived(insideAnchor(xL, textWidth(ago, font), w));
  const headNow = $derived(insideAnchor(xR, textWidth(t('dashboard.beforeafter.now'), font), w));
  const hues = { up: 'var(--warn)', down: 'var(--accent-2)', new: 'var(--series-1)' };
  const hueOf = (r: { before: number | null; after: number | null; change: number | null }) => (isNew(r) ? 'new' : (r.change ?? 0) >= 0 ? 'up' : 'down');
  // The hour of a column (the end of its period).
  const at = (end: number | undefined) => (end == null ? '' : ` (${new Date(end * 1000).toLocaleString(locale(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', ...tz() })})`);
  const tip = (r: { name: string; before: number | null; after: number | null; change: number | null }) =>
    `${objectLabel(r.name)} · ${isNew(r) ? '' : `${r.before == null ? '–' : exact(r.before)}${at(ba?.before[1])} → `}${r.after == null ? '–' : exact(r.after)}${at(ba?.after[1])} · ${changeText(isNew(r) ? null : r.change)}`;
  const useLog = $derived(shown.length > 1);
  const foot = $derived.by(() => {
    const o = t(hidden > 0 ? 'dashboard.beforeafter.othersRoom' : 'dashboard.beforeafter.others', { n: (ba?.others ?? 0) + hidden });
    return useLog ? `${o} · ${t('dashboard.beforeafter.log')}` : o;
  });
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-beforeafter" data-block-form={block.form}>
  {#if !ba || !ba.rows.some((r) => r.after != null)}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.beforeafter.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.beforeafter.desc')}>
      <defs>
        {#each Object.entries(hues) as [k, c]}
          <linearGradient id="{uid}-{k}" gradientUnits="userSpaceOnUse" x1={xL} y1="0" x2={xR} y2="0">
            <stop offset="0" style:stop-color="color-mix(in srgb, {c} 30%, var(--surface))" />
            <stop offset="1" style:stop-color={c} />
          </linearGradient>
        {/each}
      </defs>
      <text class="head" x={headAgo.x} y={HEAD - 4} text-anchor={headAgo.anchor} font-size={PX} font-family={mono}>{ago}</text>
      <text class="head" x={headNow.x} y={HEAD - 4} text-anchor={headNow.anchor} font-size={PX} font-family={mono}>{t('dashboard.beforeafter.now')}</text>
      <line class="axis" x1={xL} y1={plot.top - 4} x2={xL} y2={plot.bottom + 4} />
      <line class="axis" x1={xR} y1={plot.top - 4} x2={xR} y2={plot.bottom + 4} />
      {#each placed as it (it.r.name)}
        {@const r = it.r}
        {@const k = hueOf(r)}
        {@const yR = scale(r.after ?? 0)}
        {#snippet body()}
          {#if k === 'new'}
            <line data-testid="beforeafter-line" data-kind={k} x1={xR - 14} y1={yR} x2={xR} y2={yR} stroke="url(#{uid}-{k})" stroke-width="3" stroke-linecap="round" />
          {:else}
            <line data-testid="beforeafter-line" data-kind={k} x1={xL} y1={scale(r.before ?? 0)} x2={xR} y2={yR} stroke="url(#{uid}-{k})" stroke-width="3" stroke-linecap="round" />
          {/if}
          <circle cx={xR} cy={yR} r="3" style:fill={hues[k]} />
          <text class="name" x={labelX} y={it.y + 4} font-size={PX} font-family={mono}>
            {fitMiddle(objectLabel(r.name), Math.max(20, w - labelX - 76), font)}<tspan class={k} dx="8">{changeText(isNew(r) ? null : r.change)}</tspan>
          </text>
          <title>{tip(r)}</title>
        {/snippet}
        <g data-testid="beforeafter-row">
          {#if cluster}
            <a href={objectPath(cluster, block.object, r.name)} data-testid="beforeafter-link" aria-label={tip(r)}>{@render body()}</a>
          {:else}
            <g>{@render body()}</g>
          {/if}
        </g>
      {/each}
      <text class="foot" x={xL - 4} y={h - 5} font-size={PX} font-family={mono} data-testid="beforeafter-others">{fitMiddle(foot, Math.max(20, w - xL), font)}<title>{foot}</title></text>
    </svg>
  {/if}
</div>

<style>
  .fill {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  svg {
    display: block;
  }
  .head,
  .foot {
    fill: var(--muted);
  }
  .axis {
    stroke: var(--border);
  }
  .name {
    fill: var(--text);
  }
  .up {
    fill: var(--warn);
  }
  .down {
    fill: var(--accent-2);
  }
  .new {
    fill: var(--series-1);
  }
  a {
    cursor: pointer;
  }
  a:focus-visible {
    outline: none;
  }
  a:focus-visible .name {
    text-decoration: underline;
  }
</style>
