<script lang="ts">
  // The Kafka Connect clusters of a cluster as Koncierge last read them (a reading of background every 30 s, never a reading of
  // Connect to draw the page): the connectors (filter by name, state, type and class, sort, pages), with their group, the lag of
  // their group and their failures of 7 days. A click on a line or a tile shows the summary of the connector in the column on the
  // right (`peek=`, with `connect=` when two Connect clusters share the name) and the list stays; the summary carries the link to the
  // sheet of the connector (`connect/<connect>/<name>`), which holds its tasks, configuration, history and offsets. A connector not in
  // the page of the list, or gone from Connect, is said so in the summary. The filters, the page and the connector are in the address.
  // What is done from here, by the operators of a cluster open to actions and with the usual preview: create a connector, and the
  // gestures in bulk on the connectors of the filter. Connect carries a change out a moment after it answers, so the connector is
  // read again every second until it is where the preview said, 15 seconds at most.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { connectFigures, silentClusters } from '../lib/connectSummary';
  import type { Etat, Niveau } from '../lib/frame.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import ToolsSlot from '../components/frame/ToolsSlot.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import ConnectorTile from '../components/connect/ConnectorTile.svelte';
  import ConnectWorkers from '../components/connect/ConnectWorkers.svelte';
  import ConnectBulk from '../components/connect/ConnectBulk.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import type { Groupe } from '../components/frame/FilterDrawer.svelte';
  import Info from '../components/Info.svelte';
  import ConnectFilters from '../components/connect/ConnectFilters.svelte';
  import WorkersPanel from '../components/connect/ConnectHealth.svelte';
  import ConnectorSide from '../components/connect/ConnectorSide.svelte';
  import ConnectorRejects from '../components/connect/ConnectorRejects.svelte';
  import ConnectorCreate from '../components/ConnectorCreate.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { closed } from '../lib/actions';
  import { api, type ActionPlan, type ConfigView, type ConnectHealth, type ConnectList, type ConnectSort, type Connector } from '../lib/api';
  import { failureBars, reasonOf, shortClass, SORTS, taskSegments, tone, TYPES } from '../lib/connect';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { dateTime, num, rate } from '../lib/format';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { keep } from '../lib/links';
  import CurveIcon from '../components/CurveIcon.svelte';

  let {
    cluster,
    base,
    at,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at?: number;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const LIMIT = 50;
  const FOLLOW_MS = 30_000;

  // --- the address -------------------------------------------------------------------------
  const q = $derived(router.query.get('q') ?? '');
  const only = $derived(router.query.get('state') ?? '');
  const within = $derived(router.query.get('in') ?? '');
  const kind = $derived(router.query.get('type') ?? '');
  const klass = $derived(router.query.get('class') ?? '');
  const sort = $derived((router.query.get('sort') ?? '') as ConnectSort | '');
  const offset = $derived(Math.max(0, router.num('offset') ?? 0));
  // v34 C5.30: the summary of a connector in the column on the right (`peek=<name>`, `connect=` when two Connect clusters share the name); its page is `connector=`.
  const chosen = $derived(router.query.get('peek') ?? '');
  /** The view of the connector chosen: now (its tasks, its configuration) or its history. */
  const view = $derived(router.query.get('view') === 'history' ? 'history' : 'now');
  // The views of the list: the tiles (`as` absent or unknown) and the table (`as=table`). The boxes ticked for a batch are the page's own (`bulkRemoved`): changing the view does not reset them.
  const asView = $derived(router.query.get('as'));
  const workersView = $derived(asView === 'workers');
  const tiles = $derived(asView !== 'table' && asView !== 'workers');
  const listViews = [
    { id: 'tiles', titre: t('connect.as.tiles'), picto: 'overview' as const, testid: 'connect-view-tiles' },
    { id: 'workers', titre: t('connect.as.workers'), picto: 'broker' as const, testid: 'connect-view-workers' },
    { id: 'table', titre: t('connect.as.table'), picto: 'configuration' as const, testid: 'connect-view-table' }
  ];

  // The cluster declares Connect, as the list of the clusters says; until it is there, nothing is asked.
  const ready = $derived(clusters.loaded);
  const declared = $derived(!!clusters.byId(cluster)?.connect);
  const on = $derived(ready && declared);

  // --- the connectors ----------------------------------------------------------------------
  const poll = new Poll();
  let list = $state.raw<ConnectList | null>(null);
  /** The Connect cluster whose workers the panel shows, '' when closed: in the address, so the link of a problem opens it. */
  const workersOf = $derived(router.query.get('health') ?? '');
  let readAt = $state(0);
  const chosenConnect = $derived(router.query.get('connect') || list?.items.find((i) => i.name === chosen)?.connect || '');

  // Another cluster: the connectors of the last one go, and the panel of its workers closes.
  let lastCluster = untrack(() => cluster);
  $effect(() => {
    void cluster;
    untrack(() => {
      list = null;
      if (cluster !== lastCluster) {
        lastCluster = cluster;
        if (workersOf) router.set({ health: null });
      }
    });
  });
  $effect(() => {
    const where = { cluster, q, only, within, kind, klass, sort, offset, on };
    if (!where.on) return;
    untrack(() =>
      poll.start(async (signal) => {
        const l = await api.connect(where.cluster, { q: where.q, state: where.only, connect: where.within, type: where.kind, class: where.klass, sort: where.sort || undefined, limit: LIMIT, offset: where.offset }, signal);
        if (signal.aborted) return;
        list = l;
        readAt = Date.now();
      }, true, FOLLOW_MS),
    );
    return () => poll.stop();
  });

  // --- the connector chosen ----------------------------------------------------------------
  const detailPoll = new Poll();
  let detail = $state.raw<Connector | null>(null);

  $effect(() => {
    const [c, cn, name] = [cluster, chosenConnect, chosen];
    // Another connector: what was open for the last one, and its follow-up, go.
    untrack(() => {
      detail = null;
    });
    if (!on || !cn || !name) return;
    untrack(() =>
      detailPoll.start(async (signal) => {
        const d = await api.connector(c, cn, name, signal);
        if (!signal.aborted) detail = d;
      }, true, FOLLOW_MS),
    );
    return () => detailPoll.stop();
  });
  const win = $derived(router.query.get('win'));
  // What is on screen is the connector asked for, never the one before it.
  const here = $derived(detail && detail.connect === chosenConnect && detail.name === chosen ? detail : null);

  // --- what is done from here --------------------------------------------------------------
  // Pause, resume and restart are for the operators of a cluster open to actions, at the present.
  const shut = $derived(closed(cluster, at));
  // --- the selection of a gesture in bulk: the filter of the list, on one Connect cluster ---------------------------------
  /** The Connect cluster that the gesture is on: the one chosen above the list, or the only one there is. */
  const bulkScope = $derived(within || (list && list.clusters.length === 1 ? list.clusters[0].name : ''));
  const bulkOn = $derived(shut === null && !!list && !list.reading && !!bulkScope);
  let bulkNames = $state<string[]>([]);
  let bulkRemoved = $state<string[]>([]);
  let bulkKey = $state('');
  const bulkFilters = $derived({ q, state: only, type: kind, class: klass, sort });
  const ticked = (name: string) => bulkNames.includes(name) && !bulkRemoved.includes(name);
  const tick = (name: string) => (bulkRemoved = bulkRemoved.includes(name) ? bulkRemoved.filter((n) => n !== name) : [...bulkRemoved, name]);
  /** The form of a new connector is open. */
  let creating = $state(false);
  // A new connector can be made on a Connect cluster that answers.
  const creatable = $derived((list?.clusters ?? []).filter((c) => c.reachable).map((c) => c.name));
  // The actions of the bar: the form of a new connector (under the guard of the form itself), then the export, in the bar's own slot.
  // The two ways to the gestures in bulk are links to the Table, under the guard of the bulk itself (`bulkOn`): they open no panel, tick nothing, write nothing.
  const toTable = (state?: string) => href(`${base}/connect`, { q, state: state ?? only, in: within, type: kind, class: klass, sort, as: 'table' });
  const failedCount = $derived(list?.counts.FAILED ?? 0);
  const items = $derived<ActionItem[]>([
    ...(shut === null && creatable.length
      ? [{ id: 'create', libelle: t('connect.create'), presse: creating, onclick: () => (creating = !creating), testid: 'connector-create' }]
      : []),
    ...(bulkOn && failedCount > 0 ? [{ id: 'restart-failed', libelle: tn('connect.bar.restartFailed', failedCount), primaire: true, href: toTable('FAILED'), testid: 'connect-restart-failed' }] : []),
    ...(bulkOn ? [{ id: 'bulk-open', libelle: t('connect.bar.bulk'), href: toTable(), testid: 'connect-bulk-open' }] : []),
  ]);
  /** A connector was made: it is the one chosen. */
  function made(plan?: ActionPlan) {
    const v = plan?.after as ConfigView | undefined;
    if (v) router.set({ connect: v.connect, connector: v.connector });
  }
  // --- choices -----------------------------------------------------------------------------
  const healths: ConnectHealth[] = ['FAILED', 'PAUSED', 'RUNNING', 'OTHER'];
  // The line « Filtrer »: state, Connect cluster, type and the class chosen are one choice each (the address keeps `state`, `in`, `type`, `class`);
  // the count of an option is in its title, the drawer having no counter.
  const groupes = $derived<Groupe[]>([
    { id: 'state', titre: t('connect.col.state'), options: healths.map((h) => ({ id: h, titre: list ? `${t(`connect.health.${h}` as Key)} · ${num(list.counts[h] ?? 0)}` : t(`connect.health.${h}` as Key) })) },
    ...((list?.clusters.length ?? 0) > 1 ? [{ id: 'in', titre: t('connect.in'), options: (list?.clusters ?? []).map((c) => ({ id: c.name, titre: c.name })) }] : []),
    { id: 'type', titre: t('connect.filter.type'), options: TYPES.map((x) => ({ id: x, titre: list ? `${t(`connect.type.${x}` as Key)} · ${num(list.types?.[x] ?? 0)}` : t(`connect.type.${x}` as Key) })) },
    ...(klass ? [{ id: 'class', titre: t('connect.filter.classChosen'), options: [{ id: klass, titre: shortClass(klass) }] }] : []),
  ]);
  const actifs = $derived([...(only ? [`state:${only}`] : []), ...(within ? [`in:${within}`] : []), ...(kind ? [`type:${kind}`] : []), ...(klass ? [`class:${klass}`] : [])]);
  const FILTER_TESTIDS = $derived<Record<string, string>>({
    ...Object.fromEntries(healths.map((h) => [`state:${h}`, `connect-state-${h}`])),
    ...Object.fromEntries((list?.clusters ?? []).map((c) => [`in:${c.name}`, `connect-in-${c.name}`])),
    ...Object.fromEntries(TYPES.map((x) => [`type:${x}`, `connect-type-${x}`])),
    [`class:${klass}`]: 'connect-class-chosen',
  });
  // A group of one choice keeps the option that was just added; the others are as they were.
  function pickFilter(next: string[]) {
    const added = next.filter((a) => !actifs.includes(a));
    const one = (g: string) => {
      const mine = next.filter((a) => a.startsWith(`${g}:`));
      return (added.find((a) => a.startsWith(`${g}:`)) ?? mine[0])?.slice(g.length + 1) || null;
    };
    router.set({ state: one('state'), in: one('in'), type: one('type'), class: one('class'), offset: null });
  }

  const sortChoices = $derived<Choice<string>[]>(SORTS.map((x) => ({ value: x, text: t(`connect.sort.${x}` as Key) })));

  // --- the state of the screen and the strip, from the list alone -------------------------------------------------------------
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list || list.reading) return undefined;
    // The state reads the whole cluster (the sum of the clusters), not the list that the filters left.
    const failed = list.clusters.reduce((n, c) => n + c.failed, 0);
    const down = silentClusters(list.clusters);
    const conseils: NonNullable<Etat['conseils']> = [];
    if (failed > 0)
      conseils.push({ texte: tn('connect.advice.failed', failed), texteTestid: 'connect-advice-failed', action: { texte: t('connect.advice.failedAction'), run: () => router.set({ state: 'FAILED', offset: null }) }, testid: 'connect-advice-failed-show' });
    for (const c of down)
      conseils.push({ texte: t('connect.advice.down', { name: c.name }), texteTestid: 'connect-advice-down', action: { texte: t('connect.advice.downLink'), run: () => router.set({ health: c.name }) }, testid: 'connect-advice-down-open' });
    if (!conseils.length) conseils.push({ texte: t('connect.advice.calm'), texteTestid: 'connect-advice-calm' });
    const niveau: Niveau = failed > 0 || down.length > 0 ? 'bad' : 'ok';
    const texte = failed > 0 ? tn('connect.etat.failed', failed) : down.length > 0 ? tn('connect.etat.down', down.length) : t('connect.etat.ok');
    return { niveau, texte, conseils };
  });
  /** The list at the filters it has, the state set (or left out), the offset dropped. */
  const withState = (state: string | undefined, extra: Record<string, string | undefined> = {}) =>
    href(`${base}/connect`, { q, state, in: within, type: kind, class: klass, sort, as: asView === 'table' || workersView ? 'table' : undefined, ...extra });
  const filtered = $derived(!!(q || only || within || kind || klass));
  /** The list with no filter: the view, the sort and the dates stay. */
  const clearHref = $derived(href(`${base}/connect`, { sort, as: router.query.get('as') ?? undefined, at: router.query.get('at') ?? undefined, win: router.query.get('win') ?? undefined }));
  const band = $derived.by<Indicateur[] | null>(() => {
    if (!list || list.reading) return null;
    const first = silentClusters(list.clusters)[0];
    return connectFigures(list).map((f): Indicateur => {
      const share = f.share === undefined ? t('connect.ind.noShare') : t('connect.ind.share', { p: f.share });
      const common = { id: f.id, valeur: num(f.value), niveau: f.niveau, testid: `connect-ind-${f.id}` };
      if (f.id === 'clusters')
        return { ...common, libelle: t('connect.ind.clusters'), detail: f.down ? tn('connect.ind.clustersDown', f.down) : t('connect.ind.clustersAll'), bulle: t('connect.ind.clustersTip'), picto: 'clusters', href: withState(only || undefined, { health: first?.name }) };
      if (f.id === 'total') return { ...common, libelle: t('connect.ind.total'), detail: share, bulle: t('connect.ind.totalTip'), picto: 'plug', href: withState(undefined) };
      const picto = { failed: 'caution', paused: 'hourglass', running: 'flow', other: 'note' }[f.id] as Indicateur['picto'];
      return { ...common, libelle: t(`connect.ind.${f.id}` as Key), detail: share, bulle: t('connect.ind.stateTip'), picto, href: withState(f.state) };
    });
  });

  // --- the list ----------------------------------------------------------------------------
  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(e: Event) {
    const v = (e.target as HTMLInputElement).value.trim();
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null, offset: null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  const total = $derived(list?.total ?? 0);

  // Every connector at the filters of the screen, as the API serves them (the tasks counted by state as JSON, the topics in one cell).
  function exportJob(format: Format, when: number) {
    const [name, state, connect, type, cls, order] = [q, only, within, kind, klass, sort];
    return listJob({
      cluster,
      view: 'connectors',
      at: when,
      filters: { q: name || undefined, state: state || undefined, in: connect || undefined, type: type || undefined, class: cls || undefined, sort: order || undefined },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => {
        const l = await api.connect(cluster, { q: name, state, connect, type, class: cls, sort: order || undefined, limit: EXPORT_PAGE, offset: from }, signal);
        return { items: l.items.map((c) => ({ ...c, topics: c.topics.join(' ') })), total: l.total };
      }),
    });
  }
  // v34 C5.27: a connector opens its own page; a click on a line of the list only shows its summary on the right (`peek=`), the list stays.
  const open = (connect: string, name: string) =>
    href(`${base}/connect/${enc(connect)}/${enc(name)}`, { view: view === 'history' ? 'history' : undefined, win: router.query.get('win') ?? undefined });
  const peekAt = (connect: string, name: string) =>
    keep(`${base}/connect`, { q, state: only, in: within, type: kind, class: klass, sort, as: asView ?? undefined, offset: offset ? String(offset) : undefined, peek: name, connect });
  // The sheet of a connector that is gone still has its history: the summary keeps the way there.
  const historyAt = (connect: string, name: string) => keep(`${base}/connect/${enc(connect)}/${enc(name)}`, { view: 'history' });
  const stateWord = (s: string) => tk(`connect.state.${s}`, {}, s);
