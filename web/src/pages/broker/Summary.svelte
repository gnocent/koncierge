<script lang="ts">
  // The Résumé of a broker (provisional, lot P2): the indicators of what it holds and what passes through it, then the CPU, the memory and the
  // purge rate, which go to the gauges of the Santé pane (P3). Nothing is kept here: the page gives the broker, the figures of the cluster and the date.
  import { untrack } from 'svelte';
  import { api, type BrokerDetail, type ClusterMap, type Flow } from '../../lib/api';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { eachBroker } from '../../lib/eachBroker';
  import { enc, router } from '../../lib/router.svelte';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { bytes, dateTime, num, pct, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { Thresholds } from '../../lib/limits';
  import { bytesPerSecond, usualLine } from '../../lib/volume';
  import BrokerFil from './Fil.svelte';
  import BrokerFilBand from './FilBand.svelte';
  import BrokerFilIdentity from './Identity.svelte';
  import type { BrokerBand } from '../../lib/brokerFilBand';
  import Deviation from '../../components/Deviation.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    map = null,
    health,
    used,
    diskLimits,
    simLost,
    stale,
    hrefOf,
    onsim,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The map of the cluster, already read by the page: the rack, the machine and the blades beside this one. Null until it is read. */
    map?: ClusterMap | null;
    /** The figures of the brokers of the cluster, read by the page: the throughput, the CPU and the RAM of this one. */
    health: Health | null;
    /** The share of the fullest disk, when known. */
    used: number | null;
    diskLimits: Thresholds;
    /** The simulation of a loss includes this broker. */
    simLost: boolean;
    /** Set aside by the collection: the figures are the last it heard. */
    stale: boolean;
    /** The address of a pane of this broker: where the figures of the band lead. */
    hrefOf: (pane: string) => string;
    onsim?: () => void;
  } = $props();

  // « Ce qui passe par le broker » (S-3): one reading of the flow of the collection (never of the cluster), at the first draw of the pane and again
  // with the date and the window; its nodes carry their curves over the period of the band.
  const base = $derived(`/c/${enc(cluster)}`);
  const win = $derived(router.query.get('win'));
  let flow = $state.raw<Flow | null>(null);
  let flowOf = '';
  const poll = new Poll();
  $effect(() => {
    const [c, b, d, w] = [cluster, id, at, win];
    untrack(() => {
      if (flowOf !== `${c}|${b}|${d ?? ''}|${w ?? ''}`) flow = null;
      flowOf = `${c}|${b}|${d ?? ''}|${w ?? ''}`;
      const { cols, step } = periodColumns(w);
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.flow(c, { view: 'physical', replication: '1', broker: String(b), series: '1', cols: String(cols), from: String(to - cols * step * 1000), to: String(to) }, d, signal);
          if (!signal.aborted) flow = r;
        },
        d === undefined,
      );
    });
    return () => untrack(() => poll.stop());
  });
  // The model of the band of the thread, told by it, and the time of its cells.
  let bandModel = $state.raw<BrokerBand | null>(null);
  // When the stop of a lost broker began (ms), read by the thread from the restarts; null = not known.
  let stoppedSince = $state<number | null>(null);
  let bandGrid = $state.raw({ from: 0, step: 1 });
  // The version of Kafka of the broker (the last span the sheet of versions gives it); a failed read leaves it out.
  let version = $state<string | null>(null);
  $effect(() => {
    const c = cluster, d = at;
    const ctl = new AbortController();
    const now = d ?? Date.now();
    api.versions(c, now - 60_000, d === undefined ? 0 : d, ctl.signal)
      .then((v) => { if (!ctl.signal.aborted) version = v.brokers?.find((b) => b.broker === id)?.spans?.at(-1)?.line || null; })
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
  // The trend of the rates produced and read: the curve of the node of the broker in the flow already read (the collection, never the cluster).
  // Direction: the second half of the period against the first, a gap under a tenth of the larger one is « stable »; only the points present count.
  const ownCurve = (kind: 'produced' | 'read') => (kind === 'produced' ? flow?.produced_series : flow?.read_series)?.[`b:${id}`]?.cells;
  // The messages read per second of the broker with the grid of the flow (its own origin and step), for the thread.
  const readMessages = $derived.by(() => {
    const cells = ownCurve('read');
    return cells && flow?.series_from !== undefined && flow.series_step ? { cells, from: flow.series_from, step: flow.series_step } : undefined;
  });

  // Each figure has its bubble: what it is, the mean of the cluster, whether it is exact or estimated, and the date.
  const f = $derived(health?.figures.get(id));
  const when = $derived(t('broker.tip.at', { date: at === undefined ? t('common.now') : dateTime(at) }));
  const meanOf = (pick: (x: NonNullable<typeof f>) => number | null) => {
    const v = [...(health?.figures.values() ?? [])].filter((x) => x.online).map(pick).filter((n): n is number => n !== null);
    return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null;
  };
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

<BrokerFilIdentity rack={broker.rack} machine={seen.machine} {version} leaders={broker.leaders} followers={broker.followers}
  brokers={seen.brokers} {controller} stopped={!!broker.lost} stoppedFor={stoppedSince != null ? Math.max(0, (at ?? Date.now()) - stoppedSince) : null} rackHref={broker.rack ? `${base}/rack/${enc(broker.rack)}` : undefined} />
<div class="strip" class:sim={simLost} class:hatch-stale={stale} data-anchor="figures">
  {#if bandModel}
    <BrokerFilBand band={bandModel} grid={bandGrid} produced={rates && !f?.producedEstimated ? produced : undefined} read={rates && !f?.readEstimated ? read : undefined} {tips} hrefs={{ replicas: hrefOf('replicas'), health: hrefOf('health') }} leadersCount={broker.leaders} />
  {/if}
</div>

<BrokerFil onstop={(v) => (stoppedSince = v)} onband={(b, g) => { bandModel = b; bandGrid = g; }} {cluster} {broker} {win} {at} {map} {health} diskThreshold={diskLimits.warn} readMessages={readMessages} />

<style>
  .strip {
    margin-bottom: var(--s3);
    border-radius: var(--r2);
  }
  .strip.sim {
    border: 2px dashed var(--accent);
  }
</style>
