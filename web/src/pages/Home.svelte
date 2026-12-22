<script lang="ts">
  import { untrack } from 'svelte';
  import type { FleetAction, FleetSpan, Issue } from '../lib/api';
  import type { Etat } from '../lib/frame.svelte';
  import Icon from '../components/Icon.svelte';
  import NoClusterDoors from '../components/wizard/NoClusterDoors.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import FleetBlock from '../components/fleet/FleetBlock.svelte';
  import FleetRow from '../components/fleet/FleetRow.svelte';
  import FleetTable from '../components/fleet/FleetTable.svelte';
  import FleetDetail from '../components/fleet/FleetDetail.svelte';
  import NextActions from '../components/fleet/NextActions.svelte';
  import SummaryBand from '../components/fleet/SummaryBand.svelte';
  import SynthesisBar from '../components/fleet/SynthesisBar.svelte';
  import ControlTile from '../components/fleet/ControlTile.svelte';
  import TopologyTile from '../components/fleet/TopologyTile.svelte';
  import HorizonPanel from '../components/fleet/HorizonPanel.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import type { FleetViewName } from '../lib/fleetAddress';
  import { fleetView } from '../lib/fleetView.svelte';
  import { dateTime } from '../lib/format';
  import { lostCount } from '../lib/fleetSummary';
  import { fleetViewOf, openedOf, spanOf } from '../lib/fleetAddress';
  import { t, tn, type Key } from '../lib/i18n';
  import { issueTitle } from '../lib/issues';
  import { lineTarget } from '../lib/fleet';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  // The doors stay once shown: the end screen of an add (« Collecte lancée ») is theirs, and the cluster that shows in the list meanwhile must not replace it.
  let doorsOn = $state(false);
  $effect(() => {
    if (clusters.loaded && clusters.list.length === 0 && session.info?.super) doorsOn = true;
  });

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

  // The view and the span follow the address too: the back button of the browser changes them with no click.
  $effect(() => {
    const view = fleetViewOf(router.query);
    const span = spanOf(router.query);
    untrack(() => {
      if (view !== fleetView.view) fleetView.view = view;
      if (span !== fleetView.span) {
        fleetView.span = span;
        fleetView.reload();
      }
    });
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
  // The one place that decides the component of a view (table is drawn on its own). The tiles of the three views take `item` and
  // `block`; the former blocks and the rows take `c` and `body`.
  const cardOf = {
    controle: ControlTile,
    topologie: TopologyTile,
    full: FleetBlock,
    dense: FleetRow,
  } as const;
  /** The rows of the grid that a tile spans (its sections sit on them, by subgrid); 0: a tile that is a flex column of its own. */
  const SUBROWS = { controle: 8, topologie: 0, full: 0, dense: 0 } as const;
  const tiled = (v: FleetViewName): v is 'controle' | 'topologie' => v === 'controle' || v === 'topologie';
  // The right column: its panel by view; the detail of an open cluster takes the place of the panel of the three new views.
  const panelItems = $derived(fleetView.fleet?.actions.items ?? []);
  function setSpan(s: FleetSpan) {
    fleetView.span = s;
    router.set(fleetView.toUrl());
    fleetView.reload();
  }
  const items = $derived(fleetView.fleet?.items ?? null);
  const sum = $derived(fleetView.fleet?.fleet);
  // The cluster that the address opens, if the answer holds it (a filtered or unknown one opens nothing and stays in the address).
  // A fleet of one cluster opens it of itself, with nothing to close.
  const alone = $derived(items?.length === 1 && (fleetView.fleet?.environments ?? []).reduce((n, e) => n + e.clusters, 0) === 1);
  const opened = $derived(fleetView.opened ? (items?.find((c) => c.id === fleetView.opened) ?? null) : alone ? items![0] : null);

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
    const lost = lostCount(sum);
    const conseils = first ? advice(first) : undefined;
    if (sum.severe > 0 || lost > 0) {
      const high = `${sum.severe} ${tn('fleet.ind.severe', sum.severe)}`;
      return { niveau: 'bad', texte: t('fleet.state.bad', { high, lost: `${lost} ${tn('fleet.ind.unreachable', lost)}` }), court: t('fleet.state.bad.short'), conseils };
    }
    if (sum.warn > 0) return { niveau: 'warn', texte: t('fleet.state.warn', { warn: `${sum.warn} ${tn('fleet.ind.warn', sum.warn)}` }), court: t('fleet.state.warn.short'), conseils };
    return { niveau: 'ok', texte: t('fleet.state.ok'), court: t('fleet.state.ok.short'), conseils };
  });

  // The title pill says how many high points there are (« À traiter : 3 élevés »); the tiled views have their own column, which says what to do:
  // the advice of the foot would only repeat it.
  const etatScreen = $derived.by<Etat>(() => {
    if (!sum || etat.niveau !== 'bad') return tiled(fleetView.view) ? { ...etat, conseils: undefined } : etat;
    const lost = lostCount(sum);
    const what = [sum.severe > 0 ? `${sum.severe} ${tn('fleet.ind.severe', sum.severe)}` : '', lost > 0 ? `${lost} ${tn('fleet.ind.unreachable', lost)}` : ''].filter(Boolean).join(', ');
    return { ...etat, court: t('fleet.state.bad.n', { what }), conseils: tiled(fleetView.view) ? undefined : etat.conseils };
  });

  /** The bar says the environments by their names. */
  function envChanged(next: string[]) {
    fleetView.env = next;
    router.set(fleetView.toUrl());
    fleetView.reload();
  }
