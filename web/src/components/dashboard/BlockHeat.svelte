<script lang="ts">
  // The form `heat`: a row by object, a cell by slot of time, in the soft palette of the theme: the middle of the row is pale slate, what
  // is above it warms, what is below turns blue (lib/heatRow.ts, each row on its own scale). A light veil over each row, never a flat fill.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { isPairs, objectLabel } from '../../lib/dashboardPage';
  import { atLeast } from '../../lib/dashboardPartial';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { medianOf, usualShift } from '../../lib/dashboardTimeRows';
  import { num } from '../../lib/format';
  import { dayMarks, noHistory } from '../../lib/heat';
  import { presentOf, rowClassifier } from '../../lib/heatRow';
  import { span } from '../../lib/readout';
  import { tip } from '../../lib/tip';
  import { t } from '../../lib/i18n';
  import TimeRows, { type RowPlace, type TimeRow } from './TimeRows.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();
  const pair = $derived(isPairs(block));

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const heat = $derived(data.heat!);
  const unit = $derived(chartUnit(data.unit));
  const prefix = $derived(commonPrefix(heat.rows.map((r) => objectLabel(r.name, pair)), titleOf(block, tr)));
  const habits = $derived(heat.rows.map((r) => medianOf(r.cells)));
  const classes = $derived(heat.rows.map((r) => rowClassifier(r.cells)));
  const now = $derived(presentOf(data.objects));
  const partial = $derived(new Map(data.objects.map((o) => [o.name, o.value_partial])));
  const rows = $derived<TimeRow[]>(
    heat.rows.map((r) => {
      const full = objectLabel(r.name, pair);
      const v = now.get(r.name);
      return {
        name: r.name,
        label: shortName(full, prefix),
        title: r.gone ? t('dashboard.gone.nodate', { name: full }) : full,
        value: v === undefined ? '—' : atLeast({ value_partial: partial.get(r.name) }, figure(v, unit)),
        valueTip: partial.get(r.name) ? tr.t('dashboard.partial.measured', { n: partial.get(r.name)!.measured, of: partial.get(r.name)!.of }) : undefined,
        attrs: { 'data-key': r.name },
      };
    }),
  );
  const uid = $props.id();
  const said = (v: number, habit: number | undefined) => {
    const s = usualShift(v, habit);
    const shift = !s ? '' : s.kind === 'same' ? t('dashboard.heat.same') : t(`dashboard.heat.${s.kind}`, { n: num(s.n) });
    return habit === undefined ? undefined : [shift, t('dashboard.heat.usual', { v: figure(habit, unit) })].filter(Boolean).join(' · ');
  };
  const read = (i: number, col: number) => {
    const v = heat.rows[i].cells[col];
    return {
      when: span((heat.from + col * heat.step) * 1000, heat.step * 1000),
      lines: [{ colour: v == null ? 'var(--muted)' : `var(--hm-${classes[i]!(v)})`, name: objectLabel(heat.rows[i].name, pair), value: v == null ? null : figure(v, unit) }],
      more: v == null ? undefined : said(v, habits[i]),
    };
  };
  const what = $derived(block.measure === 'group_lag' ? t('dashboard.heat.unread') : tr.t(`dashboard.measure.${block.measure}`));
  const lost = $derived(noHistory(heat.rows.map((r) => r.cells)));

  // The room between two cells, and the corner of one.
  const GAP = 1.5;
  const box = (p: RowPlace) => {
    const w = Math.max(1, p.cw - GAP);
    return { w, r: Math.min(3, w / 2, p.rh / 2) };
  };
  // The veil of a row: one shape over its measured cells, so one gradient a row.
  const veil = (cells: (number | null)[], p: RowPlace) => {
    const { w, r } = box(p);
    const arc = (x: number, y: number) => `a${r} ${r} 0 0 1 ${x} ${y}`;
    return cells
      .map((v, c) => (v === null ? '' : `M${p.x0 + c * p.cw + r} ${p.y}h${w - 2 * r}${arc(r, r)}v${p.rh - 2 * r}${arc(-r, r)}h${2 * r - w}${arc(-r, -r)}v${2 * r - p.rh}${arc(r, -r)}z`))
      .join('');
  };

  // The key of the colours, under the rows when the block has room.
  const PASTILLES = ['bd20', 'bd12', 'bd6', 'bn', 'bu6', 'bu12', 'bu20'];
  let w = $state(0);
  let h = $state(0);
  const keyed = $derived(h >= 150 && w >= 300);
</script>

{#snippet tiles(i: number, p: RowPlace)}
  {@const cells = heat.rows[i].cells}
  {@const { w: bw, r } = box(p)}
  {#each cells as v, c (c)}
    {@const x = p.x0 + c * p.cw}
    {#if v === null}
      <rect {x} y={p.y} width={bw} height={p.rh} rx={r} fill="url(#{uid}-none)" />
    {:else}
      {@const k = classes[i]!(v)}
      <rect data-testid="heat-cell" data-i={c} data-v={v} data-level={k} {x} y={p.y} width={bw} height={p.rh} rx={r} style:fill="var(--hm-{k})" />
    {/if}
  {/each}
  <path class="veil" d={veil(cells, p)} fill="url(#{uid}-sheen)" />
{/snippet}

<svg class="defs" width="0" height="0" aria-hidden="true">
  <defs>
    <pattern id="{uid}-none" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <line x1="0" y1="0" x2="0" y2="5" stroke="var(--muted)" stroke-opacity="0.45" stroke-width="1" />
    </pattern>
    <linearGradient id="{uid}-sheen" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--panel)" stop-opacity="0.38" /><stop offset="0.55" stop-color="var(--panel)" stop-opacity="0" /><stop offset="1" stop-color="var(--text)" stop-opacity="0.14" /></linearGradient>
  </defs>
</svg>
<div class="own" bind:clientWidth={w} bind:clientHeight={h}>
  <TimeRows
    {rows}
    cols={heat.hours}
    span={heat.hours * heat.step}
    draw={tiles}
    {read}
    testid="dashboard-heat"
    label={titleOf(block, tr)}
    rowTestid="heat-row"
    valueTestid="heat-value"
    aside={data.more}
    cut
    gap={4}
    keys
    marks={dayMarks(heat.from, heat.step, heat.hours)}
    {lost}
    lostText={t('dashboard.heat.empty')}
  />
  {#if keyed}
    <p class="key" data-testid="heat-legend" use:tip={what}>
      <span class="ends">{t('dashboard.heat.under')}<span class="pas" aria-hidden="true">{#each PASTILLES as c (c)}<i style:background="linear-gradient(to bottom, color-mix(in srgb, var(--panel) 38%, transparent), transparent 55%), var(--hm-{c})"></i>{/each}</span>{t('dashboard.heat.over')}</span>
      <span>{t('dashboard.heat.scale')}</span>
    </p>
  {/if}
</div>

<style>
  .defs {
    position: absolute;
  }
  .own {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
  }
  .veil {
    pointer-events: none;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    column-gap: var(--s4);
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .ends {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .pas {
    display: flex;
    gap: var(--s1);
  }
  .pas i {
    width: 14px;
    height: 8px;
    border-radius: var(--r1);
  }
</style>
