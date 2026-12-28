<script lang="ts">
  // The fleet as read: the verdict and the five figures, the choice of the environment and of the view, and the clusters.
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { lineFits } from '../../lib/topFit';
  import type { Address } from './address';
  import Crowd from './Crowd.svelte';
  import Foot from './Foot.svelte';
  import Rows from './Rows.svelte';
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
  // The box draws nothing without a height, and only the drawing says its own: it starts from a floor.
  let needs = $state(320);
  let drawn = $state<string[]>([]);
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
  // A second click on the cluster chosen by the address enters it, as its link does.
  const pick = (id: string | null) => (id !== null && id === address.cluster ? router.go(`/c/${encodeURIComponent(id)}`) : router.set({ cluster: id }));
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
<Card testid="fleet-card" titre={address.view !== 'draw' ? undefined : t(items.length > 5 ? 'park.card.crowd' : 'park.card.order')} {filtre} plein={address.view === 'draw'}>
  {#if items.length === 0}
    <Empty testid="fleet-nomatch" picto="cluster" phrase={t('fleet.noMatch')} action={{ texte: t('fleet.clear'), testid: 'fleet-clear', onclick: onclear }} />
  {:else if address.view === 'table'}
    <Table asked={address.cluster} {items} blocks={fleetView.blocks} {chosen} {words} {morning} sort={address.sort} dir={address.dir} onpick={pick} onsort={(sort, desc) => router.set({ as: 'table', sort, dir: desc ? 'desc' : 'asc' })} />
  {:else}
    <DrawDefs />
    <div class="drawing">
      {#if items.length <= 5}
        <DrawBox label={t('park.card.draw')} minH={8 + items.length * 127}>
          {#snippet children(w, h)}
            <Rows asked={address.cluster} {items} blocks={fleetView.blocks} {chosen} {words} {morning} {w} {h} onpick={pick} />
          {/snippet}
        </DrawBox>
      {:else}
        <DrawBox label={t('park.crowd.draw')} minH={needs}>
          {#snippet children(w, h)}
            <Crowd asked={address.cluster} {items} blocks={fleetView.blocks} {chosen} {words} {morning} {w} {h} onpick={pick} bind:needs bind:drawn />
          {/snippet}
        </DrawBox>
      {/if}
      <!-- The hours and the legend stay in sight while the rows scroll. -->
      <div class="foot">
        <DrawBox label={t('park.card.foot')} h={items.length <= 5 ? 58 : 34}>
          {#snippet children(w)}
            <Foot {items} span={address.span} {w} drawn={items.length <= 5 ? undefined : drawn} onspan={(s) => router.set({ span: s === '7d' ? s : null })} />
          {/snippet}
        </DrawBox>
      </div>
    </div>
  {/if}
</Card>

<style>
  .drawing {
    display: flex;
    flex-direction: column;
    min-height: 100%;
  }
  .foot {
    position: sticky;
    bottom: 0;
    flex: none;
    background: var(--surface);
    border-radius: 0 0 var(--r2) var(--r2);
  }
  /* On a phone the field takes what the title leaves, or a line of its own: its words are read whole. */
  @media (max-width: 700px) {
    :global([data-testid='fleet-card'] .filtre),
    input[type='search'] {
      flex: 1 1 9.5rem;
      width: 100%;
    }
  }
</style>
