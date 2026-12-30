<script lang="ts">
  // The fleet as read: the verdict and the five figures, the choice of the environment and of the view, and the clusters.
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { lineFits } from '../../lib/topFit';
  import type { Address } from './address';
  import Cards from './Cards.svelte';
  import Table from './Table.svelte';
  import type { Words } from './says';
  import type { FleetItem } from '../../lib/api/home';
  import type { Head } from './top';

  interface Props {
    items: FleetItem[];
    head: Head;
    address: Address;
    chosen: string | null;
    words: Words;
    onclear: () => void;
  }

  let { items, head, address, chosen, words, onclear }: Props = $props();

  let width = $state(0);
  const line = $derived(!width || lineFits(head.verdict, head.items, width) ? head : head.short);
  const envs = $derived(fleetView.fleet?.environments ?? []);
  const total = $derived(envs.reduce((n, e) => n + e.clusters, 0));
  const axes = $derived([
    { value: 'all', text: t('park.line.all'), tag: String(total), testid: 'fleet-env-all' },
    ...envs.map((e) => ({ value: e.environment, text: t(`home.environment.${e.environment}` as Key), tag: String(e.clusters), testid: `fleet-env-${e.environment}` })),
  ]);
  const morning = $derived({ answer: fleetView.morning, failed: fleetView.morningFailed });
  const vues = [
    { forme: 'drawing' as const, id: 'draw', testid: 'fleet-view-draw' },
    { forme: 'table' as const, id: 'table', testid: 'fleet-view-table' },
  ];
  const search = (e: Event) => router.set({ q: (e.currentTarget as HTMLInputElement).value.trim() || null });
  // A second click on the cluster chosen by the address enters it, as its link does; an arrow that comes to it only moves.
  const pick = (id: string | null, moving = false) => {
    if (id === null || id !== address.cluster) router.set({ cluster: id });
    else if (!moving) router.go(`/c/${encodeURIComponent(id)}`);
  };
</script>

<div bind:clientWidth={width}>
  {#if items.length}<Indicators testid="fleet-indicators" verdict={line.verdict} items={line.items} />{/if}
</div>
<ChoiceLine
  name="fleet"
  question={t('park.line.question')}
  {axes}
  axe={address.env ?? 'all'}
  onaxe={(v) => router.set({ env: v === 'all' ? null : v })}
  {vues}
  vue={address.view}
  onvue={(id) => router.set({ as: id === 'table' ? 'table' : null, sort: null, dir: null })}
/>
{#snippet filtre()}
  <input type="search" placeholder={t('park.search')} title={t('fleet.bar.search')} aria-label={t('fleet.bar.search')} value={address.q} oninput={search} data-testid="fleet-search" />
{/snippet}
<Card testid="fleet-card" titre={address.view !== 'draw' ? undefined : t(items.length > 1 ? 'park.card.order' : 'park.card.one')} {filtre} plein={address.view === 'draw'}>
  {#if items.length === 0}
    <Empty testid="fleet-nomatch" picto="cluster" phrase={t('fleet.noMatch')} action={{ texte: t('fleet.clear'), testid: 'fleet-clear', onclick: onclear }} />
  {:else if address.view === 'table'}
    <Table {items} blocks={fleetView.blocks} {chosen} {words} {morning} sort={address.sort} dir={address.dir} onpick={pick} onsort={(sort, desc) => router.set({ as: 'table', sort, dir: desc ? 'desc' : 'asc' })} />
  {:else}
    <DrawDefs />
    <Cards {items} blocks={fleetView.blocks} actions={fleetView.fleet?.actions.items ?? []} {chosen} {words} {morning} span={address.span} onpick={pick} onspan={(s) => router.set({ span: s === '7d' ? s : null })} />
  {/if}
</Card>

<style>
  /* On a phone the field takes what the title leaves, or a line of its own: its words are read whole. */
  @media (max-width: 700px) {
    :global([data-testid='fleet-card'] .filtre),
    input[type='search'] {
      flex: 1 1 9.5rem;
      width: 100%;
    }
  }
</style>
