<script lang="ts">
  import { createRawSnippet, untrack } from 'svelte';
  import type { FleetAction, Issue } from '../lib/api';
  import type { Etat } from '../lib/frame.svelte';
  import Icon from '../components/Icon.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import FleetBar from '../components/fleet/FleetBar.svelte';
  import FleetBlock from '../components/fleet/FleetBlock.svelte';
  import FleetRow from '../components/fleet/FleetRow.svelte';
  import FleetTable from '../components/fleet/FleetTable.svelte';
  import FleetDetail from '../components/fleet/FleetDetail.svelte';
  import NextActions from '../components/fleet/NextActions.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import type { Groupe } from '../components/frame/FilterDrawer.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { fleetView } from '../lib/fleetView.svelte';
  import { dateTime } from '../lib/format';
  import { fleetIndicators } from '../lib/fleetIndicators';
  import { openedOf } from '../lib/fleetAddress';
  import { t, tn, type Key } from '../lib/i18n';
  import { issueTitle } from '../lib/issues';
  import { lineTarget } from '../lib/fleet';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';

  // Once, on arrival: the filters come from the address, the reading starts. What the reading touches is not this effect's to follow.
  $effect(() => {
    clusters.load();
    untrack(() => {
      fleetView.fromUrl(router.query);
      fleetView.start();
    });
    return () => fleetView.stop();
  });

  // The cluster whose detail is open is the address's, at every change of it (a click on a block, a link, the back button).
  $effect(() => {
    const id = openedOf(router.query);
    untrack(() => fleetView.open(id));
  });

  /** Back to every cluster: the filters at their defaults, in the address too. */
  function clear() {
    fleetView.env = [];
    fleetView.q = '';
    fleetView.sort = 'sick';
    router.set(fleetView.toUrl());
    fleetView.reload();
  }

  // The blocks that are in view ask for their bodies, and no other does (the server never reads a cluster for them).
  const inView = new Set<string>();
  function watch(node: HTMLElement, id: string) {
    const obs = new IntersectionObserver((entries) => {
      for (const e of entries) (e.isIntersecting ? inView.add(id) : inView.delete(id));
      fleetView.see([...inView]);
    });
    obs.observe(node);
    return {
      destroy() {
        obs.disconnect();
        inView.delete(id);
      },
    };
  }

  // The blocks: the order is the server's. Until its first answer the list of the clusters stands, in its own order.
  const items = $derived(fleetView.fleet?.items ?? null);
  const sum = $derived(fleetView.fleet?.fleet);
  // The cluster that the address opens, if the answer holds it (a filtered or unknown one opens nothing and stays in the address).
  // A fleet of one cluster opens it of itself, with nothing to close.
  const alone = $derived(items?.length === 1 && (fleetView.fleet?.environments ?? []).reduce((n, e) => n + e.clusters, 0) === 1);
  const opened = $derived(fleetView.opened ? (items?.find((c) => c.id === fleetView.opened) ?? null) : alone ? items![0] : null);

  // The six indicators: a link each to the first cluster concerned (the filters stay), the share drawn in line with the tokens of the charter.
  const TONE = { severe: 'var(--bad)', warn: 'var(--warn)' } as Record<string, string>;
  const gauge = (id: string, parts: { key: string; share: number }[]) =>
    createRawSnippet(() => ({
      render: () => {
        const pct = (x: number) => Math.round(x * 100);
        const segs = parts
          .filter((p) => p.share > 0)
          .map((p, i) => `<i style="display:block;height:100%;width:${pct(p.share)}%;background:${TONE[p.key] ?? 'var(--accent)'};opacity:${i % 2 ? 0.55 : 1}"></i>`)
          .join('');
        const total = pct(parts.reduce((n, p) => n + p.share, 0));
        return `<span role="img" aria-label="${total} %" data-testid="fleet-sum-${id}-gauge" data-part="${total}" style="display:flex;flex:none;align-self:center;width:calc(var(--s5) * 2);height:var(--s1);border-radius:var(--r1);background:var(--border);overflow:hidden">${segs}</span>`;
      },
    }));
  // The state of the screen, from the same figures: bad for a cluster not reached or high problems, warn for medium ones; the first
  // next action is the advice. Mute until the first answer and while the reading fails.
  const etat = $derived.by<Etat>(() => {
    const first = fleetView.fleet?.actions.items[0];
    const advice = (a: FleetAction) => {
      const to = lineTarget(a.cluster, a);
      const kind = a.kind === 'cluster_unreachable' || a.kind === 'cluster_failed' || a.kind === 'cluster_never';
      return [{ texte: t('fleet.state.first'), href: href(to.path, to.query), lien: `${a.cluster_name} · ${kind ? t(`fleet.action.${a.kind}` as Key) : issueTitle(a as unknown as Issue)}`, testid: 'fleet-state-first' }];
    };
    if (!sum || !clusters.loaded) return { niveau: 'mute', texte: t('fleet.state.loading'), court: t('fleet.state.loading.short') };
    if (clusters.list.length === 0) return { niveau: 'mute', texte: t('fleet.state.empty'), court: t('fleet.state.empty.short') };
    if (fleetView.error) return { niveau: 'mute', texte: t('fleet.state.failing'), court: t('fleet.state.failing.short') };
    const lost = sum.unreachable + sum.never;
    const conseils = first ? advice(first) : undefined;
    if (sum.severe > 0 || lost > 0) {
      const high = `${sum.severe} ${tn('fleet.ind.severe', sum.severe)}`;
      return { niveau: 'bad', texte: t('fleet.state.bad', { high, lost: `${lost} ${tn('fleet.ind.unreachable', lost)}` }), court: t('fleet.state.bad.short'), conseils };
    }
    if (sum.warn > 0) return { niveau: 'warn', texte: t('fleet.state.warn', { warn: `${sum.warn} ${tn('fleet.ind.warn', sum.warn)}` }), court: t('fleet.state.warn.short'), conseils };
    return { niveau: 'ok', texte: t('fleet.state.ok'), court: t('fleet.state.ok.short'), conseils };
  });

  // The environments, as a group of the filter line: the count of clusters is in the label of the option.
  const groupes = $derived<Groupe[]>([
    { id: 'env', titre: t('fleet.bar.env'), options: (fleetView.fleet?.environments ?? []).map((e) => ({ id: e.environment, titre: `${t(`home.environment.${e.environment}` as Key)} · ${e.clusters}` })) },
  ]);
  const actifs = $derived(fleetView.env.map((e) => `env:${e}`));
  const envIds = $derived(Object.fromEntries((fleetView.fleet?.environments ?? []).map((e) => [`env:${e.environment}`, `fleet-env-${e.environment}`])));
  function envChanged(next: string[]) {
    fleetView.env = next.map((k) => k.slice('env:'.length));
    router.set(fleetView.toUrl());
    fleetView.reload();
  }

  const IDS = {
    clusters: { testid: 'fleet-sum-clusters' },
    severe: { testid: 'fleet-sum-severe' },
    warn: { testid: 'fleet-sum-warn' },
    info: { testid: 'fleet-sum-info' },
    upcoming: { testid: 'fleet-sum-upcoming' },
    unreachable: { testid: 'fleet-sum-unreachable' },
  };
  const band = $derived.by<Indicateur[]>(() => {
    if (!sum) return [];
    return fleetIndicators(sum, fleetView.fleet?.environments ?? [], items ?? []).map((i) => ({
      id: i.id,
      valeur: String(i.value),
      libelle: tn(`fleet.ind.${i.id}` as 'fleet.ind.clusters', i.value),
      niveau: i.niveau,
      bulle: i.id === 'clusters' ? t('fleet.sum.help') : undefined,
      suite: gauge(i.id, i.parts),
      href: i.id === 'clusters' ? href('/') : href('/', { ...fleetView.toUrl(), cluster: i.first }),
      testid: IDS[i.id].testid,
    }));
  });
