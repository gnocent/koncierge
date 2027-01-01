<script lang="ts">
  // The form `horizon`: a row by object, its curve folded in three layers of a third of the peak of its own row (the peak is written in the
  // column at the right), from pale to solid in the ink of the measure, with a crest. A negative value is slate; an unknown column stays
  // hatched, not zero.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { isPairs, objectLabel, objectPath } from '../../lib/dashboardPage';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { current, lastKnown } from '../../lib/dashboardTimeRows';
  import { span } from '../../lib/readout';
  import { t } from '../../lib/i18n';
  import TimeRows, { type RowPlace, type TimeRow } from './TimeRows.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();
  const pair = $derived(isPairs(block));

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const uid = $props.id();
  const LAYERS = 3;
  const hz = $derived(data.horizon);
  const lines = $derived(hz?.rows ?? []);
  const cols = $derived(lines.reduce((n, r) => Math.max(n, r.values.length), 0));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(hz?.unit ?? data.unit));
  const prefix = $derived(commonPrefix(lines.map((r) => objectLabel(r.name, pair)), titleOf(block, tr)));
  const ink = $derived(paintOf(inkOf(block.measure)));
  const slate = paintOf('plain');
  const peaks = $derived(lines.map((r) => r.values.reduce<number>((m, v) => (v == null ? m : Math.max(m, Math.abs(v))), 0)));
  const known = $derived(lines.some((r) => r.values.some((v) => v != null && v !== 0)));
  const rows = $derived<TimeRow[]>(
    lines.map((r, i) => {
      const full = objectLabel(r.name, pair);
      const at = current(r.values);
      const old = at ? undefined : lastKnown(r.values);
      const step = (hz?.step ?? 3600) * 1000;
      return {
        name: r.name,
        label: shortName(full, prefix),
        title: full,
        href: cluster ? objectPath(cluster, block.object, r.name, pair) : undefined,
        value: at ? figure(at.v, unit) : '—',
        valueTip: old && t('dashboard.horizon.last', { v: figure(old.v, unit), when: span((hz?.from ?? 0) * 1000 + old.i * step, step) }),
        more: peaks[i] > 0 ? t('dashboard.horizon.peak', { v: figure(peaks[i], unit) }) : undefined,
      };
    }),
  );
  // When the rows are cut, the highest of today come first.
  const highest = $derived(lines.map((r, i) => [Math.abs(current(r.values)?.v ?? -1), i]).sort((a, b) => b[0] - a[0]).map(([, i]) => i));
  function read(i: number, col: number) {
    const v = lines[i].values[col];
    const step = (hz?.step ?? 3600) * 1000;
    return {
      when: span((hz?.from ?? 0) * 1000 + col * step, step),
      lines: [{ colour: v != null && v < 0 ? slate.line : ink.line, name: objectLabel(lines[i].name, pair), value: v == null ? null : figure(v, unit) }],
      more: peaks[i] > 0 ? t('dashboard.horizon.peak', { v: figure(peaks[i], unit) }) : undefined,
    };
  }

  const num = (n: number) => Math.round(n * 10) / 10;
  // The stepped area of one layer of one sign in one row: one closed shape per run of columns that reach the layer; `crest` is its top alone.
  function area(values: (number | null)[], layer: number, sign: 1 | -1, third: number, p: RowPlace): { d: string; crest: string } {
    const base = p.y + p.rh;
    let d = '';
    let crest = '';
    let run = false;
    for (let i = 0; i <= values.length; i++) {
      const v = values[i];
      const k = v == null || v * sign <= 0 ? 0 : Math.min(Math.max((v * sign - layer * third) / third, 0), 1);
      const x = num(p.x0 + i * p.cw);
      if (k <= 0) {
        if (run) d += `L${x},${num(base)}Z`;
        run = false;
        continue;
      }
      const y = num(base - k * p.rh);
      const to = num(p.x0 + (i + 1) * p.cw);
      d += run ? `L${x},${y}L${to},${y}` : `M${x},${num(base)}L${x},${y}L${to},${y}`;
      crest += run ? `L${x},${y}L${to},${y}` : `M${x},${y}L${to},${y}`;
      run = true;
    }
    return { d, crest };
  }
</script>

{#snippet bands(i: number, p: RowPlace)}
  {@const values = lines[i].values}
  {@const third = peaks[i] / LAYERS}
  {#each values as v, c (c)}
    {#if v === null}<rect x={p.x0 + c * p.cw} y={p.y} width={p.cw} height={p.rh} fill="url(#{uid}-none)" />{/if}
  {/each}
  {#if third > 0}
    {#each [1, -1] as const as sign}
      {#each [0, 1, 2] as l}
        {@const s = area(values, l, sign, third, p)}
        {#if s.d}
          <path d={s.d} fill={(sign > 0 ? ink : slate).line} fill-opacity={0.2 + l * 0.2} data-layer={l} data-sign={sign > 0 ? 'pos' : 'neg'} />
          <path d={s.crest} fill="none" stroke={(sign > 0 ? ink : slate).line} stroke-width="1" stroke-opacity={0.55 + l * 0.2} />
        {/if}
      {/each}
    {/each}
  {/if}
{/snippet}

<div class="wrap" data-testid="dashboard-horizon" data-block-form={block.form}>
  {#if lines.length === 0 || !known}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.horizon.empty')}</p>
  {:else}
    <svg class="defs" width="0" height="0" aria-hidden="true">
      <defs>
        <pattern id="{uid}-none" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="5" stroke="var(--muted)" stroke-opacity="0.45" stroke-width="1" />
        </pattern>
      </defs>
    </svg>
    <TimeRows
      {rows}
      {cols}
      span={cols * (hz?.step ?? 3600)}
      draw={bands}
      {read}
      testid="horizon-rows"
      label={t('dashboard.horizon.legend')}
      rowTestid="horizon-row"
      linkTestid="horizon-link"
      moreTestid="horizon-peak"
      notes={[t('dashboard.horizon.legend')]}
      noteTestid="horizon-legend"
      aside={data.more}
      cut
      minPitch={12}
      order={highest}
      gap={3}
    />
  {/if}
</div>

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    min-height: 0;
  }
  .defs {
    position: absolute;
  }
</style>
