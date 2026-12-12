<script lang="ts">
  // The versions of the brokers: the cluster now (the map), then its history by machine, answered from the collection and the base by the route `versions`.
  // The screen writes nothing. What it says of itself (a mix, an old reading, a cluster that does not answer) is the state of the screen and its advice.
  import { untrack, type Snippet } from 'svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import ClusterFeatures from '../components/ClusterFeatures.svelte';
  import FeatureLevels from '../components/physique/FeatureLevels.svelte';
  import VersionSheet from '../components/physique/VersionSheet.svelte';
  import VersionsTable from '../components/physique/VersionsTable.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import VersionsMap from '../components/versions/VersionsMap.svelte';
  import VersionsTimeline from '../components/versions/VersionsTimeline.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import { api, type ClusterFeature, type Versions } from '../lib/api';
  import { duration, num, timeOfDay } from '../lib/format';
  import { t, tnk, type Key } from '../lib/i18n';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { versionFigures, versionRows, versionsFacts } from '../lib/physique/versions';
  import { versionsState } from '../lib/physique/state';
  import { tally } from '../lib/versionsPure';
  import { router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';

  let {
    cluster,
    base,
    at,
    keep,
    screenId,
    fil,
    banners,
  }: {
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
    cluster: string;
    base: string;
    at?: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
  } = $props();

  const win = $derived(router.query.get('win'));
  const poll = new Poll();
  let read = $state.raw<{ cluster: string; v: Versions; now: number; away?: number } | null>(null);
  $effect(() => {
    const [c, d, w] = [cluster, at, win];
    untrack(() =>
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const v = await api.versions(c, to - windowMs(w), d === undefined ? 0 : to, signal);
        // The leaders put away are read at the present date only (as on the operations); a state not judged is not a figure.
        const a = d === undefined ? await api.leadershipAway(c, signal).catch(() => undefined) : undefined;
        if (!signal.aborted) read = { cluster: c, v, now: to, ...(a && !a.unknown ? { away: a.away_leaders } : {}) };
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });
  // The finalized features: once a minute, once at a date in the past (`null`: not read; undefined: not answered yet).
  let features = $state.raw<{ cluster: string; at: number | undefined; list: ClusterFeature[] | null } | null>(null);
  const featurePoll = new Poll();
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() =>
      featurePoll.start(async (signal) => {
        const f = await api.features(c, d, signal).catch(() => null);
        if (!signal.aborted) features = { cluster: c, at: d, list: f ? f.features : null };
      }, d === undefined, 60_000),
    );
    return () => featurePoll.stop();
  });
  const featureList = $derived(features && features.cluster === cluster && features.at === at ? features.list : undefined);
  const featuresAsTable = $derived(router.query.get('features') === 'table');
  const featureViews = $derived([
    { id: 'levels', titre: t('phys.features.view.levels'), picto: 'gauge' as const, testid: 'features-view-levels' },
    { id: 'table', titre: t('phys.features.view.table'), picto: 'configuration' as const, testid: 'features-view-table' },
  ]);
  const pickFeatures = (id: string) => router.set({ features: id === 'table' ? 'table' : null });
  // The cluster that does not answer and has no reading: said, with the last contact the home screen shows, instead of waiting for ever.
  let lastContact = $state<number | undefined>(undefined);
  const unreadable = $derived(poll.status === 'waiting');
  $effect(() => {
    const c = cluster;
    if (!unreadable) return;
    const ctrl = new AbortController();
    api
      .fleet({ q: c }, ctrl.signal)
      .then((f) => {
        const x = f.items?.find((i) => i.id === c);
        if (!ctrl.signal.aborted) lastContact = x?.state === 'unreachable' ? x.last_contact : undefined;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const shown = $derived(read && read.cluster === cluster ? read : null);

  const fmt = { at: timeOfDay, age: duration };
  const etat = $derived(
    shown
      ? versionsState(versionsFacts(shown.v, shown.now, undefined, fmt), (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)))
      : unreadable
        ? versionsState(versionsFacts(null, Date.now(), lastContact, fmt), (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)))
        : undefined,
  );
  // The views of the block: the map first (no `view` in the address), then the history; the choice is written in the address.
  const view = $derived(router.query.get('view') === 'history' ? 'history' : router.query.get('view') === 'table' ? 'table' : 'map');
  const views = $derived([
    { id: 'map', titre: t('phys.versions.view.map'), picto: 'cluster' as const, testid: 'versions-view-map' },
    { id: 'history', titre: t('phys.versions.view.history'), picto: 'journal' as const, testid: 'versions-view-history' },
    { id: 'table', titre: t('phys.versions.view.table'), picto: 'configuration' as const, testid: 'versions-view-table' },
  ]);
  const pick = (id: string) => router.set({ view: id === 'map' ? null : id });
  const brokerHref = (b: number) => keep(`${base}/b/${b}`);

  // The broker open in the column: `b` in the address, so a link, a reload and the replay keep it. A second click on it, or the button, closes it.
  const openId = $derived.by(() => {
    const raw = router.query.get('b');
    return raw !== null && /^\d+$/.test(raw) ? Number(raw) : null;
  });
  const opened = $derived.by(() => {
    if (!shown || openId === null) return null;
    const broker = (shown.v.brokers ?? []).find((x) => x.broker === openId);
    const row = versionRows(shown.v, shown.now).find((x) => x.broker === openId);
    return broker && row ? { broker, row } : null;
  });
  const openSheet = (id: number) => router.set({ b: openId === id ? null : String(id) });
  const closeSheet = () => router.set({ b: null });

  // The band: five figures, each leading to where it is read; a figure that does not exist says so by a dash and a word, never a zero.
  const band = $derived.by<Indicateur[]>(() => {
    if (!shown) return [];
    const f = versionFigures(shown.v, shown.now);
    const none = t('phys.versions.fig.none');
    const tr = (id: string, extra: Partial<Indicateur>, label: string, href: string): Indicateur => ({ id, libelle: label, bulle: t(`phys.versions.fig.${id}.tip` as Key), href, testid: `versions-figure-${id}`, valeur: '—', ...extra });
    const older = f.older.reduce((n, x) => n + x.n, 0);
    return [
      tr('newest', { valeur: f.total ? `${num(f.onNewest)} / ${num(f.total)}` : '—', detail: f.total ? `${Math.round((100 * f.onNewest) / f.total)} %` : none }, f.newest ? t('phys.versions.fig.newest', { v: f.newest }) : t('phys.versions.fig.newest.none'), keep(base + '/versions', { view: 'table' })),
      tr('older', f.older.length ? { valeur: num(older), detail: f.older.map((x) => `${x.label} (${x.n})`).join(', '), niveau: 'warn' } : { detail: none }, f.older[0] ? t('phys.versions.fig.older', { v: f.older[0].label }) : t('phys.versions.fig.older.none'), keep(base + '/versions', { view: 'table' })),
      tr('since', f.mixedSince ? { valeur: (f.atLeast ? '≥ ' : '') + duration(Math.max(0, shown.now - f.mixedSince)), detail: timeOfDay(f.mixedSince), niveau: 'warn' } : { detail: none }, t('phys.versions.fig.since'), keep(base + '/alerts')),
      tr('next', f.next === null ? { detail: none } : { valeur: t('phys.versions.fig.next.broker', { id: f.next }) }, t('phys.versions.fig.next'), f.next === null ? keep(base + '/operations') : keep(`${base}/b/${f.next}`, { tab: 'restarts' })),
      tr('leaders', shown.away === undefined ? {} : { valeur: num(shown.away) }, t('phys.versions.fig.leaders'), keep(base + '/operations')),
    ];
  });

  // The bar: the declaration of an operation lives on the operations (the form and its reasons for being closed are there), here only the way to it.
  const barItems = $derived<ActionItem[]>([{ id: 'declare', libelle: t('operation.declare'), court: t('operation.declare.short'), primaire: true, href: keep(base + '/operations', { declare: '1', block: 'declared' }), testid: 'versions-declare', icone: 'plus' }]);
  const exportRows = (_as: Format, when: number) => snapshotJob({ cluster, view: 'versions', at: when, filters: {}, format: 'json', items: () => (shown ? versionRows(shown.v, shown.now) : []) });
</script>

{#snippet bar()}
  <ActionBar items={barItems}>
    {#if shown}
      <ExportButton compact {cluster} view="versions" title={t('phys.versions.export.title')} {at} filters={{}} formats={[{ id: 'json' }]} start={exportRows} />
    {/if}
  </ActionBar>
{/snippet}

{#snippet side()}
  {#if opened && shown}
    {#key opened.row.broker}
      <VersionSheet row={opened.row} broker={opened.broker} labels={tally(shown.v, shown.now).versions.map((x) => x.label)} from={shown.v.from} to={shown.v.to || shown.now} now={shown.now} {base} {keep} onclose={closeSheet} />
    {/key}
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} actions={bar} droite={opened ? side : undefined}>
  {@render banners?.()}
  {#if !shown}
    {#if poll.status === 'failed'}<div class="banner warn" data-testid="versions-failed">{t('versions.failed')}</div>{:else if !unreadable}<p class="muted loading">{t('common.loading')}</p>{/if}
  {:else}
    <Indicators items={band} testid="versions-indicators" />
    {#if view === 'map'}
    <section class="panel zone" data-testid="versions-block">
      <header><h2>{t('versions.map.title')}</h2><span class="spacer"></span><ViewSwitch items={views} valeur={view} onchange={pick} /></header>
      <VersionsMap versions={shown.v} now={shown.now} {brokerHref} onopen={openSheet} {openId} />
      <p class="small muted" data-testid="versions-read-at">{t('versions.readAt', { at: timeOfDay(shown.v.read_at || shown.now) })}</p>
      {#if poll.status === 'failed'}<p class="banner warn" data-testid="versions-refailed">{t('versions.refail', { at: timeOfDay(shown.now) })}</p>{/if}
    </section>
    {:else if view === 'table'}
      <section class="panel zone" data-testid="versions-block-table">
        <header><h2>{t('phys.versions.table.title')}</h2><span class="spacer"></span><ViewSwitch items={views} valeur={view} onchange={pick} /></header>
        <VersionsTable rows={versionRows(shown.v, shown.now)} now={shown.now} {brokerHref} onopen={openSheet} {openId} />
      </section>
    {:else if (shown.v.brokers ?? []).length}
      <section class="panel zone" data-testid="versions-history">
        <header><h2 use:tip={t('phys.versions.history.tip')}>{t('versions.timeline.title')}</h2><span class="spacer"></span><ViewSwitch items={views} valeur={view} onchange={pick} /></header>
        <VersionsTimeline versions={{ ...shown.v, to: shown.v.to || shown.now }} {brokerHref} />
      </section>
    {/if}
    {#if featureList !== undefined}
      <section class="panel zone" data-testid="versions-features">
        <header><span class="spacer"></span><ViewSwitch items={featureViews} valeur={featuresAsTable ? 'table' : 'levels'} onchange={pickFeatures} /></header>
        {#if featuresAsTable}<div data-testid="versions-features-table"><ClusterFeatures features={featureList} {at} /></div>{:else}<div data-testid="versions-features-levels"><FeatureLevels features={featureList} {at} /></div>{/if}
      </section>
    {/if}
  {/if}
</Screen>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    margin-bottom: var(--s3);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .spacer {
    flex: 1;
  }
  h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
</style>
