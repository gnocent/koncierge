<script lang="ts">
  // The Résumé of a broker (provisional, lot P2): the indicators of what it holds and what passes through it, then the CPU, the memory and the
  // purge rate, which go to the gauges of the Santé pane (P3). Nothing is kept here: the page gives the broker, the figures of the cluster and the date.
  import { untrack } from 'svelte';
  import { api, type BrokerDetail, type Flow } from '../../lib/api';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { router } from '../../lib/router.svelte';
  import type { Thresholds } from '../../lib/limits';
  import BrokerFil from './Fil.svelte';
  import type { BrokerData } from '../../lib/brokerData.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    diskLimits,
    data,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    diskLimits: Thresholds;
    /** The readings of the thread and of the band, read once by the sheet. */
    data: BrokerData;
  } = $props();

  // « Ce qui passe par le broker » (S-3): one reading of the flow of the collection (never of the cluster), at the first draw of the pane and again
  // with the date and the window; its nodes carry their curves over the period of the band.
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
  // The trend of the rates produced and read: the curve of the node of the broker in the flow already read (the collection, never the cluster).
  // Direction: the second half of the period against the first, a gap under a tenth of the larger one is « stable »; only the points present count.
  const ownCurve = (kind: 'produced' | 'read') => (kind === 'produced' ? flow?.produced_series : flow?.read_series)?.[`b:${id}`]?.cells;
  // The messages read per second of the broker with the grid of the flow (its own origin and step), for the thread.
  const readMessages = $derived.by(() => {
    const cells = ownCurve('read');
    return cells && flow?.series_from !== undefined && flow.series_step ? { cells, from: flow.series_from, step: flow.series_step } : undefined;
  });
</script>


<BrokerFil {data} {cluster} {broker} {win} {at} diskThreshold={diskLimits.warn} readMessages={readMessages} />