</script>

<Screen id="parc" {etat} aide={t('fleet.help')}>
{#snippet titre()}<h1><Icon name="home" size={20} /> {t('home.title')}</h1>{/snippet}
{#snippet actions()}
  {#if session.info?.role === 'operator'}
    <a class="btn" href={href('/settings', { section: 'clusters' })} data-testid="fleet-declare-bar">{t('fleet.declare.bar')}</a>
  {:else}
    <button type="button" disabled title={t('fleet.declare.off')} aria-label={`${t('fleet.declare.bar')} ${t('fleet.declare.off')}`} data-testid="fleet-declare-bar">{t('fleet.declare.bar')}</button>
  {/if}
{/snippet}
{#snippet droite()}
  {#if opened}<FleetDetail c={opened} body={fleetView.blocks[opened.id]} closable={!alone} />{/if}
  <NextActions />
{/snippet}
{#if sum}<Indicators items={band} testid="fleet-summary" />{/if}
{#if clusters.error}<div class="banner warn">{t('common.error', { msg: clusters.error })}</div>{/if}
{#if !clusters.loaded}
  <p class="muted loading">{t('common.loading')}</p>
{:else if clusters.list.length === 0}
  <div class="none" data-testid="fleet-none">
    {#if session.info?.role === 'operator'}
      <p>{t('fleet.none.admin')}</p>
      <a class="btn" href={href('/settings')} data-testid="fleet-declare">{t('fleet.none.declare')}</a>
    {:else}
      <p class="muted" data-testid="fleet-none-reader">{t('fleet.none.reader')}</p>
    {/if}
  </div>
{:else if items}
  {#if fleetView.error}
    <!-- The reading fails and the page keeps its last blocks: it says since when, never a page that stays as it was without a word. -->
    <div class="banner warn" data-testid="fleet-failing" role="alert">
      {t('fleet.error.since', { at: dateTime(fleetView.failingSince), msg: fleetView.error })}
      <button onclick={() => fleetView.reload()} data-testid="fleet-retry">{t('fleet.retry')}</button>
    </div>
  {/if}
  <FilterLine {groupes} {actifs} onchange={envChanged} testids={envIds} />
  <FleetBar />
  {#if items.length === 0}
    <p class="muted" data-testid="fleet-nomatch">{t('fleet.noMatch')} <button class="link" onclick={clear} data-testid="fleet-clear">{t('fleet.clear')}</button></p>
  {/if}
  {#if fleetView.view === 'table'}
    <FleetTable {items} bodies={fleetView.blocks} opened={fleetView.opened} onopen={(id) => router.set({ cluster: fleetView.opened === id ? null : id })} {watch} />
  {:else}
    <div class="grid" class:dense={fleetView.dense} data-testid="fleet-grid" data-density={fleetView.dense ? 'dense' : 'full'}>
      {#each items as c (c.id)}
        <div use:watch={c.id}>{#if fleetView.dense}<FleetRow {c} body={fleetView.blocks[c.id]} />{:else}<FleetBlock {c} body={fleetView.blocks[c.id]} />{/if}</div>
      {/each}
    </div>
  {/if}
  <!-- The key of the colours is under the grid: the grid starts at the same place in every density. -->
  {#if fleetView.dense}
    <p class="legend muted" data-testid="fleet-legend">
      {t('fleet.legend.lead')}
      {#each ['severe', 'warn', 'info', 'upcoming'] as l (l)}<span class="key" data-level={l}>{tn(`fleet.ind.${l}` as 'fleet.ind.info', 2)}</span>{/each}
      <span class="key">{t('fleet.legend.band')}</span>
    </p>
  {/if}
{:else if fleetView.error}
  <div class="banner warn" data-testid="fleet-error" role="alert">
    {t('fleet.error.first', { msg: fleetView.error })}
    <button onclick={() => fleetView.reload()} data-testid="fleet-retry">{t('fleet.retry')}</button>
  </div>
{:else}
  <p class="muted loading">{t('common.loading')}</p>
{/if}
</Screen>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: var(--s3);
    align-items: start;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
    margin: 0;
  }
  .key {
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .key[data-level='severe'] {
    background: color-mix(in srgb, var(--bad) 22%, transparent);
    color: var(--bad-ink);
  }
  .key[data-level='warn'] {
    background: color-mix(in srgb, var(--warn) 24%, transparent);
    color: var(--warn-ink);
  }
  .grid.dense {
    grid-template-columns: repeat(auto-fill, minmax(440px, 1fr));
    gap: var(--s1) var(--s4);
  }
</style>
