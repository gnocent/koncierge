<script lang="ts">
  // The Santé pane of a broker (lot P3a): its disks, the replication it carries, the curves of its disk, replicas and leaders, the grid of its work.
  // The page gives the broker, the date, the window and the marks; the readings of the work of the period start here, with the pane.
  import { untrack } from 'svelte';
  import type { BrokerDetail } from '../../lib/api';
  import { LOAD_THRESHOLDS, type Health } from '../../lib/brokerHealth.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { num, pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { brokerGauges, type Gauge } from '../../lib/physique/gauges';
  import type { Thresholds } from '../../lib/limits';
  import { enc, router } from '../../lib/router.svelte';
  import { bytesPerSecond } from '../../lib/volume';
  import { tip } from '../../lib/tip';
  import { ratio } from '../../lib/metrics';
  import type { pageMarks } from '../../lib/marksRead.svelte';
  import { WorkBandsRead } from '../../lib/workBandsRead.svelte';
  import AgentMetrics from '../../components/AgentMetrics.svelte';
  import BrokerDisks from '../../components/BrokerDisks.svelte';
  import BrokerHeat from '../../components/BrokerHeat.svelte';
  import BrokerReplication from '../../components/BrokerReplication.svelte';
  import Curve from '../../components/Curve.svelte';
  import HealthFigures from './HealthFigures.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { keep } from '../../lib/links';
  import Saturation from '../../components/Saturation.svelte';
  import { windowMs } from '../../components/TimeBand.svelte';
  import WorkBandsNote from '../../components/operations/WorkBandsNote.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    win,
    marks,
    diskLimits,
    health = null,
    used = null,
    stale = false,
    hrefOf,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The window of the curves, as the address says it. */
    win: string | null;
    /** The marks of the curves: the page reads them, Activité shares them. */
    marks: ReturnType<typeof pageMarks>;
    diskLimits: Thresholds;
    /** The figures of the brokers of the cluster, read by the page (live only). */
    health?: Health | null;
    /** Share of the fullest disk of the broker, 0 to 1; null when unknown. */
    used?: number | null;
    /** The source of the broker is silent: its values are the last heard. */
    stale?: boolean;
    /** The address of a pane of this broker. */
    hrefOf: (pane: string) => string;
  } = $props();

  // The four gauges head the pane; each opens its block, one at a time, Débit when the address says nothing (`view=disk|sat|repl`).
  const VIEWS = ['disk', 'rate', 'sat', 'repl'] as const;
  type View = (typeof VIEWS)[number];
  const asked = $derived(router.query.get('view'));
  const view = $derived<View>((VIEWS as readonly string[]).includes(asked ?? '') ? (asked as View) : 'rate');
  const show = (v: View) => router.set({ view: v === 'rate' ? null : v });

  const agents = $derived(!!clusters.byId(cluster)?.agents);
  const f = $derived(health?.figures.get(id));
  const silent = $derived(stale || f?.source === 'agent_down');
  const gauges = $derived<Gauge[]>(
    brokerGauges({
      used,
      diskLimits,
      produced: f?.produced ?? null,
      read: f?.read ?? null,
      meanProduced: health?.mean.produced ?? null,
      meanRead: health?.mean.read ?? null,
      hot: f?.hot ?? [],
      cpu: f?.cpu ?? null,
      ram: f?.ram ?? null,
      loadLimits: LOAD_THRESHOLDS,
      agents,
      live: !!health?.live,
      silent,
      bytesRead: f?.source !== undefined,
      outOfIsr: broker.out_of_isr,
    }),
  );
  // The figure under the dial; an estimated rate carries the « ≈ » that the other screens give it.
  const said = (g: Gauge): string => {
    if (g.value === null) return '?';
    if (g.unit === 'share') return pct(g.value * 100);
    if (g.unit === 'count') return num(g.value);
    const est = f ? (f.read !== null ? f.readEstimated : f.producedEstimated) : false;
    return `${est ? '≈ ' : ''}${bytesPerSecond(g.value)} ${t(f?.read !== null ? 'phys.gauge.rate.read' : 'phys.gauge.rate.produced')}`;
  };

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

