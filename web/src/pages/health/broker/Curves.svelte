<script lang="ts">
  // The curves of a broker: its disk, replicas and leaders, what its agent measures, the grid of its work hour by hour.
  import { untrack } from 'svelte';
  import AgentMetrics from '../../../components/AgentMetrics.svelte';
  import BrokerHeat from '../../../components/BrokerHeat.svelte';
  import Curve from '../../../components/Curve.svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import Saturation from '../../../components/Saturation.svelte';
  import { windowMs } from '../../../components/TimeBand.svelte';
  import WorkBandsNote from '../../../components/operations/WorkBandsNote.svelte';
  import { clusters } from '../../../lib/clusters.svelte';
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import type { Thresholds } from '../../../lib/limits';
  import { keep } from '../../../lib/links';
  import { ratio } from '../../../lib/metrics';
  import { enc, router } from '../../../lib/router.svelte';
  import { WorkBandsRead } from '../../../lib/workBandsRead.svelte';

  let {
    cluster,
    id,
    at,
    win,
    diskLimits,
  }: { cluster: string; id: number; at: number | undefined; win: string | null; diskLimits: Thresholds } = $props();

  const agents = $derived(!!clusters.byId(cluster)?.agents);

  // The work of the period (operations, restarts seen, jobs of Koncierge): bands on the curves and on the grid of the broker, read once.
  // One reading per span, each with its own note: the curves and the metrics have the window, the grid has its 72 hours.
  const work = new WorkBandsRead();
  const heat = new WorkBandsRead();
  const HEAT_MS = 72 * 3600_000;
  $effect(() => {
    const [c, d, w] = [cluster, at, win];
    untrack(() => work.start(c, d, windowMs(w)));
    return () => work.stop();
  });
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => heat.start(c, d, HEAT_MS));
    return () => heat.stop();
  });
</script>

<section class="panel zone curves-zone" aria-label={t('curve.title')} data-testid="broker-curves" data-anchor="curves">
  <p class="marks-link"><a href={keep(`/c/${enc(cluster)}/b/${id}`, { tab: 'activity', marks: router.query.get('marks') ?? undefined })} data-testid="broker-marks-link"><CurveIcon name="events" size={14} testid="broker-marks-link-icon" /> {t('phys.broker.activity.marks')} ↗</a></p>
  <Saturation {cluster} scope="broker" name={String(id)} {at} />
  <div class="curves" data-testid="broker-curves-grid">
    <Curve {cluster} kind="broker_disk_ratio" key={String(id)} title={t('broker.diskUsed')} {at} {win} bands={work.bands} format={ratio} ceil={1} icon="disk" thresholds={diskLimits} />
    <Curve {cluster} kind="broker_replicas" key={String(id)} title={t('broker.total')} {at} {win} bands={work.bands} format={num} icon="copies" />
    <Curve {cluster} kind="broker_leaders" key={String(id)} title={t('broker.leaders')} {at} {win} bands={work.bands} format={num} icon="crown" />
  </div>
  <WorkBandsNote read={work} />
</section>

{#if agents}
  <AgentMetrics {cluster} broker={id} {at} {win} bands={work.bands} />
{:else}
  <p class="muted" data-testid="health-noagent">{t('phys.gauge.mute.noagent')}</p>
{/if}

<BrokerHeat {cluster} {at} broker={id} bands={heat.bands} compact />
<WorkBandsNote read={heat} />

<style>
  .marks-link {
    margin: 0 0 var(--s2);
  }
  .curves-zone {
    container-type: inline-size;
    margin-top: var(--s3);
  }
  /* A curve is as wide as its comparison blocks need to stand on one line (about 33 rem, the root being 14 px): as many columns as fit, all of one width. */
  .curves {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(33rem, 1fr));
    gap: var(--s3);
  }
  /* The three curves stand on one line only when each keeps the 33 rem where its comparison blocks hold on one line: 3 × 33 rem and two gutters of 12 px. Under that, two side by side and the third below. */
  @container (min-width: calc(99rem + 24px)) {
    .curves {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }
  @media (max-width: 640px) {
    .curves {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
