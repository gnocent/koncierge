<script lang="ts">
  // The curve of the object that a replay was in the problem the most (figure 2a of v30): its measure at each slice of 5 minutes, the threshold in
  // dashes, the stretches in the problem in red. Moyenne de 5 min : a peak shorter than that does not show.
  import type { RuleTop } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { ruleUnitValue, signedPercent } from '../../lib/rules';
  import { topChart } from '../../lib/ruleReplay';

  let { top, threshold, metric, days }: { top: RuleTop; threshold?: number; metric: string; days: number } = $props();

  const W = 600;
  const H = 150;
  const chart = $derived(topChart(top, threshold, W, H));
  const word = (v: number) => (top.unit === '%' ? signedPercent(v) : ruleUnitValue(top.unit, v));
</script>

{#if chart}
  <div class="top" data-testid="replay-top" data-object={top.object} data-points={top.points.length}>
    <h4>{t('rules.rp.topTitle', { metric, object: top.object, n: days })}</h4>
    <svg viewBox="0 0 {W} {H}" role="img" aria-label={t('rules.rp.topAria', { object: top.object })} preserveAspectRatio="none">
      {#each chart.zones as z, i (i)}<rect class="zone" x={z.x} y="0" width={z.w} height={H} data-testid="replay-top-zone" />{/each}
      <path class="line" d={chart.line} />
      {#if chart.y !== undefined}<line class="thr" x1="0" x2={W} y1={chart.y} y2={chart.y} data-testid="replay-top-threshold" />{/if}
    </svg>
    <div class="ends"><span>{word(chart.lo)}</span><span>{dateTime(chart.from)} → {dateTime(chart.to)}</span><span>{word(chart.hi)}</span></div>
    <p class="note">{t('rules.rp.topNote')}</p>
  </div>
{/if}

<style>
  .top {
    margin-top: var(--s2);
  }
  h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  svg {
    width: 100%;
    height: 150px;
    display: block;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
  }
  .line {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  .thr {
    stroke: var(--bad);
    stroke-dasharray: 5 4;
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  .zone {
    fill: color-mix(in srgb, var(--bad) 16%, transparent);
  }
  .ends {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .note {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
