<script lang="ts">
  // The sequence observed, a line per unit (stopped, back, ISR whole, checked), the moments at risk in a band above, and the leaders
  // of each broker before and after, with the way to give them back to their preferred broker.
  import type { Operation, OperationReport, SeqEvent } from '../../lib/api';
  import { num, timeOfDay } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { place } from '../../lib/operations';

  let { op, report, electable, onelect }: { op: Operation; report: OperationReport; electable: boolean; onelect: () => void } = $props();

  // The drawing takes the width it is given (a column of 320 px as well as a page): its text keeps its size, nothing scrolls.
  let box = $state(0);
  const W = $derived(Math.max(box, 280));
  const X0 = 110;
  const ROW = 22;
  const from = $derived(report.start);
  const to = $derived(Math.max(report.end, from + 1));
  const x = (ms: number) => X0 + place(ms, from, to) * (W - X0 - 6);
  const seq = $derived(report.sequence ?? []);
  const units = $derived([...new Set(seq.map((e) => e.unit))]);
  const at = (unit: string, kind: SeqEvent['kind']) => seq.filter((e) => e.unit === unit && e.kind === kind).map((e) => e.at);
  const risks = $derived(report.risks ?? []);
  const top = 22;
  const height = $derived(top + (units.length + 1) * ROW + 6);
  const lines = $derived(
    units.map((u, i) => {
      const downs = at(u, 'down');
      const backs = at(u, 'back');
      const synced = at(u, 'synced');
      return {
        unit: u,
        y: top + (i + 1) * ROW,
        stops: downs.map((d, k) => ({ a: d, b: backs[k] ?? to })),
        catches: backs.map((b, k) => ({ a: b, b: synced[k] ?? to })),
        marks: seq.filter((e) => e.unit === u && (e.kind === 'checked' || e.kind === 'deduced' || e.kind === 'marked')),
      };
    }),
  );
  const brokers = $derived([...new Set([...Object.keys(report.leaders_before ?? {}), ...Object.keys(report.leaders_after ?? {})])].sort((a, b) => Number(a) - Number(b)));
  const maxLeaders = $derived(Math.max(1, ...Object.values(report.leaders_before ?? {}), ...Object.values(report.leaders_after ?? {})));
</script>

<div class="seq" data-testid="operation-sequence" data-op={op.id}>
  <h4>{t('operation.report.sequence')}</h4>
  {#if !units.length}
    <p class="muted small" data-testid="operation-sequence-empty">{t('operation.report.sequence.empty')}</p>
  {/if}
  <div class="wrap" bind:clientWidth={box}>
  <svg viewBox={`0 0 ${W} ${height}`} width={W} height={height} role="img" aria-label={t('operation.report.sequence')} class="chart">
    <text class="lbl" x="4" y={top - 6}>{t('operation.report.risks.band')}</text>
    <text class="lbl" x={X0} y="10">{timeOfDay(from)}</text>
    <text class="lbl" x={W - 6} y="10" text-anchor="end">{timeOfDay(to)}</text>
    {#each risks as r, i (i)}
      <rect class="risk" data-testid="operation-risk-bar" data-risk={r.kind} x={x(r.from)} y={top - 8} width={Math.max(4, x(r.to ?? to) - x(r.from))} height="8" rx="2"><title>{t(`operation.report.risk.${r.kind}` as Key)}</title></rect>
    {/each}
    {#each lines as l (l.unit)}
      <text class="lbl" x="4" y={l.y + 4}>{l.unit}</text>
      <line class="base" x1={X0} y1={l.y} x2={W - 6} y2={l.y} />
      {#each l.stops as s, i (i)}<rect class="down" x={x(s.a)} y={l.y - 5} width={Math.max(3, x(s.b) - x(s.a))} height="10" rx="2"><title>{t('operation.report.seq.down')}</title></rect>{/each}
      {#each l.catches as c, i (i)}<rect class="catch" x={x(c.a)} y={l.y - 5} width={Math.max(3, x(c.b) - x(c.a))} height="10" rx="2"><title>{t('operation.report.seq.back')}</title></rect>{/each}
      {#each l.marks as m, i (i)}<circle class="mark {m.kind}" cx={x(m.at)} cy={l.y} r="4"><title>{t(`operation.report.seq.${m.kind}` as Key)} {timeOfDay(m.at)}</title></circle>{/each}
    {/each}
  </svg>
  </div>
  <div class="key small muted">
    <span><i class="down"></i>{t('operation.report.seq.down')}</span><span><i class="catch"></i>{t('operation.report.seq.back')}</span><span><i class="risk"></i>{t('operation.report.risks.band')}</span>
  </div>

  <h4>{t('operation.report.leaders')}</h4>
  <ul class="leaders" data-testid="operation-leaders">
    {#each brokers as b (b)}
      {@const before = report.leaders_before?.[b] ?? 0}
      {@const after = report.leaders_after?.[b] ?? 0}
      <li data-broker={b}>
        <span class="mono">{b}</span>
        <span class="bars"><i class="before" style:width={`${(before / maxLeaders) * 100}%`}></i><i class="after" style:width={`${(after / maxLeaders) * 100}%`}></i></span>
        <span class="small muted">{num(before)} → {num(after)}</span>
      </li>
    {/each}
  </ul>
  <p class="small" data-testid="operation-not-preferred">{report.not_preferred > 0 ? t('operation.report.leaders.not', { n: num(report.not_preferred) }) : t('operation.report.leaders.ok')}</p>
  <p>
    <button type="button" class="act" disabled={!electable} onclick={onelect} data-testid="operation-elect">{t('operation.report.elect')}</button>
    {#if !electable}<span class="muted small" data-testid="operation-elect-closed">{t('operation.report.elect.closed')}</span>{/if}
  </p>
</div>

<style>
  h4 {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  .wrap {
    min-width: 0;
  }
  .chart {
    display: block;
    max-width: 100%;
    font-size: var(--t1);
  }
  .lbl {
    fill: var(--muted);
  }
  .base {
    stroke: var(--border);
  }
  .down {
    fill: var(--bad);
  }
  .catch {
    fill: var(--warn);
  }
  .risk {
    fill: var(--bad);
    opacity: 0.8;
  }
  .mark {
    fill: var(--ok);
    stroke: var(--surface);
  }
  .mark.deduced {
    fill: none;
    stroke: var(--warn);
    stroke-width: 1.5;
    stroke-dasharray: 2 2;
  }
  .key {
    display: flex;
    gap: var(--s1) var(--s4);
    flex-wrap: wrap;
  }
  .key i {
    display: inline-block;
    width: 0.8rem;
    height: 0.5rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
  }
  .key i.down {
    background: var(--bad);
  }
  .key i.catch {
    background: var(--warn);
  }
  .key i.risk {
    background: var(--bad);
    opacity: 0.8;
  }
  .leaders {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .leaders li {
    display: grid;
    grid-template-columns: 2.5rem minmax(0, 24rem) auto;
    min-width: 0;
    gap: var(--s2);
    align-items: center;
  }
  .bars {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .bars i {
    display: block;
    height: 5px;
    border-radius: var(--r1);
  }
  .bars .before {
    background: var(--muted);
    opacity: 0.55;
  }
  .bars .after {
    background: var(--role-moving);
  }
</style>
