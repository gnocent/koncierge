<script lang="ts">
  // The form `peaks`, «when is each one at its highest?»: a row by object, a bar by slot of time as tall as its value on the scale of its
  // row, the bar of the peak in the full ink of the measure, the others pale (slate when the row is flat), a dashed line for the usual (the median of the window). The rows are drawn
  // by the time of their peak, so that the peaks make a staircase (lib/dashboardPeaks.ts).
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { isPairs, objectLabel } from '../../lib/dashboardPage';
  import { peakOf, peakRanks, peakSummary, peakTime } from '../../lib/dashboardPeaks';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { medianOf } from '../../lib/dashboardTimeRows';
  import { tz } from '../../lib/format';
  import { dayMarks, noHistory } from '../../lib/heat';
  import { span } from '../../lib/readout';
  import { prefs } from '../../lib/prefs.svelte';
  import { t } from '../../lib/i18n';
  import TimeRows, { type RowPlace, type TimeRow } from './TimeRows.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();
  const pair = $derived(isPairs(block));

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const heat = $derived(data.heat!);
  const unit = $derived(chartUnit(data.unit));
  const ink = $derived(inkOf(block.measure));
  const prefix = $derived(commonPrefix(heat.rows.map((r) => objectLabel(r.name, pair)), titleOf(block, tr)));
  const habits = $derived(heat.rows.map((r) => medianOf(r.cells)));
  const peaks = $derived(heat.rows.map((r) => peakOf(r.cells)));
  const scales = $derived(heat.rows.map((r, i) => Math.max(habits[i] ?? 0, ...r.cells.map((v) => v ?? 0))));
  const ranks = $derived(peakRanks(peaks));
  const at = (col: number) => peakTime(heat.from, heat.step, col, heat.hours, prefs.lang, tz().timeZone);
  const summary = $derived(peakSummary(peaks));
  const head = $derived(
    !summary ? '' : summary.kind === 'around' ? t('dashboard.peaks.around', { n: summary.n, of: summary.of, when: at(summary.col) }) : t('dashboard.peaks.spread', { from: at(summary.from), to: at(summary.to) }),
  );
  const rows = $derived<TimeRow[]>(
    heat.rows.map((r, i) => {
      const full = objectLabel(r.name, pair);
      const p = peaks[i];
      return {
        name: r.name,
        label: shortName(full, prefix),
        title: r.gone ? t('dashboard.gone.nodate', { name: full }) : full,
        value: p.state === 'peak' ? at(p.col) : p.state === 'flat' ? t('dashboard.peaks.stable') : '—',
        more: p.state === 'peak' ? `· ${figure(p.v, unit)}` : undefined,
        colour: p.state === 'peak' ? undefined : 'var(--muted)',
        attrs: { 'data-key': r.name },
      };
    }),
  );
  const uid = $props.id();
  const usual = paintOf('plain');
  const read = (i: number, col: number) => {
    const v = heat.rows[i].cells[col];
    const habit = habits[i];
    const p = peaks[i];
    return {
      when: span((heat.from + col * heat.step) * 1000, heat.step * 1000),
      lines: [{ colour: p.state === 'peak' && v != null ? paintOf(ink, v).line : usual.line, name: objectLabel(heat.rows[i].name, pair), value: v == null ? null : figure(v, unit) }],
      more: habit === undefined ? undefined : t('dashboard.heat.usual', { v: figure(habit, unit) }),
    };
  };
  // The unit is said once, here.
  const what = $derived(block.measure === 'group_lag' ? t('dashboard.heat.unread') : tr.t(`dashboard.measure.${block.measure}`));
  const legend = $derived(t('dashboard.peaks.legend', { what }));
  const lost = $derived(noHistory(heat.rows.map((r) => r.cells)));
</script>

{#snippet bars(i: number, place: RowPlace)}
  {@const cells = heat.rows[i].cells}
  {@const top = scales[i]}
  {@const habit = habits[i]}
  {@const peak = peaks[i]}
  {@const foot = place.y + place.rh}
  {#each cells as v, c (c)}
    {@const x = place.x0 + c * place.cw}
    {@const bw = Math.max(1, place.cw - (place.cw > 5 ? 2 : place.cw > 2 ? 1 : 0))}
    {#if v === null}
      <rect {x} y={place.y} width={bw} height={place.rh} fill="url(#{uid}-none)" />
    {:else}
      {@const bh = top > 0 && v > 0 ? Math.max(1.5, (v / top) * place.rh) : 0}
      {@const high = peak.state === 'peak' && peak.col === c}
      {@const paint = peak.state === 'peak' ? paintOf(ink, v) : usual}
      <rect data-testid="peaks-cell" data-i={c} data-v={v} data-peak={high ? '' : undefined} class:pale={peak.state === 'peak' && !high} class:still={peak.state !== 'peak'} {x} y={foot - bh} width={bw} height={bh} rx={Math.min(2, bw / 3)} fill={paint.chip} stroke={paint.line} stroke-width="0.8" />
      {#if high}<line class="crest" x1={x} x2={x + bw} y1={foot - bh} y2={foot - bh} stroke={paint.line} />{/if}
    {/if}
  {/each}
  <line class="base" x1={place.x0} x2={place.x1} y1={foot} y2={foot} />
  {#if habit !== undefined && top > 0}<line class="habit" x1={place.x0} x2={place.x1} y1={foot - (habit / top) * place.rh} y2={foot - (habit / top) * place.rh} />{/if}
{/snippet}

<svg class="defs" width="0" height="0" aria-hidden="true">
  <defs>
    <pattern id="{uid}-none" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <line x1="0" y1="0" x2="0" y2="5" stroke="var(--muted)" stroke-opacity="0.45" stroke-width="1" />
    </pattern>
  </defs>
</svg>
<TimeRows
  {rows}
  cols={heat.hours}
  span={heat.hours * heat.step}
  draw={bars}
  {read}
  testid="dashboard-peaks"
  label={titleOf(block, tr)}
  rowTestid="peaks-row"
  valueTestid="peaks-value"
  moreTestid="peaks-figure"
  {head}
  headTestid="peaks-head"
  notes={heat.hours >= 8 ? [legend] : []}
  noteTestid="peaks-legend"
  noteTip={legend}
  aside={data.more}
  cut
  sort={(a, b) => ranks[a] - ranks[b]}
  gap={4}
  keys
  marks={dayMarks(heat.from, heat.step, heat.hours)}
  {lost}
  lostText={t('dashboard.heat.empty')}
/>

<style>
  .defs {
    position: absolute;
  }
  /* The other bars of a row with a peak: the same ink, very pale. A row with nothing to look at stays slate. */
  .pale {
    opacity: 0.3;
  }
  .still {
    opacity: 0.32;
  }
  .crest {
    stroke-width: 2;
  }
  .base {
    stroke: var(--muted);
    stroke-opacity: 0.22;
  }
  .habit {
    stroke: var(--muted);
    stroke-width: 1;
    stroke-dasharray: 3 3;
    pointer-events: none;
  }
</style>