</script>

<Screen id="parc" etat={etatScreen} aide={t('fleet.help')} droiteSansTitre={tiled(fleetView.view) && !opened}>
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
  {#if tiled(fleetView.view) && opened}
    <!-- The detail stands in place of the panel. -->
  {:else if fleetView.view === 'controle' || fleetView.view === 'topologie'}
    {#if fleetView.fleet}<HorizonPanel actions={panelItems} total={fleetView.fleet.actions.total} items={items ?? []} />{/if}
  {:else}
    <NextActions />
  {/if}
{/snippet}
{#if clusters.error}<div class="banner warn">{t('common.error', { msg: clusters.error })}</div>{/if}
{#if !clusters.loaded}
  <p class="muted loading">{t('common.loading')}</p>
{:else if clusters.list.length === 0 || doorsOn}
  {#if session.info?.super}
    <NoClusterDoors />
  {:else}
  <div class="none" data-testid="fleet-none">
    {#if session.info?.role === 'operator'}
      <p>{t('fleet.none.admin')}</p>
      <a class="btn" href={href('/settings')} data-testid="fleet-declare">{t('fleet.none.declare')}</a>
    {:else}
      <p class="muted" data-testid="fleet-none-reader">{t('fleet.none.reader')}</p>
    {/if}
  </div>
  {/if}
{:else if items}
  {#if fleetView.error}
    <!-- The reading fails and the page keeps its last blocks: it says since when, never a page that stays as it was without a word. -->
    <div class="banner warn" data-testid="fleet-failing" role="alert">
      {t('fleet.error.since', { at: dateTime(fleetView.failingSince), msg: fleetView.error })}
      <button onclick={() => fleetView.reload()} data-testid="fleet-retry">{t('fleet.retry')}</button>
    </div>
  {/if}
  <!-- The same order in every view: the bar (views, order, environments, search), the summary, then the grid or the table. -->
  {#if fleetView.fleet}
    <SynthesisBar onenv={envChanged} />
    <div class="under-band"><SummaryBand fleet={fleetView.fleet} span={fleetView.span} onspan={setSpan} /></div>
  {/if}
  {#if items.length === 0}
    <p class="muted" data-testid="fleet-nomatch">{t('fleet.noMatch')} <button class="link" onclick={clear} data-testid="fleet-clear">{t('fleet.clear')}</button></p>
  {/if}
  {#if fleetView.view === 'table'}
    <FleetTable {items} bodies={fleetView.blocks} opened={fleetView.opened} onopen={(id) => router.set({ cluster: fleetView.opened === id ? null : id })} {watch} />
  {:else}
    {#if fleetView.view === 'topologie'}
      <p class="legend topo muted" data-testid="fleet-topo-legend">
        {t('fleet.topo.legend.lead')}
        <span><i class="sw" style="--c: var(--ok)"></i>{t('fleet.topo.legend.ok')}</span>
        <span><i class="sw" style="--c: var(--warn)"></i>{t('fleet.topo.legend.hot')}</span>
        <span><i class="sw" style="--c: var(--bad)"></i>{t('fleet.topo.legend.full')}</span>
        <span><i class="sw off" style="--c: var(--muted)"></i>{t('fleet.topo.legend.off')}</span>
        <span><i class="sw flow"></i>{t('fleet.topo.legend.flow')}</span>
      </p>
    {/if}
    <div class="grid {fleetView.view}" class:dense={fleetView.dense} data-testid="fleet-grid" data-density={fleetView.dense ? 'dense' : 'full'}>
      {#each items as c (c.id)}
        {@const view = fleetView.view as Exclude<FleetViewName, 'table'>}
        {@const rows = SUBROWS[view]}
        <div class="cell" class:sub={rows > 0} style:grid-row={rows ? `span ${rows}` : undefined} use:watch={c.id}>
          {#if view === 'controle'}<ControlTile item={c} block={fleetView.blocks[c.id]} />
          {:else if view === 'topologie'}<TopologyTile item={c} block={fleetView.blocks[c.id]} />
          {:else}{@const Card = cardOf[view] as typeof FleetBlock}<Card {c} body={fleetView.blocks[c.id]} />{/if}
        </div>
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
  /* No view touches the summary block above it: the same space for the tiles, the rows, the table and the legend of the topology,
     so that every view starts at the same height. */
  .under-band {
    margin-bottom: var(--s3);
  }
  /* The tiles with sections on shared rows: the rows are the tiles' (subgrid), the space between two lines of tiles is a margin. */
  .grid.controle {
    row-gap: 0;
    align-items: stretch;
  }
  .grid.controle {
    grid-template-columns: repeat(auto-fill, minmax(262px, 1fr));
  }
  .grid.topologie {
    grid-template-columns: repeat(auto-fill, minmax(520px, 1fr));
    align-items: stretch;
  }
  /* The tiles of a line are as high as the tallest, their footers on the same line. */
  .grid.topologie .cell {
    display: flex;
  }
  .grid.topologie .cell > :global(.tile) {
    flex: 1;
  }
  /* The column of the home is wider (about 400 px at 1600 px): its cards breathe. */
  :global([data-screen='parc'] .droite.large:not(.folded)) {
    width: clamp(320px, 25vw, 400px);
  }
  .legend.topo {
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  .sw {
    display: inline-block;
    width: var(--s3);
    height: var(--s3);
    border-radius: var(--r1);
    margin-right: var(--s1);
    vertical-align: -2px;
    border: 1.5px solid var(--c);
    background: color-mix(in srgb, var(--c) 22%, var(--surface));
  }
  .sw.off {
    border-style: dashed;
    background: repeating-linear-gradient(135deg, var(--muted) 0 1px, transparent 1px 4px);
  }
  .sw.flow {
    width: var(--s5);
    height: var(--s1);
    border: 0;
    background: linear-gradient(90deg, var(--accent), var(--accent-2));
  }
  .cell {
    min-width: 0;
  }
  .cell.sub {
    display: grid;
    grid-template-rows: subgrid;
    row-gap: 0;
    margin-bottom: var(--s3);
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
    /* Two blocks a row at most, whatever the width (4K too), one under about 1100 px of useful zone. */
    grid-template-columns: repeat(auto-fill, minmax(max(540px, calc(50% - var(--s4))), 1fr));
    gap: var(--s1) var(--s4);
  }
</style>
