<script lang="ts">
  // The form `deviation`: a zero line by object; above the usual a bar goes up, below it goes down, within the range nothing. Amber from
  // twice the usual or half of it, slate otherwise; a slot with no point is hatched.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { isPairs, objectLabel, objectPath } from '../../lib/dashboardPage';
  import { titleOf } from '../../lib/dashboardDescribe';
  import { cellKind, current, lastKnown, usualGap, widestFirst } from '../../lib/dashboardTimeRows';
  import { span } from '../../lib/readout';
  import { spanWords } from '../../lib/heat';
  import { t, tn } from '../../lib/i18n';
  import TimeRows, { type RowPlace, type TimeRow } from './TimeRows.svelte';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();
  const pair = $derived(isPairs(block));

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as never, v) };
  const uid = $props.id();
  const dv = $derived(data.deviation);
  const lines = $derived(dv?.rows ?? []);
  const cols = $derived(lines.reduce((n, r) => Math.max(n, r.cells.length), 0));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(dv?.unit ?? data.unit));
  const prefix = $derived(commonPrefix(lines.map((r) => objectLabel(r.name, pair)), titleOf(block, tr)));
  const ink = $derived(paintOf(inkOf(block.measure)));
  const amber = paintOf('late', 60);
  const gaps = $derived(lines.map((r) => r.cells.map(usualGap)));
  // One scale for the block: the widest gap fills half a row, at least half of the usual and at most the whole of it.
  const scale = $derived(Math.min(1, Math.max(0.5, ...gaps.flat().map((g) => g.share))));
  // When the rows are cut, the widest gaps come first.
  const widest = $derived(widestFirst(gaps));
  const rows = $derived<TimeRow[]>(
    lines.map((r, i) => {
      const full = objectLabel(r.name, pair);
      const values = r.cells.map((c) => c.v);
      const at = current(values);
      const old = at ? undefined : lastKnown(values);
      const step = (dv?.step ?? 3600) * 1000;
      return {
        name: r.name,
        label: shortName(full, prefix),
        title: full,
        href: cluster ? objectPath(cluster, block.object, r.name, pair) : undefined,
        value: at ? figure(at.v, unit) : '—',
        valueTip: old && t('dashboard.horizon.last', { v: figure(old.v, unit), when: span((dv?.from ?? 0) * 1000 + old.i * step, step) }),
        colour: at && gaps[i][at.i].far ? amber.text : undefined,
      };
    }),
  );
  function read(i: number, col: number) {
    const c = lines[i].cells[col];
    const step = (dv?.step ?? 3600) * 1000;
    return {
      when: span((dv?.from ?? 0) * 1000 + col * step, step),
      lines: [{ colour: gaps[i][col]?.far ? amber.line : ink.line, name: objectLabel(lines[i].name, pair), value: !c || c.v == null ? null : figure(c.v, unit) }],
      more: c?.v != null && c.lo != null && c.hi != null ? t('dashboard.deviation.range', { lo: figure(c.lo, unit), hi: figure(c.hi, unit) }) : undefined,
    };
  }
  // The result in a sentence: how many objects left their usual range at least once.
  const verdict = $derived.by(() => {
    const out = gaps.filter((g) => g.some((c) => c.side !== 0)).length;
    // Only the rows that were held against a usual range at least once: without history nothing is said to be usual.
    const held = lines.filter((r) => r.cells.some((c) => cellKind(c) === 'known')).length;
    const vars = { m: held, span: spanWords(cols * (dv?.step ?? 3600)), objects: tr.t(`dashboard.object.${block.object}.plural`), object: tr.t(`dashboard.object.${block.object}`) };
    const said = !held ? t('dashboard.deviation.unknown') : out ? tn('dashboard.deviation.out', out, vars) : t('dashboard.deviation.none', vars);
    return data.more > 0 ? `${said} · ${t('dashboard.deviation.more', { n: data.more })}` : said;
  });
  const legend = $derived(t('dashboard.deviation.legend') + (data.more > 0 ? ` · ${t('dashboard.deviation.more', { n: data.more })}` : ''));
</script>

{#snippet gapBars(i: number, p: RowPlace)}
  {@const zero = p.y + p.rh / 2}
  {#each lines[i].cells as c, j (j)}
    {@const g = gaps[i][j]}
    {@const x = p.x0 + j * p.cw}
    {@const bw = Math.max(1, p.cw - (p.cw > 5 ? 2 : p.cw > 2 ? 1 : 0))}
    {@const kind = cellKind(c)}
    <rect data-testid="deviation-cell" data-s={c.s} data-kind={kind} class:empty={c.s === 'none'} {x} y={p.y} width={bw} height={p.rh} fill={kind === 'known' ? 'transparent' : `url(#${uid}-${kind === 'nousual' ? 'nousual' : 'none'})`} />
    {#if g.side}
      {@const bh = Math.min(p.rh / 2, Math.max(5, Math.min(1, g.share / scale) * (p.rh / 2)))}
      <rect {x} y={g.side > 0 ? zero - bh : zero} width={bw} height={bh} rx={Math.min(2, bw / 3)} fill={(g.far ? amber : ink).chip} stroke={(g.far ? amber : ink).line} stroke-width="0.8" />
    {/if}
  {/each}
  <line class="zero" x1={p.x0} x2={p.x1} y1={zero} y2={zero} />
{/snippet}

<div class="wrap" data-testid="dashboard-deviation" data-block-form={block.form}>
  {#if lines.length === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.deviation.empty')}</p>
  {:else}
    <svg class="defs" width="0" height="0" aria-hidden="true">
      <defs>
        <pattern id="{uid}-none" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2="5" stroke="var(--muted)" stroke-opacity="0.45" stroke-width="1" />
        </pattern>
        <pattern id="{uid}-nousual" width="5" height="5" patternUnits="userSpaceOnUse">
          <circle cx="2.5" cy="2.5" r="1" fill="var(--muted)" fill-opacity="0.45" />
        </pattern>
      </defs>
    </svg>
    <TimeRows
      {rows}
      {cols}
      span={cols * (dv?.step ?? 3600)}
      draw={gapBars}
      {read}
      testid="deviation-rows"
      label={legend}
      rowTestid="deviation-row"
      linkTestid="deviation-link"
      head={verdict}
      headTip={legend}
      headTestid="deviation-verdict"
      notes={[legend]}
      noteFrom={200}
      noteTestid="deviation-legend"
      cut
      minPitch={12}
      order={widest}
      gap={2}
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
  .zero {
    stroke: var(--muted);
    stroke-opacity: 0.55;
  }
</style>
