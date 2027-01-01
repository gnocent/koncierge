<script lang="ts">
  import { tick, untrack } from 'svelte';
  import type { Etat } from '../lib/frame.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Icon from '../components/Icon.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import NoClusterDoors from '../components/wizard/NoClusterDoors.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import { fleetView } from '../lib/fleetView.svelte';
  import { dateTime } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { issueTitle } from '../lib/issues';
  import { clusterLevel } from '../lib/level';
  import { screenPhoto } from '../lib/photoObjects';
  import { menuOuvert } from '../lib/menu';
  import { href, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { escapes } from '../lib/zoomOn';
  import { choose, readAddress, translate } from './fleet/address';
  import Board from './fleet/Board.svelte';
  import Detail from './fleet/Detail.svelte';
  import { figures } from './fleet/detail';
  import { exportRows } from './fleet/export';
  import Park from './fleet/Park.svelte';
  import { point, problems, type Words } from './fleet/says';
  import { lostFirst, topline } from './fleet/top';

  // The doors stay once shown: the end screen of an add (« Collecte lancée ») is theirs, and the cluster that shows in the list meanwhile must not replace it.
  let doorsOn = $state(false);
  $effect(() => {
    if (clusters.loaded && clusters.list.length === 0 && session.info?.super) doorsOn = true;
  });

  // Once, on arrival: an old address is rewritten, the filters come from it, the reading starts. What the reading touches is not this effect's to follow.
  $effect(() => {
    clusters.load();
    untrack(() => {
      const old = translate(router.query);
      if (old) router.set(old);
      fleetView.fromUrl(router.query);
      // The order of the screen is the sickest first; the table sorts on its own.
      fleetView.sort = 'sick';
      fleetView.start();
    });
    return () => fleetView.stop();
  });

  const address = $derived(readAddress(router.query));
  // What the server filters on follows the address: the back button of the browser changes it with no click.
  $effect(() => {
    const { env, q, span } = address;
    untrack(() => {
      if ((fleetView.env[0] ?? null) === env && fleetView.q === q && fleetView.span === span) return;
      fleetView.env = env ? [env] : [];
      fleetView.q = q;
      fleetView.span = span;
      fleetView.reload();
    });
  });

  /** The choice is taken back, and the keyboard goes on from the card of the cluster left. */
  const leave = async () => {
    const id = address.cluster;
    router.set({ cluster: null });
    await tick();
    if (id) document.querySelector<HTMLElement>(`[data-testid="fleet-card"] [data-row="${CSS.escape(id)}"]`)?.focus({ preventScroll: true });
  };
  // Escape takes the choice back, unless a field, a bubble, a menu or a dialog has it. The address keeps the choice: a link sent opens the same cluster.
  const onkeydown = (e: KeyboardEvent) => {
    if (!escapes(e) || menuOuvert() || !address.cluster) return;
    e.preventDefault();
    void leave();
  };

  /** Back to every cluster: the filters at their defaults. */
  const clear = () => router.set({ env: null, q: null });

  const words: Words = {
    t: (key, vars) => t(key as Key, vars),
    tn: (key, n, vars) => tn(key as Parameters<typeof tn>[0], n, vars),
    title: (line) => issueTitle(line),
  };

  const items = $derived(fleetView.fleet ? lostFirst(fleetView.fleet.items) : null);
  const chosen = $derived(choose(address.cluster, items?.map((c) => c.id) ?? []));
  const opened = $derived(items?.find((c) => c.id === chosen) ?? null);
  const head = $derived(topline(items ?? [], (id) => fleetView.blocks[id]?.topology, words, (id) => fleetView.blocks[id]?.lines));

  // The gestures of the foot: the photo and the note are on the cluster chosen, the file holds the clusters shown.
  let noteHost = $state<HTMLElement>();
  // The photo is dated by the reading, never by the moment of the click; none when no reading is known.
  const readAt = $derived(opened && opened.state !== 'never' ? (opened.last_contact ?? opened.summary_at ?? opened.memo_at) : undefined);
  function photo() {
    const c = opened!;
    const body = fleetView.blocks[c.id];
    const said = problems(body?.lines ?? []).map((l) => ({ valeur: '·', libelle: point(l, words).text }));
    const own = figures(c, body?.summary ?? c.summary, { now: Date.now(), writable: true, info: 0 }, words).map((f) => ({ valeur: f.value, libelle: f.label }));
    return screenPhoto(c.id, '', c.name, readAt!, { nom: c.name, texte: t(`park.row.level.${clusterLevel(c).niveau}` as Key) }, [...said, ...own]);
  }
  const exportJob = (format: Format, when: number) =>
    snapshotJob({ cluster: 'all', view: 'clusters', at: when, filters: { env: address.env, q: address.q }, format: format === 'json' ? 'json' : 'csv', items: () => exportRows(items ?? [], fleetView.blocks) });

  // The list of clusters cannot be read: the screen says so and nothing else, no figures, no views, no filters.
  const listFailed = $derived(!!clusters.error && !clusters.loaded);

  // Mute until the first answer and while the reading fails: nothing is said of clusters that are not read.
  const etat = $derived.by<Etat>(() => {
    const mute = (key: Key, short: Key): Etat => ({ niveau: 'mute', texte: t(key), court: t(short) });
    if (clusters.error && !clusters.loaded) return mute('clusters.failed', 'fleet.state.failing.short');
    if (!fleetView.fleet || !clusters.loaded) return mute('fleet.state.loading', 'fleet.state.loading.short');
    if (clusters.list.length === 0) return mute('fleet.state.empty', 'fleet.state.empty.short');
    if (fleetView.error) return mute('fleet.state.failing', 'fleet.state.failing.short');
    if (!head.etat) return mute('fleet.state.loading', 'fleet.state.loading.short');
    return { ...head.etat, court: head.etat.texte };
  });
</script>

<svelte:window {onkeydown} />

{#snippet foot()}
  {#if opened}
    {#if readAt}<PhotoButton {photo} title={opened.name} object={{ cluster: opened.id, name: opened.name }} testid="fleet-photo" />{/if}
    {#key opened.id}<ObjectActs cluster={opened.id} object={{ kind: 'cluster', name: opened.name }} host={noteHost} />{/key}
  {/if}
  <ExportButton cluster="all" view="clusters" title={t('export.title.list')} at={undefined} filters={{ env: address.env ?? undefined, q: address.q || undefined }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.list')} />
{/snippet}

{#snippet park()}
  {#if opened}
    <Detail c={opened} body={fleetView.blocks[opened.id]} {words} onleave={() => void leave()} />
  {:else if fleetView.fleet && items}
    <Park {items} blocks={fleetView.blocks} actions={fleetView.fleet.actions} {words} />
  {/if}
{/snippet}

<Screen id="parc" {etat} aide={t('fleet.help')} pied={items?.length && !doorsOn && !listFailed ? foot : undefined} droite={listFailed ? undefined : park} tient conseilsEnTete={false} droiteSansTitre>
{#snippet titre()}<h1><Icon name="home" size={20} /> {t('home.title')}</h1>{/snippet}
{#snippet actions()}
  {#if session.info?.super}
    <a class="declare" href={href('/settings', { section: 'clusters' })} data-testid="fleet-declare-bar">{t('fleet.declare.bar')}</a>
  {/if}
{/snippet}
{#if listFailed}
  <div class="banner warn" role="alert" data-testid="cluster-list-failed">{t('clusters.failed')} <button onclick={() => { void clusters.load(); void fleetView.reload(); }} data-testid="cluster-list-retry">{t('fleet.retry')}</button></div>
{:else}
{#if clusters.error}<div class="banner warn">{t('common.error', { msg: clusters.error })}</div>{/if}
{#if !clusters.loaded}
  <p class="muted loading">{t('common.loading')}</p>
{:else if clusters.list.length === 0 || doorsOn}
  {#if session.info?.super}
    <NoClusterDoors />
  {:else}
  <div class="none" data-testid="fleet-none">
    <p class="muted" data-testid="fleet-none-reader">{t('fleet.none.reader')}</p>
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
  <!-- Over the board: the last block of the screen is the one that takes the height left and scrolls. -->
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  <Board {items} {head} {address} {chosen} {words} onclear={clear} />
{:else if fleetView.error}
  <div class="banner warn" data-testid="fleet-error" role="alert">
    {t('fleet.error.first', { msg: fleetView.error })}
    <button onclick={() => fleetView.reload()} data-testid="fleet-retry">{t('fleet.retry')}</button>
  </div>
{:else}
  <p class="muted loading">{t('common.loading')}</p>
{/if}
{/if}
</Screen>

<style>
  /* The note form scrolls in itself: the board under it keeps a readable height. */
  .note-host {
    max-height: 45vh;
    overflow: auto;
  }
  .note-host:empty {
    display: none;
  }
  .declare {
    align-self: center;
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    font-weight: 600;
    text-decoration: none;
    white-space: nowrap;
  }
</style>