</script>

{#snippet health()}
  {#key `${cluster}/${workersOf}`}
    <WorkersPanel {cluster} connect={workersOf} canAct={shut === null} link={(n) => open(workersOf, n)} onclose={() => router.set({ health: null })} />
  {/key}
{/snippet}

{#snippet side()}
  {#if here}
    <ConnectorSide {cluster} connector={here} {at} {win} />
  {:else if detailPoll.status === 'notfound' || (!chosenConnect && list)}
    <p class="muted" data-testid="connector-gone">{t('connect.gone')}</p>
    {#if chosenConnect}
      <a data-go class="act" href={historyAt(chosenConnect, chosen)} data-testid="connector-side-open">{t('connector.side.open')}</a>
    {/if}
  {:else if detailPoll.status === 'failed'}
    <p data-testid="connector-error"><strong>{t('common.error', { msg: detailPoll.message })}</strong></p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if !workersView}<ExportButton {cluster} view="connectors" title={t('export.title.list')} at={undefined} filters={{ q: q || undefined, state: only || undefined, in: within || undefined, type: kind || undefined, class: klass || undefined, sort: sort || undefined }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.connectors')} compact />{/if}
  </ActionBar>
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('connect.help')} actions={list && !list.reading && !(ready && !declared) ? bar : undefined} droite={!(ready && !declared) && list && !list.reading ? (chosen ? side : workersOf ? health : undefined) : undefined}>
{@render banners?.()}
<p class="muted small now" data-testid="connect-now">{list && !list.reading ? t('connect.now', { date: dateTime(readAt, true) }) : ''}</p>

{#if ready && !declared}
  <div class="state panel" data-testid="connect-none"><p class="muted">{t('connect.none')}</p></div>
{:else if poll.status === 'failed' && !list}
  <div class="state panel" data-testid="connect-error"><strong>{t('common.error', { msg: poll.message })}</strong></div>
{:else if !list}
  <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
{:else if list.reading}
  <div class="state panel" data-testid="connect-reading"><p class="muted loading">{t('connect.reading')}</p></div>
{:else}
  {#if poll.status === 'failed'}<div class="banner warn" data-testid="connect-stale">{t('common.error', { msg: poll.message })}</div>{/if}
  {#if band}<Indicators items={band} testid="connect-band" />{/if}
  <div class="clusters" data-testid="connect-clusters">
    {#each list.clusters as c (c.name)}
      <div class="cl" class:down={!c.reachable} data-testid="connect-cluster" data-name={c.name} data-reachable={c.reachable}>
        <div class="cl-head">
          <i class="dot {c.reachable ? 'ok' : 'warn'}"></i>
          <b class="mono cl-name" title={c.name}>{c.name}</b>
          {#if c.version}<span class="muted cl-ver">{t('connect.version', { v: c.version })}</span>{/if}
        </div>
        <div class="cl-count">
          <span class="muted">{c.reachable ? tn('connect.connectors', c.connectors) : t('connect.silent')}</span>
          {#if c.failed}<span class="bad-ink" data-testid="connect-cluster-failed">{t('connect.failedCount', { n: num(c.failed) })}</span>{/if}
        </div>
        <span class="cl-bar" class:mute={!c.reachable} aria-hidden="true" title={tn('connect.connectors', c.connectors)}>
          {#if c.connectors > 0}
            {#if c.failed}<i class="f" style:flex={c.failed}></i>{/if}
            <i class="o" style:flex={Math.max(c.connectors - c.failed, 0)}></i>
          {/if}
        </span>
        <button type="button" class="act" aria-pressed={workersOf === c.name} onclick={() => router.set({ health: workersOf === c.name ? null : c.name, peek: null, connect: null })} data-testid="connect-health-open">{t('connect.health.open')}</button>
        {#if !c.reachable}
          <span class="banner warn silent" data-testid="connect-cluster-error" data-reason={reasonOf(c)}>
            {c.reading ? t('connect.silentFirst', { name: c.name }) : t('connect.silentWhy', { name: c.name, why: t(`connect.reason.${reasonOf(c)}` as Key), when: c.at ? t('connect.silentAt', { date: dateTime(c.at, true) }) : t('connect.silentNever') })}
          </span>
        {/if}
      </div>
    {/each}
  </div>
  {#if shut === null && creatable.length}
    {#if creating}
      <ConnectorCreate {cluster} connects={creatable} connect={creatable.includes(within) ? within : creatable[0]} managed={(c) => list?.clusters.find((x) => x.name === c)?.managed} onclose={() => (creating = false)} ondone={(_, plan) => made(plan)} />
    {/if}
  {/if}

    <section class="connectors" aria-label={t('connect.col.connector')}>
      <div class="tools">
        <ToolsSlot inline off={workersView}>
          {#key cluster}
            <input type="search" placeholder={t('connect.search')} aria-label={t('connect.search')} value={q} oninput={search} data-testid="connect-filter" />
          {/key}
          <span class="sorted">
            <Blocks label={t('connect.sort')} choices={sortChoices} value={sort || 'health'} onchange={(v) => router.set({ sort: v === 'health' ? null : v, offset: null })} name="connect-sort" />
            <Info text={t('connect.sort.help')} />
          </span>
        </ToolsSlot>
        <ViewSwitch items={listViews} valeur={tiles ? 'tiles' : workersView ? 'workers' : 'table'} onchange={(v) => router.set({ as: v === 'table' || v === 'workers' ? v : null })} />
        <span class="spacer"></span>
        <ToolsSlot inline off={workersView}><span class="pager">
          <span class="muted range" data-testid="connect-range">{total ? t('org.range', { from: num(offset + 1), to: num(Math.min(offset + LIMIT, total)), total: num(total) }) : t('org.none')}</span>
          <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - LIMIT) || null })} aria-label={t('org.prev')} data-testid="connect-prev">‹</button>
          <button disabled={offset + LIMIT >= total} onclick={() => router.set({ offset: offset + LIMIT })} aria-label={t('org.next')} data-testid="connect-next">›</button>
        </span></ToolsSlot>
      </div>
      <ToolsSlot off={workersView}>
        <FilterLine {groupes} {actifs} onchange={pickFilter} testids={FILTER_TESTIDS}>
          <ConnectFilters {list} {klass} onchange={(v) => router.set({ ...v, offset: null })} />
        </FilterLine>
      </ToolsSlot>
      {#if list}
        <!-- The pick line and the bulk panel stand above the table, in the room of the tools: the panel is seen at once, and the block starts at the same y in every view (a ghost elsewhere). -->
        <ToolsSlot off={tiles || workersView}>
          {#if !bulkOn && shut === null && list.clusters.length > 1}<p class="muted small" data-testid="bulk-pick">{t('connect.bulk.pick')}</p>{/if}
          {#if bulkOn}
            <ConnectBulk {cluster} scope={bulkScope} filters={bulkFilters} bind:removed={bulkRemoved} bind:removedKey={bulkKey} bind:names={bulkNames} managed={list.clusters.find((c) => c.name === bulkScope)?.managed} stoppable={list.clusters.find((c) => c.name === bulkScope)?.version_gates?.stop !== false} version={list.clusters.find((c) => c.name === bulkScope)?.version} />
          {/if}
        </ToolsSlot>
      {/if}
      {#if workersView}
        <ConnectWorkers {cluster} connects={list.clusters.map((c) => c.name)} href={peekAt} />
      {:else if tiles}
        <div class="tiles" data-testid="connect-tiles">
          {#each list.items as it (it.connect + '/' + it.name)}
            <ConnectorTile item={it} href={peekAt(it.connect, it.name)} stateText={stateWord(it.state)} word={stateWord} chosen={it.connect === chosenConnect && it.name === chosen} />
          {/each}
          {#if list.items.length === 0}
            <p class="muted none" data-testid="connect-empty">{filtered ? t('connect.empty') : t('connect.emptyCluster')}{#if filtered} <a href={clearHref} data-testid="connect-empty-clear">{t('connect.emptyClear')}</a>{/if}</p>
          {/if}
        </div>
        {#if !chosen && !workersOf}<p class="muted small" data-testid="connector-pick">{t('connect.pick')}</p>{/if}
      {:else}
        <table class="data dense" data-testid="connect-table">
          <thead>
            <tr>
              {#if bulkOn}<th></th>{/if}
              <th>{t('connect.col.connector')}</th><th>{t('connect.col.type')}</th><th>{t('connect.col.state')}</th><th>{t('connect.col.tasks')}</th>
              <th>{t('connect.col.group')}</th><th class="num">{t('connect.col.lag')}</th><th>{t('connect.col.failures')}</th>
            </tr>
          </thead>
          <tbody>
            {#each list.items as it (it.connect + '/' + it.name)}
              <tr data-testid="connector-row" data-connector={it.name} data-connect={it.connect} data-health={it.health} class:chosen={it.connect === chosenConnect && it.name === chosen}>
                {#if bulkOn}
                  <td class="box"><input type="checkbox" checked={ticked(it.name)} disabled={!bulkNames.includes(it.name)} onchange={() => tick(it.name)} aria-label={t('connect.bulk.box', { name: it.name })} data-testid="connector-box" /></td>
                {/if}
                <td class="name">
                  <a class="mono" href={peekAt(it.connect, it.name)} aria-current={it.connect === chosenConnect && it.name === chosen ? 'true' : undefined} data-testid="connector-open">{it.name}</a>
                  <span class="muted small cls" title={it.class}>{it.connect} · {shortClass(it.class)}</span>
                  <ConnectorRejects dlq={it.dlq} href={open(it.connect, it.name)} />
                </td>
                <td><span class="badge" data-testid="connector-type" data-type={it.type}>{t(`connect.type.${it.type}` as Key)}</span></td>
                <td><span class="pill {tone(it.state)}" data-testid="connector-state" data-state={it.state}><i></i>{stateWord(it.state)}</span></td>
                <td data-testid="connector-tasks">
                  {#if Object.keys(it.task_states).length}
                    <span class="tsb" aria-hidden="true">
                      {#each taskSegments(it.task_states) as seg (seg.state)}<i class="seg {tone(seg.state)}" style="width:{seg.pct}%"></i>{/each}
                    </span>
                  {/if}
                  {#each Object.entries(it.task_states).sort() as [s, n] (s)}
                    <span class="task {tone(s)}" data-state={s}>{num(n)} {stateWord(s)}</span>
                  {:else}
                    <span class="muted">{t('connect.noTasks')}</span>
                  {/each}
                </td>
                <td class="grp" data-testid="connector-group-cell">
                  {#if it.group}
                    <a class="mono" href={keep(`${base}/g/${enc(it.group)}`)} title={it.group} data-testid="connector-group-link"><CurveIcon name="people" size={14} testid="connector-group-icon" /> {it.group}<span class="go" aria-hidden="true">↗</span></a>
                  {:else}<span class="muted">–</span>{/if}
                </td>
                <td class="num" data-testid="connector-lag" data-lag={it.lag ?? ''}>{#if it.lag !== undefined}{num(it.lag)}{:else}<span class="muted">–</span>{/if}</td>
                <td data-testid="connector-failures" data-n={it.failures_7d}>
                  {#if it.failures_7d > 0}
                    <span class="fbar" title={tn('connect.failures.title', it.failures_7d)}>
                      {#each Array.from({ length: failureBars(it.failures_7d) }) as _, i (i)}<i></i>{/each}<b>{num(it.failures_7d)}</b>
                    </span>
                  {:else}<span class="muted">0</span>{/if}
                </td>
              </tr>
            {:else}
              <tr><td colspan={bulkOn ? 8 : 7} class="muted none" data-testid="connect-empty">{filtered ? t('connect.empty') : t('connect.emptyCluster')}{#if filtered} <a href={clearHref} data-testid="connect-empty-clear">{t('connect.emptyClear')}</a>{/if}</td></tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </section>
{/if}
</Screen>

<style>
  .now {
    margin: 0 0 var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .clusters {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin-bottom: var(--s2);
    font-size: var(--t1);
  }
  .cl {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    flex: 1 1 16rem;
    max-width: 24rem;
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface, transparent);
  }
  .cl.down {
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
  }
  .cl-head,
  .cl-count {
    display: flex;
    align-items: baseline;
    gap: var(--s1);
    min-width: 0;
  }
  .cl-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cl-ver {
    flex: none;
  }
  .cl-bar {
    display: flex;
    height: 0.4rem;
    border-radius: var(--r1);
    overflow: hidden;
    background: var(--border);
  }
  .cl-bar .o {
    background: var(--ok);
  }
  .cl-bar .f {
    background: var(--bad);
  }
  .cl-bar.mute .o,
  .cl-bar.mute .f {
    background: var(--role-follower);
  }
  .cl .act {
    align-self: flex-start;
  }
  .silent {
    margin: 0;
    padding: 0 var(--s2);
  }
  .dot {
    display: inline-block;
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--role-follower);
  }
  .dot.ok {
    background: var(--ok);
  }
  .dot.warn {
    background: var(--warn);
  }
  .bad-ink {
    color: var(--bad-ink);
    font-weight: 500;
  }
  .connectors {
    min-width: 0;
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
    gap: var(--s3);
  }
  .tiles .none {
    grid-column: 1 / -1;
  }
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  .tools input {
    min-width: 12rem;
    flex: 1;
  }
  .tools button {
    padding: 0 var(--s2);
  }
  .pager {
    display: inline-flex;
    gap: var(--s2);
    white-space: nowrap;
  }
  .range {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .sorted {
    display: flex;
    align-items: flex-end;
    gap: var(--s1);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .dense :global(td.name) {
    word-break: break-all;
  }
  .box {
    width: 1.4rem;
    padding-right: 0;
  }
  .cls {
    display: block;
    overflow-wrap: anywhere;
  }
  tr.chosen {
    background: var(--tint);
  }
  tr.chosen a {
    font-weight: 600;
  }
  .none {
    padding: var(--s2);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 500;
    background: var(--layer);
    border: 1px solid var(--border);
    white-space: nowrap;
  }
  .pill i {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--role-follower);
  }
  .pill.ok i {
    background: var(--ok);
  }
  .pill.warn i {
    background: var(--warn);
  }
  .pill.idle i {
    background: var(--series-4);
  }
  .pill.bad i {
    background: var(--bad);
  }
  .tsb {
    display: inline-flex;
    gap: 0;
    width: 56px;
    height: 10px;
    margin-right: var(--s1);
    vertical-align: middle;
  }
  .tsb .seg {
    display: block;
    height: 10px;
    min-width: 3px;
    border-radius: var(--r1);
    background: var(--role-follower);
  }
  .tsb .seg.ok {
    background: var(--ok);
  }
  .tsb .seg.bad {
    background: var(--bad);
  }
  .tsb .seg.warn {
    background: var(--warn);
  }
  .tsb .seg.idle {
    background: var(--series-4);
  }
  .grp a {
    display: inline-block;
    max-width: 11rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
  .go {
    margin-left: var(--s1);
    color: var(--accent);
    font-weight: 600;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .fbar {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .fbar i {
    display: inline-block;
    width: 4px;
    height: 10px;
    border-radius: 0;
    background: var(--bad);
    opacity: 0.8;
  }
  .fbar b {
    margin-left: var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--bad-ink);
  }
  .task {
    display: inline-block;
    margin-right: var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .task.bad {
    color: var(--bad-ink);
    font-weight: 500;
  }
</style>
