<script lang="ts">
  // The bars of one axis of the distribution: a bar by partition, by broker or by rack, with the median (or the fair share) as a dotted line.
  // Beyond 48 bars, a band (minimum, quartiles, median, maximum) and the five heaviest named. Each bar leads to its object.
  import type { DistAxis, Distribution } from '../lib/api';
  import { MAX_BARS, awayBy, band, byPartition, sortedValues } from '../lib/distribution';
  import { bytes, num, rate } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';

  let {
    axis,
    dist,
    href,
  }: {
    axis: DistAxis;
    dist: Distribution;
    /** Where a bar leads: the partition, the broker; none for a rack. */
    href: (axis: DistAxis, id: string) => string | null;
  } = $props();

  const rows = $derived(sortedValues(axis));
  const top = $derived(Math.max(1e-9, axis.reference, ...rows.map((r) => r.value)));
  const away = $derived(awayBy(dist));
  const broken = $derived(new Set((dist.rule_broken ?? []).map((b) => String(b.partition))));
  const pct = (v: number) => `${Math.max(0.6, Math.min(100, (v / top) * 100))}%`;

  /** A value said with the unit of its axis. */
  function say(v: number): string {
    switch (axis.key) {
      case 'size':
        return bytes(v);
      case 'produced_bytes':
        return `${bytes(v)}/s`;
      case 'produced':
      case 'read':
        return t('flow.rate', { n: rate(v) });
      case 'lag':
        return num(Math.round(v));
      case 'leaders_by_broker':
        return tn('dist.unit.leaders', v);
      default:
        return tn('dist.unit.replicas', v);
    }
  }
  const label = (id: string) => (byPartition(axis) ? id : axis.key === 'replicas_by_rack' ? id : t('dist.broker', { id }));
  // What to add after a bar: the leaders held away from their preferred replica, the partition that breaks the rule of the racks.
  function extra(id: string): string {
    if (axis.key === 'leaders_by_broker' && away.get(id)) return ` · ${tn('dist.away', away.get(id) ?? 0)}`;
    if (byPartition(axis) && broken.has(id)) return ` · ${t('dist.broken')}`;
    return '';
  }
  // A bar that stands out: twice the median (the first level of the axis), or more than the fair share.
  const stands = (v: number) => (axis.reference_kind === 'median' ? axis.reference > 0 && v >= 2 * axis.reference : v > axis.reference);
  const levelOf = (v: number) => (stands(v) ? (axis.reference_kind === 'median' && v >= 4 * axis.reference ? 'red' : 'orange') : 'ok');

  const stats = $derived(rows.length > MAX_BARS ? band(axis) : null);
</script>

{#if stats}
  <div class="band" data-testid="dist-band" role="img" aria-label={t('dist.bandLabel', { min: say(stats.min), med: say(stats.med), max: say(stats.max) })}>
    <i class="range" style:left={pct(stats.min)} style:width={`${Math.max(0, ((stats.max - stats.min) / top) * 100)}%`}></i>
    <i class="box" style:left={pct(stats.q1)} style:width={`${Math.max(0.6, ((stats.q3 - stats.q1) / top) * 100)}%`}></i>
    <i class="med" style:left={pct(stats.med)}></i>
    <i class="ref" style:left={pct(axis.reference)}></i>
  </div>
  <p class="line" data-testid="dist-band-text">
    {t('dist.band', { min: say(stats.min), q1: say(stats.q1), med: say(stats.med), q3: say(stats.q3), max: say(stats.max), rows: num(rows.length) })}
    {#each stats.heaviest as h, i (h.id)}{i ? ', ' : ' '}{#if href(axis, h.id)}<a href={href(axis, h.id)} data-testid={`dist-heavy-${h.id}`}>{label(h.id)}</a>{:else}{label(h.id)}{/if} ({say(h.value)}){/each}.
  </p>
{:else}
  <div class="vbar" data-testid="dist-bars" data-axis={axis.key}>
    {#each rows as r (r.id)}
      {@const link = href(axis, r.id)}
      <span class="pn">{#if link}<a href={link} data-testid={`dist-bar-${r.id}`}>{label(r.id)}</a>{:else}{label(r.id)}{/if}</span>
      <span class="tk"><i class={levelOf(r.value)} style:width={pct(r.value)} data-level={levelOf(r.value)}></i><u style:left={pct(axis.reference)}></u></span>
      <span class="r" use:tip={axis.reference_kind === 'median' ? undefined : t('dist.fair', { n: num(Math.round(axis.reference * 10) / 10) })}>{say(r.value)}{extra(r.id)}</span>
    {/each}
  </div>
{/if}

<style>
  .vbar {
    display: grid;
    grid-template-columns: max-content minmax(6rem, 1fr) max-content;
    gap: var(--s1) var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .pn {
    font-family: var(--mono);
    text-align: right;
  }
  .tk {
    position: relative;
    height: 0.75rem;
    background: var(--well);
    border-radius: 0;
  }
  .tk i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    border-radius: 0;
    background: var(--accent);
    opacity: 0.75;
  }
  .tk i.orange {
    background: var(--warn);
    opacity: 1;
  }
  .tk i.red {
    background: var(--bad);
    opacity: 1;
  }
  .tk u {
    position: absolute;
    top: -2px;
    bottom: -2px;
    border-left: 2px dotted var(--text);
    text-decoration: none;
  }
  .r {
    color: var(--muted);
    white-space: nowrap;
  }
  .band {
    position: relative;
    height: 1.6rem;
    background: var(--well);
    border-radius: var(--r1);
  }
  .band i {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
  }
  .band .range {
    height: 2px;
    background: var(--muted);
  }
  .band .box {
    height: 1rem;
    background: var(--accent);
    opacity: 0.55;
    border-radius: var(--r1);
  }
  .band .med {
    height: 1.2rem;
    border-left: 2px solid var(--text);
  }
  .band .ref {
    height: 1.4rem;
    border-left: 2px dotted var(--text);
  }
  .line {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
