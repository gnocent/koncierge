<script lang="ts">
  // The head of a broker's sheet, common to all its panes: the identity (rack, machine, version, role) and the band of five tiles.
  import type { BrokerDetail, ClusterMap } from '../../lib/api';
  import { api } from '../../lib/api';
  import { eachBroker } from '../../lib/eachBroker';
  import { enc } from '../../lib/router.svelte';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { dateTime, num, timeOfDay } from '../../lib/format';
  import { levelOf } from '../../lib/level';
  import { t } from '../../lib/i18n';
  import { bytesPerSecond, usualLine } from '../../lib/volume';
  import BrokerFilBand from './FilBand.svelte';
  import BrokerFilIdentity from './Identity.svelte';
  import type { BrokerData } from '../../lib/brokerData.svelte';
  import Deviation from '../../components/Deviation.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    map = null,
    health,
    simLost,
    stale,
    hrefOf,
    data,
    shortcuts = false,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The map of the cluster, already read by the page: the rack, the machine and the blades beside this one. Null until it is read. */
    map?: ClusterMap | null;
    /** The figures of the brokers of the cluster, read by the page: the throughput, the CPU and the RAM of this one. */
    health: Health | null;
    /** The simulation of a loss includes this broker. */
    simLost: boolean;
    /** Set aside by the collection: the figures are the last it heard. */
    stale: boolean;
    /** The address of a pane of this broker: where the figures of the band lead. */
    hrefOf: (pane: string) => string;
    /** The readings of the thread and of the band, read once by the sheet. */
    data: BrokerData;
    /** The sheet already holds the shortcuts to the panes (Description): the band keeps no link of its own to them. */
    shortcuts?: boolean;
  } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  // The version of Kafka of the broker (the last span the sheet of versions gives it); a failed read leaves it out.
  let version = $state<string | null>(null);
  $effect(() => {
    const c = cluster, d = at, own = id;
    const ctl = new AbortController();
    const now = d ?? Date.now();
    api.versions(c, now - 60_000, d === undefined ? 0 : d, ctl.signal)
      .then((v) => { if (!ctl.signal.aborted) version = v.brokers?.find((b) => b.broker === own)?.spans?.at(-1)?.line || null; })
      .catch(() => { if (!ctl.signal.aborted) version = null; });
    return () => ctl.abort();
  });
  const seen = $derived.by(() => {
    const o = { machine: '', brokers: 0, quorum: false };
    if (map) eachBroker(map, (b, m) => { o.brokers++; if (b.id === id) o.machine = m; if (b.voter || b.quorum_leader) o.quorum = true; });
    return o;
  });
  // No broker of the map is a voter: the quorum was not read (or is not KRaft), nothing is said of it.
  const controller = $derived<'active' | 'voter' | 'none' | null>(!seen.quorum ? null : broker.quorum_leader ? 'active' : broker.voter ? 'voter' : 'none');
  // Each figure has its bubble: what it is, the mean of the cluster, whether it is exact or estimated, and the date.
  const f = $derived(health?.figures.get(id));
  const when = $derived(t('broker.tip.at', { date: at === undefined ? t('common.now') : dateTime(at) }));
  const said = (lines: (string | undefined)[]) => lines.filter(Boolean).join('\n');
  const rates = $derived.by(() => {
    if (!f || !health) return null;
    const noBytes = !health.live ? t('broker.tip.past') : f.source === undefined ? t('broker.tip.notRead') : '';
    const mean = (n: number | null) => (n === null ? '—' : bytesPerSecond(n));
    return {
      produced: {
        text: f.produced === null ? '—' : `${f.producedEstimated ? '≈ ' : ''}${bytesPerSecond(f.produced)}`,
        tip: said([
          t('broker.tip.produced', { id }),
          f.produced === null ? (noBytes || t('vol.tip.unknown')) : t(f.producedEstimated ? 'broker.tip.estimated' : 'broker.tip.exact'),
          t('broker.tip.mean', { v: mean(health.mean.produced) }),
          usualLine(f.usualIn),
          when,
        ]),
      },
      read: {
        text: f.read === null ? '—' : `${f.readEstimated ? '≈ ' : ''}${bytesPerSecond(f.read)}`,
        tip: said([
          t('broker.tip.read', { id }),
          f.read === null
            ? f.source === 'agent_down'
              ? t('tile.tip.readMute', { id, since: f.since ? timeOfDay(f.since) : '—' })
              : f.produced !== null
                ? t('tile.tip.readRack', { id })
                : noBytes || t('tile.tip.readRack', { id })
            : t(f.readEstimated ? 'broker.tip.estimatedRead' : 'broker.tip.exact'),
          t('broker.tip.mean', { v: mean(health.mean.read) }),
          usualLine(f.usualOut),
          when,
        ]),
      },
    };
  });

  // The bubbles of the own lines of the tiles of the band: what the figure is, the mean of the cluster, the date.
  const mean = (v: number | undefined) => (health && v !== undefined ? num(Math.round(v)) : '—');
  const tips = $derived({
    written: rates?.produced.tip,
    read: rates?.read.tip,
    leaders: said([t('broker.tip.leaders'), t('broker.tip.followers'), t('broker.tip.mean', { v: mean(health?.mean.leaders) }), when]),
    outOfIsr: t('broker.tip.outOfIsr'),
    disk: said([t('broker.tip.disk'), broker.bytes ? t('broker.tip.size') : undefined, when]),
  });
</script>


{#snippet produced()}<Deviation figure={f?.usualIn} unit="bytes" />{/snippet}
{#snippet read()}<Deviation figure={f?.usualOut} unit="bytes" />{/snippet}

<BrokerFilIdentity {id} address={`${broker.host}:${broker.port}`} rack={broker.rack} machine={seen.machine} {version} leaders={broker.leaders} followers={broker.followers}
  brokers={seen.brokers} {controller} stopped={!!broker.lost} stoppedFor={data.stoppedSince != null ? Math.max(0, (at ?? Date.now()) - data.stoppedSince) : null} rackHref={broker.rack ? `${base}/rack/${enc(broker.rack)}` : undefined} />
<div class="strip" class:sim={simLost} class:hatch-stale={stale} data-anchor="figures">
  <BrokerFilBand band={data.band} grid={{ from: data.frame.from, step: data.frame.step }} produced={rates && !f?.producedEstimated ? produced : undefined} read={rates && !f?.readEstimated ? read : undefined} {tips} hrefs={shortcuts ? {} : { replicas: hrefOf('replicas'), health: hrefOf('health') }} leadersCount={broker.leaders} cap={levelOf(broker).niveau} />
</div>

<style>
  .strip {
    margin-bottom: var(--s3);
    border-radius: var(--r2);
  }
  /* The band sits right under the line of identity: its own bottom margin is the one of the strip. */
  .strip :global(.band) {
    margin-bottom: 0;
  }
  .strip.sim {
    border: 2px dashed var(--accent);
  }
</style>
