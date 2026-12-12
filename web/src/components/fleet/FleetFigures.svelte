<script lang="ts">
  // The figures of a cluster in a block: what is produced and read as two bars on the same scale, the storage as a gauge, the totals
  // as pictograms. No series reaches the home (R3 of the plan): there are no curves, only the two last values.
  import CurveIcon from '../CurveIcon.svelte';
  import type { FleetItem, FleetSummary } from '../../lib/api';
  import { bytes, num, rate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { c, s, testid = `fleet-figures-${c.id}` }: { c: FleetItem; s: FleetSummary; testid?: string } = $props();

  const top = $derived(Math.max(s.produce ?? 0, s.read ?? 0));
  const pct = (v: number | undefined) => (top > 0 && v !== undefined ? Math.max(3, Math.round((v / top) * 100)) : 0);
  const fill = $derived(s.storage && s.storage.total > 0 ? Math.min(100, Math.round((s.storage.used / s.storage.total) * 100)) : undefined);
</script>

<span class="fig" data-testid={testid}>
  <span class="tot">
    <span title={tn('fleet.brokers', c.totals.brokers)}><CurveIcon name="broker" size={13} testid="fleet-fig-brokers" />{num(c.totals.brokers)}</span>
    <span title={tn('unit.topics', c.totals.topics)}><CurveIcon name="cylinder" size={13} testid="fleet-fig-topics" />{num(c.totals.topics)}</span>
    <span title={tn('unit.partitions', c.totals.partitions)}><CurveIcon name="queue" size={13} testid="fleet-fig-partitions" />{num(c.totals.partitions)}{#if s.replication} × {num(s.replication)}{/if}</span>
    <span title={tn('fleet.groups', c.totals.groups)}><CurveIcon name="people" size={13} testid="fleet-fig-groups" />{num(c.totals.groups)}</span>
  </span>
  {#if c.state === 'ok'}
    <span class="row" title={t('fleet.fig.produced')}>
      <span class="lbl">{t('fleet.fig.produced')}</span>
      <span class="bar"><i style:width={`${pct(s.produce)}%`}></i></span>
      <b>{s.produce !== undefined ? `${rate(s.produce)} msg/s` : '—'}</b>
    </span>
    <span class="row" title={t('fleet.fig.read')}>
      <span class="lbl">{t('fleet.fig.read')}</span>
      <span class="bar"><i style:width={`${pct(s.read)}%`}></i></span>
      <b>{s.read !== undefined ? `${rate(s.read)} msg/s` : '—'}</b>
    </span>
    <span class="row" title={t('fleet.fig.storage')}>
      <span class="lbl">{t('fleet.fig.storage')}</span>
      <span class="bar gauge" class:warn={fill !== undefined && fill >= 80} role="img" aria-label={fill !== undefined ? `${fill} %` : '—'} data-part={fill}><i style:width={`${fill ?? 0}%`}></i></span>
      <b>{s.storage ? `${bytes(s.storage.used)}${fill !== undefined ? ` · ${fill} %` : ''}` : '—'}</b>
    </span>
  {/if}
</span>

<style>
  .fig {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .tot {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .tot > span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .row {
    display: grid;
    grid-template-columns: 4.5rem 1fr auto;
    align-items: center;
    gap: var(--s2);
  }
  .lbl {
    color: var(--muted);
  }
  .bar {
    display: block;
    height: var(--s1);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .gauge.warn i {
    background: var(--warn);
  }
</style>
