<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `beforeafter`: two columns, the period before and the last one, one stroke per object from the left to the right, climbing or
  // falling on a common scale, in the colour of the measure and amber from the double (red in full where the measure is red itself). The names are written on both sides when they hold,
  // else at the right; an object new in the last period only has its right end.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { isPairs, objectLabel, objectPath } from '../../lib/dashboardPage';
  import { insideAnchor, spreadLabels } from '../../lib/dashboardLabels';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { locale, tz } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import Icon from '../Icon.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();
  const pair = $derived(isPairs(block));

  const uid = `ba${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const PX = 12; // the smallest size of the charter
  const NAME = 13;
  const LINE = 17; // the height one label takes
  const HEAD = 20;
  const FOOT = 27; // the lowest label is drawn around the bottom of the plot: the foot starts under it
  const font = $derived(`${NAME}px ${face}`);
  const headFont = $derived(`${PX}px ${face}`);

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

  // A side of a stroke: the value of its end and, on the right, the change.
  const before = (r: (typeof shown)[number]) => (isNew(r) || r.before == null ? '' : exact(r.before));
  const change = (r: (typeof shown)[number]) => changeText(isNew(r) ? null : r.change);
  const wide = (f: (r: (typeof shown)[number]) => number) => Math.ceil(Math.max(0, ...shown.map(f)));
  const names = $derived(wide((r) => textWidth(objectLabel(r.name, pair), font)));
  const befores = $derived(wide((r) => textWidth(before(r), font)));
  const afters = $derived(wide((r) => textWidth(exact(r.after ?? 0), font)));
  const changes = $derived(wide((r) => textWidth(change(r), `600 ${NAME}px ${face}`)));
  const GAP = 8;
  const STROKE = 90; // the least a stroke needs to show its slope
  const rightFull = $derived(names + afters + changes + 3 * GAP);
  const both = $derived(names + befores + 2 * GAP + STROKE + rightFull <= w);
  const withAfter = $derived(both || befores + GAP + STROKE + rightFull <= w);
  const rightW = $derived(Math.min(withAfter ? rightFull : names + changes + 2 * GAP, w * 0.62));
  const xL = $derived(both ? names + befores + 2 * GAP : befores + GAP);
  const xR = $derived(Math.max(xL + 30, Math.min(w - rightW, xL + 320)));
  const nameRoom = $derived(Math.max(20, w - xR - changes - (withAfter ? afters + GAP : 0) - 2 * GAP));
  const lefts = $derived.by(() => {
    const had = shown.filter((r) => !isNew(r));
    const ys = spreadLabels(had.map((r) => scale(r.before ?? 0)), LINE, plot.top, plot.bottom).ys;
    return new Map(had.map((r, i) => [r.name, ys[i]]));
  });
  const headAgo = $derived(insideAnchor(xL, textWidth(ago, headFont), w));
  const headNow = $derived(insideAnchor(xR, textWidth(t('dashboard.beforeafter.now'), headFont), w));
  const ink = $derived(inkOf(block.measure));
  const line = $derived(paintOf(ink).line);
  // Beside the red of what is not read, amber would say « less serious »: there the double is the red in full, the others are pale.
  const red = $derived(ink === 'unread');
  const hues = $derived({ plain: red ? 'color-mix(in srgb, var(--bad) 40%, var(--surface))' : line, double: red ? line : 'var(--warn)', new: line });
  const hueOf = (r: { before: number | null; after: number | null; change: number | null }) => (isNew(r) ? 'new' : (r.change ?? 0) >= 1 ? 'double' : 'plain');
  // The hour of a column (the end of its period).
  const at = (end: number | undefined) => (end == null ? '' : ` (${new Date(end * 1000).toLocaleString(locale(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', ...tz() })})`);
  const tip = (r: { name: string; before: number | null; after: number | null; change: number | null }) =>
    `${objectLabel(r.name, pair)} · ${isNew(r) ? '' : `${r.before == null ? '–' : exact(r.before)}${at(ba?.before[1])} → `}${r.after == null ? '–' : exact(r.after)}${at(ba?.after[1])} · ${changeText(isNew(r) ? null : r.change)}`;
  const useLog = $derived(shown.length > 1);
  const foot = $derived.by(() => {
    const n = (ba?.others ?? 0) + hidden;
    const o = n > 0 ? tn(hidden > 0 ? 'dashboard.beforeafter.othersRoom' : 'dashboard.beforeafter.others', n) : '';
    return [o, ba?.unread ? t('dashboard.beforeafter.unread', { n: ba.unread }) : '', useLog ? t('dashboard.beforeafter.log') : ''].filter(Boolean).join(' · ');
  });
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-beforeafter" data-block-form={block.form}>
  {#if !ba || !ba.rows.some((r) => r.after != null)}
    <!-- Nothing moved is a checked and good answer, not an empty block: it says so in the middle, with the sign of it. -->
    <div class="none">
      {#if ba && ba.others > 0}<span class="good"><Icon name="check" size={28} /></span>{/if}
      <p class="muted" data-testid="dashboard-empty-series">{ba && ba.others > 0 ? tn('dashboard.beforeafter.same', ba.others, { objects: t(`dashboard.object.${block.object}.plural` as never), ago }) : t('dashboard.beforeafter.empty')}</p>
      {#if ba?.unread}<p class="muted" data-testid="beforeafter-unread">{t('dashboard.beforeafter.unread', { n: ba.unread })}</p>{/if}
    </div>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.beforeafter.desc')}>
      <defs>
        {#each Object.entries(hues) as [k, c]}
          <linearGradient id="{uid}-{k}" gradientUnits="userSpaceOnUse" x1={xL} y1="0" x2={xR} y2="0">
            <stop offset="0" style:stop-color="color-mix(in srgb, {c} 45%, var(--surface))" />
            <stop offset="1" style:stop-color={c} />
          </linearGradient>
        {/each}
      </defs>
      <text class="head" x={headAgo.x} y={HEAD - 4} text-anchor={headAgo.anchor}>{ago}</text>
      <text class="head" x={headNow.x} y={HEAD - 4} text-anchor={headNow.anchor}>{t('dashboard.beforeafter.now')}</text>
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
          {@const yLeft = lefts.get(r.name)}
          {#if yLeft != null}
            <circle cx={xL} cy={scale(r.before ?? 0)} r="3" style:fill={hues[k]} />
            <text class="side" x={xL - GAP} y={yLeft + 4.5} text-anchor="end">{#if both}{objectLabel(r.name, pair)}<tspan class="figure" dx="8">{before(r)}</tspan>{:else}{before(r)}{/if}</text>
          {/if}
          <text class="name" x={xR + GAP} y={it.y + 4.5}>
            {fitMiddle(objectLabel(r.name, pair), nameRoom, font)}{#if withAfter}<tspan class="figure" dx="8">{exact(r.after ?? 0)}</tspan>{/if}<tspan class={k} class:red dx="8">{change(r)}</tspan>
          </text>
          <title>{tip(r)}</title>
        {/snippet}
        <g data-testid="beforeafter-row">
          {#if cluster}
            <a href={objectPath(cluster, block.object, r.name, pair)} data-testid="beforeafter-link" aria-label={tip(r)}>{@render body()}</a>
          {:else}
            <g>{@render body()}</g>
          {/if}
        </g>
      {/each}
      <text class="foot" x="2" y={h - 5} data-testid="beforeafter-others">{fitMiddle(foot, w - 4, headFont)}<title>{foot}</title></text>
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
  .none {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--s2);
    height: 100%;
    padding: 0 var(--s3);
    text-align: center;
  }
  .none p {
    margin: 0;
    max-width: 44ch;
  }
  .good {
    display: flex;
    color: var(--ok);
  }
  .head,
  .foot {
    fill: var(--muted);
    font-size: var(--t1);
  }
  .axis {
    stroke: var(--border);
  }
  .name,
  .side {
    fill: var(--text);
    font-size: var(--t2);
  }
  .figure,
  .new,
  .plain {
    fill: var(--muted);
  }
  .double {
    fill: var(--warn-ink, var(--warn));
    font-weight: 600;
  }
  .double.red {
    fill: var(--bad-ink);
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