<HealthFigures {broker} {id} {at} {health} {stale} {hrefOf} />
<div class="gauges" data-testid="broker-gauges">
  {#each gauges as g (g.id)}
    <button type="button" class="gauge {g.level}" aria-expanded={view === g.id} data-testid="broker-gauge-{g.id}" data-level={g.level} use:tip={g.reason ? t(`phys.gauge.mute.${g.reason}`) : t(`phys.gauge.${g.id}.tip`)} onclick={() => show(g.id)}>
      <span class="name">{t(g.label as 'phys.gauge.disk.label')}</span>
      <span class="dial">
        <svg viewBox="0 0 120 68" width="120" height="68" aria-hidden="true">
          <path d="M10 62A50 50 0 0 1 110 62" pathLength="100" fill="none" stroke="var(--border)" stroke-width="12" stroke-linecap="round" />
          {#if g.level !== 'mute'}
            <path d="M10 62A50 50 0 0 1 110 62" pathLength="100" fill="none" stroke="var(--{g.level})" stroke-width="12" stroke-linecap="round" stroke-dasharray="{Math.max(g.fill, 2)} 100" />
          {/if}
        </svg>
        <span class="figure" data-testid="broker-gauge-{g.id}-value">{said(g)}</span>
      </span>
      <span class="sub">{g.reason ? t(`phys.gauge.mute.${g.reason}`) : g.id === 'rate' && f?.read === null ? t('phys.gauge.rate.subProduced') : t(`phys.gauge.${g.id}.sub`)}</span>
    </button>
  {/each}
</div>

{#if view === 'disk'}
  <BrokerDisks dirs={broker.log_dirs} limits={diskLimits} live={at === undefined} />
{:else if view === 'repl'}
  <!-- The catch-up is read from the last two readings of the sizes: it has no past. It says so and greys, it never shows another date in silence. -->
  {#if at !== undefined}
    <p class="muted past" data-testid="broker-repl-past">{t('phys.cf.past')}</p>
  {:else}
    <BrokerReplication {cluster} {id} {at} />
  {/if}
{:else if view === 'sat'}
  {#if agents}
    <AgentMetrics {cluster} broker={id} {at} {win} bands={work.bands} />
  {:else}
    <p class="muted" data-testid="health-noagent">{t('phys.gauge.mute.noagent')}</p>
  {/if}
  <WorkBandsNote read={work} />
{:else}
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

<BrokerHeat {cluster} {at} broker={id} bands={heat.bands} compact />
<WorkBandsNote read={heat} />
{/if}

<style>
  .gauges {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: var(--s3);
    margin-bottom: var(--s3);
  }
  .gauge {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--s1);
    padding: var(--s3);
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    text-align: center;
    cursor: pointer;
    color: inherit;
  }
  .gauge:hover {
    background: var(--row-hover);
  }
  .gauge[aria-expanded='true'] {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-ring);
  }
  .name {
    font-size: var(--t3);
    font-weight: 600;
  }
  /* The figure is written under the arc, never on it: a long value (« ≈ 2,3 KiB/s ») would touch the two ends of the dial. */
  .dial {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--s1);
    max-width: 100%;
  }
  .dial svg {
    display: block;
  }
  .figure {
    max-width: 100%;
    overflow-wrap: anywhere;
    font-size: var(--t5);
    font-weight: 600;
    line-height: 1;
    color: var(--muted);
  }
  .ok .figure {
    color: var(--ok-ink);
  }
  .warn .figure {
    color: var(--warn-ink);
  }
  .bad .figure {
    color: var(--bad-ink);
  }
  .sub {
    font-size: var(--t1);
    color: var(--muted);
  }
  .past {
    padding: var(--s3);
    background: var(--surface);
    border: 1px dashed var(--border);
    border-radius: var(--r2);
    opacity: 0.7;
  }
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
