<script lang="ts">
  // The body of a block of the form calendar: a row per day, a cell per local hour of the server, one object. A cell is a gradient from pale
  // to dark by its level between the minimum and the maximum of the window (never a flat colour); an hour with no measure is hatched; the row
  // of today stops at the current hour. Under the grid, the legend from the minimum to the maximum. The layout is dashboardCalendar.ts.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { LEVELS, layoutCalendar, serverClock, type CalendarCell } from '../../lib/dashboardCalendar';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectPath } from '../../lib/dashboardPage';
  import { fitMiddle } from '../../lib/fitText';
  import { bytes, duration, locale, pct, rate } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { minutesAt } from '../../lib/localDate';
  import { hideTip, showTip } from '../../lib/tip';
  import { andBytes } from '../../lib/volume';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `ca${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);

  // Days and hours are those of the server: said when the reader's clock differs.
  const clock = $derived(serverClock(data.calendar, minutesAt));
  const unit = $derived(chartUnit(data.calendar?.unit ?? data.unit));
  /** A value with its unit, as the curves write it. */
  function value(v: number): string {
    switch (unit) {
      case 'bytes':
        return bytes(v);
      case 'bytes/s':
        return `${bytes(v)}/s`;
      case 'percent':
        return pct(v);
      case 'seconds':
        return duration(v * 1000);
      case 'ms':
        return duration(v);
      case 'messages/s':
        return `${rate(v)} ${t('dashboard.calendar.msgPerSec')}`;
      default:
        return rate(v);
    }
  }
  function dayLabel(date: string, weekday: number): string {
    void weekday;
    const [y, m, d] = date.split('-').map(Number);
    return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', timeZone: 'UTC' });
  }
  function dayLong(date: string): string {
    const [y, m, d] = date.split('-').map(Number);
    return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' });
  }

  const layout = $derived(layoutCalendar(data.calendar, { w, h }, { dayLabel }));
  const object = $derived(block.object);
  const name = $derived(block.selection.names?.[0] ?? '');
  const href = $derived(objectPath(block.clusters[0] ?? '', object, name));
  const said = (c: CalendarCell) => {
    const date = data.calendar?.days[c.row] ?? '';
    return `${dayLong(date)} · ${t('dashboard.calendar.hour', { h: c.hour })} · ${c.value === null ? t('dashboard.calendar.none') : andBytes(value(c.value), c.value, data.calendar?.mean_size)}`;
  };
  const tone = (level: number) => 12 + (78 * level) / (LEVELS - 1);
  const levels = Array.from({ length: LEVELS }, (_, i) => i);
  const summary = $derived(layout.legend ? `${name} · ${value(layout.legend.min)} – ${value(layout.legend.max)}` : name);
</script>

<div class="fill" bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-calendar" data-form={block.form} data-id={block.id}>
  {#if layout.empty}
    <p class="muted" data-testid="dashboard-calendar-empty">{t('dashboard.calendar.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.calendar')}>
      <defs>
        {#each levels as l}
          <linearGradient id="{uid}-l{l}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: color-mix(in srgb, var(--series-1) {tone(l)}%, white 22%)" />
            <stop offset="1" style="stop-color: color-mix(in srgb, var(--series-1) {tone(l)}%, var(--surface))" />
          </linearGradient>
        {/each}
        <linearGradient id="{uid}-ramp" x1="0" y1="0" x2="1" y2="0">
          {#each levels as l}
            <stop offset={l / (LEVELS - 1)} style="stop-color: color-mix(in srgb, var(--series-1) {tone(l)}%, var(--surface))" />
          {/each}
        </linearGradient>
        <pattern id="{uid}-none" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="5" height="5" style="fill: color-mix(in srgb, var(--muted) 8%, var(--surface))" />
          <line x1="0" y1="0" x2="0" y2="5" style="stroke: var(--muted)" stroke-opacity="0.45" stroke-width="1.4" />
        </pattern>
      </defs>
      {#each layout.days as d}
        {#if d.show}
          <text class="day" class:weekend={d.weekend} x={layout.grid.x - 6} y={d.y + 4} text-anchor="end" data-testid="dashboard-calendar-day">{fitMiddle(d.label, layout.grid.x - 8, `${d.weekend ? 700 : 400} 12px sans-serif`)}</text>
        {/if}
      {/each}
      {#each layout.hours as hr}
        <text class="tick" x={hr.x} y={layout.grid.y - 4} text-anchor="middle">{hr.hour}</text>
      {/each}
      <a {href} aria-label={summary} data-testid="dashboard-calendar-link">
        {#each layout.cells as c (c.row * 24 + c.hour)}
          <rect
            class="cell"
            x={c.x}
            y={c.y}
            width={c.w}
            height={c.h}
            rx="2"
            fill={c.level === null ? `url(#${uid}-none)` : `url(#${uid}-l${c.level})`}
            role="img"
            data-testid="dashboard-calendar-cell"
            data-row={c.row}
            data-hour={c.hour}
            data-none={c.value === null ? '1' : undefined}
            aria-label={said(c)}
            onpointerenter={(e) => showTip(e.currentTarget, said(c))}
            onpointerleave={(e) => hideTip(e.currentTarget)}
          />
        {/each}
      </a>
      {#if layout.legend}
        {@const lg = layout.legend}
        {@const roomL = Math.max(0, lg.x - 8)}
        {@const roomR = Math.max(0, w - (lg.x + lg.w) - 8)}
        <text class="tick" x={lg.x - 6} y={lg.y + lg.h} text-anchor="end" data-testid="dashboard-calendar-min">{fitMiddle(value(lg.min), roomL, '12px sans-serif')}</text>
        <rect x={lg.x} y={lg.y} width={lg.w} height={lg.h} rx="4" fill="url(#{uid}-ramp)" style="stroke: var(--border-strong)" />
        <text class="tick" x={lg.x + lg.w + 6} y={lg.y + lg.h} text-anchor="start" data-testid="dashboard-calendar-max">{fitMiddle(value(lg.max), roomR, '12px sans-serif')}</text>
      {/if}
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
    fill: var(--text);
    font-size: var(--t1);
  }
  .tick,
  .day {
    fill: var(--muted);
  }
  .day.weekend {
    fill: var(--text);
    font-weight: 700;
  }
  a {
    cursor: pointer;
    outline: none;
  }
  a:focus-visible .cell {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .cell:hover {
    stroke: var(--text);
    stroke-width: 1.2;
  }
</style>
