<script lang="ts">
  // The bar of the home screen: the order, the density and the search. The server filters,
  // searches and orders; the bar only says what is asked, and the address keeps it.
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ViewSwitch, { type ViewItem } from '../frame/ViewSwitch.svelte';
  import Info from '../Info.svelte';
  import { FLEET_SORTS, type FleetSort } from '../../lib/api';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';

  let timer: ReturnType<typeof setTimeout> | undefined;

  function changed() {
    router.set(fleetView.toUrl());
    fleetView.reload();
  }

  const sorts: Choice<FleetSort>[] = FLEET_SORTS.map((s) => ({ value: s, text: t(`fleet.sort.${s}` as Key) }));
  const views = $derived<ViewItem[]>([
    { id: 'full', titre: t('fleet.dense.full'), picto: 'clusters', testid: 'fleet-density-full' },
    { id: 'dense', titre: t('fleet.dense.dense'), picto: 'queue', testid: 'fleet-density-dense' },
    { id: 'table', titre: t('fleet.dense.table'), picto: 'configuration', testid: 'fleet-density-table' },
  ]);
  // « n of N »: the clusters the filters keep, of the whole fleet.
  const shown = $derived(fleetView.fleet?.items.length);
  const all = $derived(fleetView.fleet?.fleet.clusters);

  function search(e: Event) {
    fleetView.q = (e.currentTarget as HTMLInputElement).value;
    clearTimeout(timer);
    timer = setTimeout(changed, 250);
  }
</script>

<div class="bar" data-testid="fleet-bar">
  {#if shown !== undefined && all !== undefined}<span class="count" data-testid="fleet-count">{t('fleet.count', { n: shown, all })}</span>{/if}
  <div class="withhelp">
    <Blocks
      label={t('fleet.bar.sort')}
      name="fleet-sort"
      choices={sorts}
      value={fleetView.sort}
      onchange={(v) => {
        fleetView.sort = v;
        changed();
      }}
    />
    <Info text={t('fleet.sort.help')} />
  </div>
  <ViewSwitch
    items={views}
    valeur={fleetView.view}
    onchange={(v) => {
      fleetView.view = v === 'table' ? 'table' : v === 'dense' ? 'dense' : 'full';
      changed();
    }}
  />
  <label class="search">
    <span class="sr">{t('fleet.bar.search')}</span>
    <input type="search" placeholder={t('fleet.bar.search')} value={fleetView.q} oninput={search} data-testid="fleet-search" />
  </label>
</div>

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3) var(--s5);
    margin-bottom: var(--s3);
  }
  .count {
    font-weight: 600;
  }
  .withhelp {
    display: flex;
    align-items: flex-end;
    gap: 0;
  }
  .search {
    margin-left: auto;
    min-width: 14rem;
  }
  .search input {
    width: 100%;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
</style>
