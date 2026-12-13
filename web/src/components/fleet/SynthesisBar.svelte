<script lang="ts">
  // The toolbar of the home, the first line under the title in every view: how many clusters, the order, the environments as
  // blocks (« All » takes the filter off), the search and the views. The server filters, searches and orders; the bar says what is asked.
  import ViewSwitch, { type ViewItem } from '../frame/ViewSwitch.svelte';
  import Info from '../Info.svelte';
  import { FLEET_SORTS, type FleetSort } from '../../lib/api';
  import type { FleetViewName } from '../../lib/fleetAddress';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';

  let { onenv }: { onenv: (env: string[]) => void } = $props();

  let timer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => () => clearTimeout(timer));
  function changed() {
    router.set(fleetView.toUrl());
    fleetView.reload();
  }
  const views = $derived<ViewItem[]>([
    { id: 'controle', titre: t('fleet.view.controle'), picto: 'shield', testid: 'fleet-view-controle', bulle: t('fleet.view.controle.tip') },
    { id: 'topologie', titre: t('fleet.view.topologie'), picto: 'subnet', testid: 'fleet-view-topologie', bulle: t('fleet.view.topologie.tip') },
    { id: 'dense', titre: t('fleet.dense.dense'), picto: 'queue', testid: 'fleet-density-dense' },
    { id: 'table', titre: t('fleet.dense.table'), picto: 'configuration', testid: 'fleet-density-table' },
  ]);
  const shown = $derived(fleetView.fleet?.items.length);
  const all = $derived(fleetView.fleet?.fleet.clusters);
  const envs = $derived(fleetView.fleet?.environments ?? []);
  const total = $derived(envs.reduce((n, e) => n + e.clusters, 0));
  const toggle = (e: string) => onenv(fleetView.env.includes(e) ? fleetView.env.filter((x) => x !== e) : [...fleetView.env, e]);

  function search(e: Event) {
    fleetView.q = (e.currentTarget as HTMLInputElement).value;
    clearTimeout(timer);
    timer = setTimeout(changed, 250);
  }
</script>

<div class="bar" data-testid="fleet-bar">
  {#if shown !== undefined && all !== undefined}<span class="count" data-testid="fleet-count">{t('fleet.count', { n: shown, all })}</span>{/if}
  <div class="grp" role="group" aria-label={t('fleet.bar.sort')} data-testid="fleet-sort">
    <span class="lab">{t('fleet.bar.sort')}</span>
    <span class="blk">
      {#each FLEET_SORTS as s (s)}
        <button type="button" aria-pressed={fleetView.sort === s} data-testid={`fleet-sort-${s}`} onclick={() => { fleetView.sort = s as FleetSort; changed(); }}>{t(`fleet.sort.${s}` as Key)}</button>
      {/each}
    </span>
    <Info text={t('fleet.sort.help')} />
  </div>
  <div class="grp" role="group" aria-label={t('fleet.bar.env')} data-testid="fleet-envs">
    <span class="blk">
      <button type="button" aria-pressed={fleetView.env.length === 0} data-testid="fleet-env-all" onclick={() => onenv([])}>{t('fleet.bar.envAll')} <i>{total}</i></button>
      {#each envs as e (e.environment)}
        <button type="button" aria-pressed={fleetView.env.includes(e.environment)} data-testid={`fleet-env-${e.environment}`} onclick={() => toggle(e.environment)}>{t(`home.environment.${e.environment}` as Key)} <i>{e.clusters}</i></button>
      {/each}
    </span>
  </div>
    <label class="search">
    <span class="sr">{t('fleet.bar.search')}</span>
    <input type="search" placeholder={t('fleet.bar.search')} title={t('fleet.bar.search')} value={fleetView.q} oninput={search} data-testid="fleet-search" />
  </label>
  <ViewSwitch items={views} valeur={fleetView.view} onchange={(v) => { fleetView.view = v as FleetViewName; changed(); }} />
</div>

<style>
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s2) var(--s3); margin: var(--s3) 0; }
  .count { font-weight: 600; white-space: nowrap; }
  .grp { display: flex; align-items: center; gap: var(--s2); }
  .lab { font-size: var(--t1); color: var(--muted); white-space: nowrap; }
  .blk { display: inline-flex; gap: var(--s1); flex-wrap: wrap; }
  .blk button { height: 28px; padding: 0 var(--s2); border-radius: var(--r1); border: 1px solid var(--border); background: var(--glass-hi); box-shadow: none; font-size: var(--t1); display: inline-flex; align-items: center; gap: var(--s2); white-space: nowrap; }
  .blk button[aria-pressed='true'] { background: var(--pick-bg); border-color: var(--pick-border); color: var(--pick-ink); font-weight: 600; }
  .blk i { font-style: normal; font-size: var(--t1); color: var(--muted); font-weight: 600; }
  .blk button[aria-pressed='true'] i { color: inherit; }
  .search { min-width: 7rem; flex: 1 1 8rem; max-width: 16rem; margin-left: auto; }
  .search input { width: 100%; height: 28px; border-radius: 999px; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
