<script lang="ts">
  // The physical view of a cluster: the reading its three screens share, and the choice of the screen.
  import { untrack } from 'svelte';
  import { BrokerHealth } from '../lib/brokerHealth.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { parseSim, Reading } from '../lib/reading.svelte';
  import { router } from '../lib/router.svelte';
  import MachineScreen from './place/machine/Machine.svelte';
  import MapScreen from './place/map/Map.svelte';
  import RackScreen from './place/rack/Rack.svelte';
  import { Kept } from './place/kept.svelte';
  import type { PlaceProps } from './place/screen';

  let {
    view = 'cluster',
    rack,
    machine,
    ...page
  }: Omit<PlaceProps, 'reading' | 'health' | 'kept'> & {
    /** The route: the overview, or the zoom on a rack or a machine. */
    view?: 'cluster' | 'rack' | 'machine';
    rack?: string;
    machine?: string;
  } = $props();

  const reading = new Reading();
  // The figures of the cards of the brokers: the map, and the bytes that `/brokers` adds, read once a minute.
  const health = new BrokerHealth(() => reading.map, () => clusters.diskTarget());
  const kept = new Kept();
  // A reply to the replay of the parent: it waits for this reading too.
  $effect(() => page.register(reading.poll));
  $effect(() => {
    page.onreading?.(reading);
    return () => page.onreading?.(null);
  });
  $effect(() => {
    const [c, d, s] = [page.cluster, page.at, parseSim(router.query.get('sim'))];
    return untrack(() => reading.watch(c, d, s));
  });
</script>

{#if view === 'rack'}
  <RackScreen {...page} {reading} {health} {kept} rack={rack!} />
{:else if view === 'machine'}
  <MachineScreen {...page} {reading} {health} {kept} machine={machine!} />
{:else}
  <MapScreen {...page} {reading} {health} {kept} />
{/if}
