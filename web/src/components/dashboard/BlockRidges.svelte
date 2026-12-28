<script lang="ts">
  // The body of a block of the form ridges: one crest per day, the local hour across, one object. The days are painted in order, each
  // one over a mask of the colour of the background, so that the later day hides the crest behind it. Week days and the weekend have
  // their tint, today its own. On the left the day, on the right its maximum. The layout is dashboardRidges.ts.
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectPath } from '../../lib/dashboardPage';
  import { hitRidges, layoutRidges, type RidgeDay } from '../../lib/dashboardRidges';
  import { serverClock } from '../../lib/dashboardCalendar';
  import { textWidth } from '../../lib/fitText';
  import { locale } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { minutesAt } from '../../lib/localDate';
  import { reading, type Reading } from '../../lib/readout';
  import { onHide } from './onHide';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `rg${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let family = $state('sans-serif');
  $effect(() => {
    if (box) family = getComputedStyle(box).fontFamily || family;
  });

  // Days and hours are those of the server: said when the reader's clock differs.
  const clock = $derived(serverClock(data.calendar, minutesAt));
  const unit = $derived(chartUnit(data.calendar?.unit ?? data.unit));
  // A rate of messages does not write its unit: the head of the column and the bubble say it.
  const bare = $derived(unit === 'messages/s');
  const full = (v: number) => (bare ? `${value(v, unit)} ${t('dashboard.ridges.msgPerSec')}` : value(v, unit));
  const head = $derived(bare ? `${t('dashboard.ridges.max')} ${t('dashboard.ridges.msgPerSec')}` : t('dashboard.ridges.max'));

  const say = (date: string, options: Intl.DateTimeFormatOptions) => {
    const [y, m, d] = date.split('-').map(Number);
    return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString(locale(), { ...options, timeZone: 'UTC' });
  };
  const dayLabel = (date: string) => say(date, { weekday: 'short', day: 'numeric' });

  // The two columns are as wide as their widest text, measured in the font of the frame.
  const GAP = 8; // the room of the layout between the plot and a column
  const MIN_PLOT = 140; // under this, the maximums go rather than the drawing
  const HIDDEN = 16; // the room the last hour needs when they are gone
  const width = (texts: string[], weight: number) => Math.ceil(Math.max(0, ...texts.map((s) => textWidth(s, `${weight} 12px ${family}`))));
  const days = $derived(data.calendar?.days ?? []);
  const labelW = $derived(
    GAP + 2 + Math.max(width(days.slice(0, -1).map(dayLabel), 400), width([t('dashboard.ridges.today')], 700)),
  );
  const wanted = $derived(
    GAP + 2 + Math.max(width([head], 400), width((data.calendar?.hours ?? []).map((r) => value(Math.max(0, ...r.map((v) => v ?? 0)), unit)), 700)),
  );
  const figures = $derived(w - labelW - wanted >= MIN_PLOT);
  const layout = $derived(layoutRidges(data.calendar, { w, h }, { dayLabel, labelW, figureW: figures ? wanted : HIDDEN }));

  const cluster = $derived(block.clusters[0] ?? '');
  const name = $derived(block.selection.names?.[0] ?? cluster);
  const href = $derived(objectPath(cluster, block.object, name));
  const summary = $derived(t('dashboard.ridges.said', { name, value: full(layout.max) }));

  const tone = (d: RidgeDay) => (d.today ? 't' : d.weekend ? 'e' : 'w');
  const end = $derived(layout.days.at(-1)?.points.at(-1));

  // The reading that follows the pointer: the day and the hour under it.
  let at = $state<{ day: number; hour: number } | null>(null);
  const read = $derived(at ? layout.days[at.day]?.points.find((p) => p.hour === at?.hour) : undefined);
  const readDay = $derived(read && at ? layout.days[at.day] : undefined);

  // The height of the pointer in the drawing: with the column, it tells the day.
  let pointerY = 0;
  const aim = (e: PointerEvent) => (pointerY = e.clientY - (e.currentTarget as SVGElement).closest('svg')!.getBoundingClientRect().top);
  function readAt(x: number): Reading | null {
    const hit = hitRidges(layout, x, pointerY);
    at = hit ? { day: hit.day, hour: hit.hour } : null;
    const date = hit ? layout.days[hit.day]?.date : undefined;
    const point = hit ? layout.days[hit.day]?.points.find((p) => p.hour === hit.hour) : undefined;
    if (!hit || !date || !point) return null;
    const hm = (h: number) => `${String(h % 24).padStart(2, '0')}:00`;
    return { when: `${say(date, { day: '2-digit', month: '2-digit' })}, ${hm(hit.hour)} ${t('readout.to')} ${hm(hit.hour + 1)}`, lines: [{ colour: 'var(--series-1)', name, value: full(point.value) }] };
  }
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} style:--ink={paintOf(inkOf(block.measure)).line} data-testid="dashboard-ridges" data-form={block.form} data-id={block.id}>
  {#if layout.empty}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.ridges.empty')}</p>
  {:else if w > 0 && h > 0}
    {@const { plot } = layout}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.ridges')}>
      <defs>
        <linearGradient id="{uid}-w" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--ink)" stop-opacity="0.55" />
          <stop offset="1" style="stop-color: var(--ink)" stop-opacity="0.06" />
        </linearGradient>
        <linearGradient id="{uid}-e" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--ink)" stop-opacity="0.22" />
          <stop offset="1" style="stop-color: var(--ink)" stop-opacity="0.03" />
        </linearGradient>
        <linearGradient id="{uid}-t" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color: var(--ink)" stop-opacity="0.9" />
          <stop offset="1" style="stop-color: var(--ink)" stop-opacity="0.18" />
        </linearGradient>
      </defs>
      <a {href} aria-label={summary} data-testid="ridges-link">
        {#each layout.hours as hr (hr.hour)}
          <line class="grid" x1={hr.x} y1={plot.y} x2={hr.x} y2={plot.y + plot.h + 4} />
          <text class="soft" x={hr.x} y={h - 4} text-anchor="middle">{t('dashboard.ridges.hour', { h: hr.hour })}</text>
        {/each}
        {#if figures}
          <text class="soft" x={layout.figureX} y="12" data-testid="ridges-head">{head}</text>
        {/if}
        {#each layout.days as d, i (d.date)}
          <g
            class="day {tone(d)}"
            class:hot={readDay?.date === d.date}
            class:faded={readDay && readDay.date !== d.date}
            data-testid="ridges-day"
            data-day={d.date}
            data-points={d.points.length}
            data-max={d.max ?? undefined}
            data-today={d.today ? '1' : undefined}
          >
            {#each d.pieces as piece}
              <path class="mask" d={piece.area} />
              <path class="area" d={piece.area} fill="url(#{uid}-{tone(d)})" />
              <path class="line plot" d={piece.line} />
            {/each}
            <line class="base" x1={plot.x} y1={d.y} x2={plot.x + plot.w} y2={d.y} />
            {#if d.show}
              <text class={d.today ? 'now' : 'soft'} x={layout.labelX} y={d.y + 1} text-anchor="end" data-testid="ridges-label">{d.today ? t('dashboard.ridges.today') : d.label}</text>
              {#if figures && d.max !== null}
                <text class={d.today ? 'now' : 'soft'} x={layout.figureX} y={d.y + 1} data-testid="ridges-max">{value(d.max, unit)}</text>
              {/if}
            {/if}
            {#if i === layout.days.length - 1 && end}
              <circle class="end" cx={end.x} cy={end.y} r="4" />
            {/if}
          </g>
        {/each}
        {#if read && readDay}
          <circle
            class="cursor"
           
            cx={read.x}
            cy={read.y}
            r="4.5"
            data-testid="ridges-cursor"
            data-day={readDay.date}
            data-hour={read.hour}
            data-value={read.value}
          />
        {/if}
        <!-- The whole plot answers the pointer and the click, between two crests too. -->
        <rect
          class="catch"
          role="presentation"
          x={plot.x - 6}
          y={plot.y}
          width={plot.w + 12}
          height={plot.h}
          onpointermove={aim}
          onpointerdown={aim}
          use:reading={{ n: Math.round(plot.w + 12), x0: plot.x - 6, x1: plot.x + plot.w + 6, read: (i) => readAt(plot.x - 5.5 + i) }}
          use:onHide={() => (at = null)}
        />
      </a>
    </svg>
  {/if}
</div>
{#if clock && !layout.empty}
  <p class="muted clock" data-testid="dashboard-server-clock">{t('dashboard.calendar.serverClock', { zone: clock })}</p>
{/if}

<style>
  .clock {
    margin: 0;
    font-size: var(--t1);
    text-align: right;
  }
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  text {
    font-size: var(--t1);
  }
  .soft {
    fill: var(--muted);
  }
  .now {
    fill: var(--text);
    font-weight: 700;
  }
  .grid {
    stroke: var(--border);
    stroke-dasharray: 3 4;
  }
  .base {
    stroke: var(--border);
  }
  .mask {
    fill: var(--surface);
  }
  .line {
    fill: none;
    stroke: var(--ink);
    stroke-width: 1.6;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .e .line {
    stroke: color-mix(in srgb, var(--ink) 45%, var(--surface));
  }
  .t .line {
    stroke: color-mix(in srgb, var(--ink) 80%, var(--text));
    stroke-width: 2.8;
  }
  /* The mask stays opaque: a paled day must not let the crest behind show through. */
  .faded .area,
  .faded .line {
    opacity: 0.45;
  }
  .hot .line {
    stroke-width: 3;
  }
  .end,
  .cursor {
    fill: var(--ink);
    stroke: var(--surface);
    stroke-width: 1.5;
  }
  .cursor {
    fill: var(--text);
  }
  .catch {
    fill: transparent;
  }
  a {
    cursor: pointer;
    outline: none;
  }
  /* The link is the whole drawing: its texts are not underlined under the pointer. */
  a:hover {
    text-decoration: none;
  }
  a:focus-visible .catch {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
</style>
