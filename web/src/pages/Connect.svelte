<script lang="ts">
  // The connectors of a cluster as Koncierge last read them (a reading of background every 30 s, never a reading of Connect to draw the
  // page): which ones do not run, and why? The answer and three figures, then the drawing by connector or by worker, or the table, and in the
  // column what to do and the connector chosen (`peek=`, with `connect=` when two Connect clusters share the name) or the workers of a
  // Connect cluster (`health=`). The filters, the page and the choices are in the address. The gestures in bulk are made from the table,
  // `gesture=restart_failed` arriving with the failed connectors ticked; nothing is sent without the preview.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Card from '../components/frame/Card.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import type { Groupe } from '../components/frame/FilterDrawer.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import { shortHeight } from './connect/frame';
  import ConnectBulk from '../components/connect/ConnectBulk.svelte';
  import WorkersPanel from '../components/connect/ConnectHealth.svelte';
  import ConnectorAction from '../components/ConnectorAction.svelte';
  import ConnectorCreate from '../components/ConnectorCreate.svelte';
  import type { Balances } from '../lib/formKeeps';
  import ObjectActs from '../components/ObjectActs.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import { closed } from '../lib/actions';
  import { api, type ActionPlan, type ConfigView, type ConnectHealth, type ConnectHealthCluster, type ConnectList, type ConnectorItem, type ConnectSort } from '../lib/api';
  import { shortClass, SORTS, TYPES } from '../lib/connect';
  import { silentClusters } from '../lib/connectSummary';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { dateTime, num } from '../lib/format';
  import { span } from '../lib/groupSay';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { keep } from '../lib/links';
  import { connectPhoto } from '../lib/photoObjects';
  import { photoSay } from '../lib/photoSay';
  import Around from '../components/frame/Around.svelte';
  import { menuOuvert } from '../lib/menu';
  import { escapes, inVoid } from '../lib/zoomOn';
  import Detail from './connect/Detail.svelte';
  import Rows from './connect/Rows.svelte';
  import Table from './connect/Table.svelte';
  import Workers from './connect/Workers.svelte';
  import { rowKey } from './connect/say';
  import { lineFits } from '../lib/topFit';
  import { lateOf, topline } from './connect/top';
  import { silentLines } from './connect/workers';
  import type { Way } from '../lib/ways';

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

  const LIMIT = 200;
  const FOLLOW_MS = 30_000;

  // --- the address -------------------------------------------------------------------------
  const q = $derived(router.query.get('q') ?? '');
  const only = $derived(router.query.get('state') ?? '');
  const within = $derived(router.query.get('in') ?? '');
  const kind = $derived(router.query.get('type') ?? '');
  const klass = $derived(router.query.get('class') ?? '');
  const sort = $derived<ConnectSort | ''>((SORTS as readonly string[]).includes(router.query.get('sort') ?? '') ? (router.query.get('sort') as ConnectSort) : '');
  const offset = $derived(Math.max(0, router.num('offset') ?? 0));
  const chosen = $derived(router.query.get('peek') ?? '');
  const chosenConnectParam = $derived(router.query.get('connect') ?? '');
  const as = $derived(router.query.get('as') === 'table' ? 'table' : router.query.get('as') === 'workers' ? 'workers' : 'draw');
  /** The Connect cluster whose workers the panel shows, '' when closed: in the address, so the link of a problem opens it. */
  const workersOf = $derived(router.query.get('health') ?? '');
  const win = $derived(router.query.get('win'));
  const signal = $derived(router.query.get('gesture') === 'restart_failed');
  const filtered = $derived(!!(q || only || within || kind || klass));

  // The cluster declares Connect, as the list of the clusters says; until it is there, nothing is asked.
  const ready = $derived(clusters.loaded);
  const declared = $derived(!!clusters.byId(cluster)?.connect);
  const on = $derived(ready && declared);

  // --- the connectors ----------------------------------------------------------------------
  const poll = new Poll();
  let list = $state.raw<ConnectList | null>(null);
  let readAt = $state(0);
  /** A gesture was made: the list is read again at once. */
  let again = $state(0);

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
    const where = { cluster, q, only, within, kind, klass, sort, offset, on, again };
    if (!where.on) return;
    untrack(() =>
      poll.start(async (s) => {
        const l = await api.connect(where.cluster, { q: where.q, state: where.only, connect: where.within, type: where.kind, class: where.klass, sort: where.sort || undefined, week: 1, limit: LIMIT, offset: where.offset }, s);
        if (s.aborted) return;
        list = l;
        readAt = Date.now();
      }, true, FOLLOW_MS),
    );
    return () => poll.stop();
  });

  // --- the workers, asked only for their axis ------------------------------------------------
  const healthPoll = new Poll();
  let health = $state.raw<ConnectHealthCluster[] | null>(null);
  $effect(() => {
    const c = cluster;
    const want = on && as === 'workers';
    untrack(() => (health = null));
    if (!want) return;
    untrack(() =>
      healthPoll.start(async (s) => {
        const h = await api.connectHealth(c, s);
        if (!s.aborted) health = h.clusters;
      }, true, FOLLOW_MS),
    );
    return () => healthPoll.stop();
  });

  // --- the connector chosen ------------------------------------------------------------------
  // The one of the address, else the first failed one of the page, else its first.
  const listed = $derived(
    chosen
      ? list?.items.find((i) => i.name === chosen && (!chosenConnectParam || i.connect === chosenConnectParam))
      : (list?.items.find((i) => i.health === 'FAILED') ?? list?.items[0]),
  );
  // Named in the address and not in the page: looked for alone, to tell one that the filters leave out from one that is gone.
  const missing = $derived(!!chosen && !!list && !list.reading && !listed);
  const alonePoll = new Poll();
  let alone = $state.raw<ConnectorItem | null | undefined>(undefined);
  $effect(() => {
    const [c, cn, name, want] = [cluster, chosenConnectParam, chosen, missing];
    untrack(() => (alone = undefined));
    if (!want) return;
    untrack(() =>
      alonePoll.start(async (s) => {
        const l = await api.connect(c, { q: name, connect: cn || undefined, limit: LIMIT, offset: 0 }, s);
        if (!s.aborted) alone = l.items.find((i) => i.name === name) ?? null;
      }, true, FOLLOW_MS),
    );
    return () => alonePoll.stop();
  });
  const item = $derived(listed ?? alone ?? undefined);

  // --- what is done from here --------------------------------------------------------------
  const shut = $derived(closed(cluster, at));
  /** The Connect cluster that a gesture in bulk is on: the one chosen above the list, or the only one there is. */
  const bulkScope = $derived(within || (list && list.clusters.length === 1 ? list.clusters[0].name : ''));
  const bulkOn = $derived(shut === null && !!list && !list.reading && !!bulkScope);
  let bulkNames = $state<string[]>([]);
  let bulkRemoved = $state<string[]>([]);
  let bulkKey = $state('');
  let bulkResults = $state<Balances>({});
  const bulkFilters = $derived({ q, state: only, type: kind, class: klass, sort });
  const picks = $derived(
    bulkOn
      ? {
          keys: bulkNames.filter((n) => !bulkRemoved.includes(n)).map((name) => rowKey({ connect: bulkScope, name })),
          onchange: (keys: string[]) => (bulkRemoved = bulkNames.filter((name) => !keys.includes(rowKey({ connect: bulkScope, name })))),
        }
      : undefined,
  );
  // The signal of a gesture in bulk (the bar, a link from elsewhere): the address is completed to the table of the failed ones.
  $effect(() => {
    if (signal && (as !== 'table' || only !== 'FAILED')) untrack(() => router.set({ as: 'table', state: 'FAILED', offset: null }));
  });

  /** The form of a new connector is open. */
  let creating = $state(false);
  // The restart asked from the column, of the connector shown there: another choice closes its form.
  let restart = $state.raw<{ connect: string; name: string; task?: number } | null>(null);
  const restarting = $derived(restart && item && restart.connect === item.connect && restart.name === item.name ? restart : null);
  // A new connector can be made on a Connect cluster that answers.
  const creatable = $derived((list?.clusters ?? []).filter((c) => c.reachable).map((c) => c.name));
  const canCreate = $derived(shut === null && creatable.length > 0);
  const scopeFailed = $derived(list?.clusters.find((c) => c.name === bulkScope)?.failed ?? 0);
  // The ways to the gestures in bulk are links to the table: they open no panel and write nothing.
  const actions = $derived<ActionItem[]>([
    ...(canCreate ? [{ id: 'create', libelle: t('connect.create'), presse: creating, onclick: () => (creating = !creating), testid: 'connector-create' }] : []),
    ...(bulkOn && scopeFailed > 0
      ? [{ id: 'restart-failed', libelle: tn('connect.bar.restartFailed', scopeFailed), primaire: true, href: href(`${base}/connect`, { state: 'FAILED', in: within, as: 'table', gesture: 'restart_failed' }), testid: 'connect-restart-failed' }]
      : []),
    ...(bulkOn ? [{ id: 'bulk-open', libelle: t('connect.bar.bulk'), href: href(`${base}/connect`, { q, state: only, in: within, type: kind, class: klass, sort, as: 'table' }), testid: 'connect-bulk-open' }] : []),
  ]);
  /** A connector was made: it is the one chosen. */
  function made(plan?: ActionPlan) {
    const v = plan?.after as ConfigView | undefined;
    if (v) router.set({ connect: v.connect, connector: v.connector });
  }

  // --- the filters ---------------------------------------------------------------------------
  const healths: ConnectHealth[] = ['FAILED', 'PAUSED', 'RUNNING', 'OTHER'];
  const counted = (text: string, n: number | undefined) => (list ? `${text} · ${num(n ?? 0)}` : text);
  const groupes = $derived<Groupe[]>([
    { id: 'state', titre: t('connect.col.state'), options: healths.map((h) => ({ id: h, titre: counted(t(`connect.health.${h}` as Key), list?.counts[h]) })) },
    ...((list?.clusters.length ?? 0) > 1 ? [{ id: 'in', titre: t('connect.in'), options: (list?.clusters ?? []).map((c) => ({ id: c.name, titre: c.name })) }] : []),
    { id: 'type', titre: t('connect.filter.type'), options: TYPES.map((x) => ({ id: x, titre: counted(t(`connect.type.${x}` as Key), list?.types?.[x]) })) },
    {
      id: 'class',
      titre: list?.other_classes ? `${t('connect.filter.class')} · ${tn('clist.filter.otherClasses', list.other_classes)}` : t('connect.filter.class'),
      options: [
        ...(list?.classes ?? []).map((c) => ({ id: c.class, titre: counted(shortClass(c.class), c.n) })),
        ...(klass && !list?.classes?.some((c) => c.class === klass) ? [{ id: klass, titre: shortClass(klass) }] : []),
      ],
    },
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
    router.set({ state: one('state'), in: one('in'), type: one('type'), class: one('class'), offset: null, gesture: null });
  }
  let timer: ReturnType<typeof setTimeout> | undefined;
  // The text is the one typed (the address follows after a moment): the field is not rewritten under the hand.
  let text = $state('');
  $effect(() => {
    const v = q;
    untrack(() => {
      if (v !== text.trim()) text = v;
    });
  });
  function typed(v: string) {
    text = v;
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v.trim() || null, offset: null, gesture: null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));
  /** The list with no filter: the view, the sort and the dates stay. */
  const clearHref = $derived(href(`${base}/connect`, { sort, as: router.query.get('as') ?? undefined, at: router.query.get('at') ?? undefined, win: win ?? undefined }));

  // --- the figures, each a way to what explains it -------------------------------------------
  let innerWidth = $state(1440);
  let noteHost = $state<HTMLElement>();
  // The short words as soon as the long ones would be cut.
  let width = $state(0);
  /** The last reading of the page failed: what is shown is an old one. */
  const stale = $derived(poll.status === 'failed');
  const top = $derived.by(() => {
    if (!list || list.reading) return null;
    const of = (narrow: boolean) => topline({ totals: list!.totals, clusters: list!.clusters, now: (at ?? (stale ? Date.now() : readAt)) / 1000, past: at !== undefined, read: stale ? readAt / 1000 : undefined, narrow, words: { t, tn } });
    const long = of(false);
    return lineFits(long.verdict, long.items, width) ? long : of(true);
  });
  const firstHealth = $derived(silentClusters(list?.clusters ?? [])[0]?.name ?? list?.clusters[0]?.name);
  const toList = (extra: Record<string, string | undefined>) => keep(`${base}/connect`, extra);
  const HREF: Record<string, () => string> = {
    tasks: () => toList({ as: 'table', sort: 'failed_tasks' }),
    lag: () => toList({ as: 'table', sort: 'lag' }),
    workers: () => toList({ health: firstHealth, as: router.query.get('as') ?? undefined }),
  };
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: HREF[i.id]() })));

  /** What to do about the first failed connector, cut around its name, which the sentence writes in bold. */
  const NAME = '\u0001';
  const todo = $derived.by(() => {
    if (!list) return null;
    const c = list.items.find((i) => i.health === 'FAILED');
    // The one of the page, else the one the totals name: a filter or another page may leave every failed one out.
    const far = list.totals.failed;
    const name = c?.name ?? far?.name ?? '';
    const task = c ? c.tasks.find((k) => k.state === 'FAILED')?.id : far?.task;
    const cause = c ? c.cause_text : far?.cause_text;
    const text = !cause
      ? t(c ? 'clist.todo.nocause' : 'clist.todo.open', { name: NAME })
      : task === undefined ? t('clist.todo.cause', { name: NAME, cause }) : t('clist.todo.causeTask', { name: NAME, cause, task });
    const [before, after = ''] = text.split(NAME);
    return { before, name, after, connect: c?.connect ?? far?.connect };
  });
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list || !top) return undefined;
    const failed = list.totals.failed?.n ?? 0;
    const down = silentClusters(list.clusters);
    const conseils: NonNullable<Etat['conseils']> = [];
    // At a date, or from an old reading, nothing is to be done.
    const judged = at === undefined && !stale;
    const empty = list.totals.no_task ?? 0;
    const late = judged ? lateOf(list.totals) : null;
    if (judged) {
      const where = list.items.find((i) => i.health === 'FAILED')?.connect ?? list.totals.failed?.connect;
      if (failed && !down.some((c) => c.name === where)) conseils.push({ texte: '', suite: advised });
      for (const c of down)
        conseils.push({ texte: t('connect.advice.down', { name: c.name }), texteTestid: 'connect-advice-down', action: { texte: t('connect.advice.downLink'), run: () => router.set({ health: c.name }) }, testid: 'connect-advice-down-open' });
      const { unassigned, restarting } = list.totals;
      if (unassigned) conseils.push({ texte: tn('clist.todo.unassigned', unassigned) });
      if (restarting) conseils.push({ texte: tn('clist.todo.restarting', restarting) });
      if (empty) conseils.push({ texte: t('csheet.side.workers') });
      if (late) {
        // The sink that waits the most, by its name where this page holds it: the one whose failure is told above is not told twice.
        const age = list.totals.behind_ms ?? list.totals.worst?.behind_ms ?? 0;
        const last = list.items.find((i) => i.behind_ms === age);
        if (!last) conseils.push({ texte: t('clist.todo.late'), action: { texte: t('clist.todo.lateLink'), run: () => router.go(HREF.lag()) }, testid: 'connect-advice-late' });
        else if (last.name !== todo?.name || last.connect !== todo.connect) conseils.push({ texte: t('clist.todo.lateOne', { name: last.name, age: span(age / 1000) }), gras: [last.name], href: sheet(last.connect, last.name), testid: 'connect-advice-late' });
      }
      if (!conseils.length) {
        if (top.calm) conseils.push({ texte: t(list.totals.running === list.totals.connectors ? 'clist.todo.calm' : 'clist.todo.quiet'), texteTestid: 'connect-advice-calm' });
        else if (list.totals.lag_unread) conseils.push({ texte: tn('clist.todo.unread', list.totals.lag_unread) });
      }
    }
    return { ...top.pill, conseils, rien: stale ? t('csheet.side.stale') : undefined };
  });

  // --- the choice line -----------------------------------------------------------------------
  // The testids are written whole for the guard of the identifiers.
  const axes = $derived([
    { value: 'connector', text: t('clist.axis.connector'), tag: top?.axes.connector, testid: 'connect-view-tiles' },
    { value: 'workers', text: t('clist.axis.worker'), tag: top?.axes.worker, testid: 'connect-view-workers' },
  ]);
  const views = [
    { forme: 'drawing' as const, id: 'draw', testid: 'connect-view-draw' },
    { forme: 'table' as const, id: 'table', testid: 'connect-view-table' },
  ];
  const show = (v: string | null) => router.set({ as: v, gesture: null });

  // The field is at the head of the card of a long list, or of a filtered one.
  const filterable = $derived((list?.totals.connectors ?? 0) > 12 || filtered);
  const total = $derived(list?.total ?? 0);
  const none = $derived(!!list && !list.reading && list.totals.connectors === 0 && !filtered);

  // A second click on the connector chosen by the address opens its page, as « Ouvrir » of the column does.
  const opens = $derived(chosen && item ? rowKey(item) : null);
  const pick = (c: ConnectorItem) => (opens === rowKey(c) ? router.go(sheet(c.connect, c.name)) : router.set({ peek: c.name, connect: c.connect, health: null }));
  const sheet = (connect: string, name: string) => href(`${base}/connect/${enc(connect)}/${enc(name)}`, { win: win ?? undefined });
  // The sheet of a connector that is gone still has its history: the column keeps the way there.
  const historyAt = (connect: string, name: string) => keep(`${base}/connect/${enc(connect)}/${enc(name)}`, { view: 'history' });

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
  // The workers of each Connect cluster open in this column: they join the box of the connector chosen, which leads to the flow itself.
  const workerWays = $derived<Way[]>((list?.clusters ?? []).map((c) => ({ icon: 'broker' as const, name: t('clist.go.workers', { name: c.name }), onclick: () => router.set({ health: workersOf === c.name ? null : c.name }), pressed: workersOf === c.name, testid: 'connect-health-open' })));
  const boxed = $derived(!workersOf && !!item);
  const ways = $derived<Way[]>([...(item?.group ? [{ href: keep(`${base}/flow`, { group: item.group, view: 'physical' }), testid: 'connect-flow-physical', title: t('flow.viewHelp') }] : []), ...workerWays]);

  // Escape and a click in the empty of the drawing let go of the connector chosen.
  const unpick = () => router.set({ peek: null, connect: null });
  function escape(e: KeyboardEvent) {
    if (chosen && escapes(e) && !menuOuvert()) unpick();
  }
</script>

<svelte:window bind:innerWidth onkeydown={escape} />

{#snippet advised()}
  {#if todo}<span data-testid="connect-advice-failed">{todo.before}<b>{todo.name}</b>{todo.after}</span>{/if}
{/snippet}

{#snippet panel()}
  {#if workersOf}
    {#key `${cluster}/${workersOf}`}
      <WorkersPanel {cluster} connect={workersOf} canAct={shut === null} link={(n) => sheet(workersOf, n)} onclose={() => router.set({ health: null })} />
    {/key}
  {:else if item}
    <Detail {cluster} {item} {at} {win} {shut} onrestart={(task) => (restart = { connect: item.connect, name: item.name, task })} noAdvice={at !== undefined ? t('csheet.side.past') : stale || silentClusters(list?.clusters ?? []).some((c) => c.name === item.connect) ? t('csheet.side.stale') : undefined} />
    <Around {cluster} target={{ kind: 'connector', connect: item.connect, name: item.name, group: item.group ? { name: item.group, late: item.behind_ms, lag: item.lag } : undefined, topics: item.topics, total: item.topics_total }} {keep} {at} extra={workerWays} testids={{ selfTestid: 'connector-side-open', groupsTestid: 'connector-group', flowTestid: 'connect-flow-physical' }} />
  {:else if missing && alone === null}
    <p class="muted" data-testid="connector-gone">{t('connect.gone')}</p>
    {#if chosenConnectParam}
      <a data-go class="act" href={historyAt(chosenConnectParam, chosen)} data-testid="connector-side-open">{t('connector.side.open')}</a>
    {/if}
  {:else if missing && alonePoll.status === 'failed'}
    <p data-testid="connector-error"><strong>{t('common.error', { msg: alonePoll.message })}</strong></p>
  {:else if missing}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
{/snippet}

{#snippet bar()}
  <ActionBar items={actions}>
    {#if shut === 'readonly'}<span class="muted small" data-testid="connect-readonly">{t('connect.readonly')}</span>{/if}
  </ActionBar>
{/snippet}

{#snippet foot()}
  {#if at === undefined && list && !list.reading}
    <ObjectActs {cluster} object={{ kind: 'connect', name: '' }} photo={() => connectPhoto(list!.totals, cluster, readAt, photoSay, num)} host={noteHost} />
  {/if}
  <ExportButton {cluster} view="connectors" title={t('export.title.list')} at={undefined} filters={{ q: q || undefined, state: only || undefined, in: within || undefined, type: kind || undefined, class: klass || undefined, sort: sort || undefined }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.connectors')} />
{/snippet}

{#snippet readDate()}<span class="muted small" data-testid="connect-now">{t('clist.read', { date: dateTime(readAt, true) })}</span>{/snippet}

{#snippet filter()}
  <FilterLine compact {groupes} {actifs} onchange={pickFilter} testids={FILTER_TESTIDS} libre={{ titre: t('clist.filter.name'), valeur: text, onchange: typed, testid: 'connect-filter' }} />
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('connect.help')} tient conseilsEnTete={!!top} actions={top && declared ? bar : undefined} droite={top && declared ? panel : undefined} voies={top && !boxed ? ways : undefined} pied={top && declared ? foot : undefined}>
{@render banners?.()}
<div bind:this={noteHost} data-testid="note-host"></div>
{#if ready && !declared}
  <Empty testid="connect-none" phrase={t('connect.none')} />
{:else if poll.status === 'failed' && !list}
  <Empty testid="connect-error" phrase={t('common.error', { msg: poll.message })} />
{:else if !list}
  <p class="muted loading">{t('common.loading')}</p>
{:else if list.reading}
  <Empty testid="connect-reading" phrase={t('connect.reading')} />
{:else if top}
  <div bind:clientWidth={width}><Indicators testid="connect-band" verdict={top.verdict} {items} /></div>
  {#if stale && at === undefined}
    <div class="banner warn" data-testid="connect-stale">
      {t('csheet.stale', { date: dateTime(readAt, true), why: poll.message })}
      <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button>
    </div>
  {/if}
  {#if at !== undefined}<p class="muted small past" data-testid="connect-past">{t('connect.now', { date: dateTime(readAt, true) })}</p>{/if}
  {#if restarting && shut === null}
    <ConnectorAction {cluster} connect={restarting.connect} connector={restarting.name} kind={restarting.task === undefined ? 'restart' : 'task'} task={restarting.task} managed={list.clusters.find((c) => c.name === restarting.connect)?.managed} onclose={() => (restart = null)} ondone={() => again++} />
  {/if}
  {#if canCreate && creating}
    <ConnectorCreate {cluster} connects={creatable} connect={creatable.includes(within) ? within : creatable[0]} managed={(c) => list?.clusters.find((x) => x.name === c)?.managed} onclose={() => (creating = false)} ondone={(_, plan) => made(plan)} />
  {/if}
  {#if as === 'workers'}
    {#each silentLines(list.clusters.filter((c) => !within || c.name === within)) as c (c.name)}
      <p class="muted small past" data-testid="connect-cluster-error" data-reason={c.reason}>{t('clist.workers.mute', { name: c.name, why: t(`connect.reason.${c.reason}`) })}</p>
    {/each}
  {/if}
  {#if none}
    <Empty testid="connect-empty" phrase={t('clist.top.none')} action={canCreate ? { texte: t('connect.create'), testid: 'connect-empty-create', onclick: () => (creating = true) } : undefined} />
  {:else}
    <ChoiceLine name="connect-axis" question={t('clist.question')} {axes} axe={as === 'workers' ? 'workers' : 'connector'} onaxe={(v) => show(v === 'workers' ? 'workers' : null)} vues={views} vue={as === 'table' ? 'table' : 'draw'} onvue={(v) => show(v === 'table' ? 'table' : null)} />
    {#if as === 'table' && shut === null}
      {#if !bulkOn && list.clusters.length > 1}<p class="muted small past" data-testid="bulk-pick">{t('connect.bulk.pick')}</p>{/if}
      {#if bulkOn}
        {@const scope = list.clusters.find((c) => c.name === bulkScope)}
        <ConnectBulk {cluster} scope={bulkScope} start={signal ? 'failed' : 'none'} filters={bulkFilters} bind:removed={bulkRemoved} bind:removedKey={bulkKey} bind:names={bulkNames} bind:results={bulkResults} managed={scope?.managed} stoppable={scope?.version_gates?.stop !== false} version={scope?.version} />
      {/if}
    {/if}
    <!-- The card and its pager in one box: a short card ends after its content. -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="page" class:fill={as !== 'table' && as !== 'workers' && shortHeight(list.items) === null} onclick={(e) => chosen && (e.target as Element).closest('svg.draw') && inVoid(e) && unpick()}>
      <Card testid="connect-cards" plein apres={at === undefined ? readDate : undefined} filtre={filterable ? filter : undefined}>
        {#if !list.items.length}
          <Empty testid="connect-empty" phrase={t(filtered ? 'connect.empty' : 'connect.emptyCluster')} action={filtered ? { texte: t('connect.emptyClear'), testid: 'connect-empty-clear', href: clearHref } : undefined} />
        {:else if as === 'table'}
          <Table items={list.items} sort={sort || 'health'} onsort={(s) => router.set({ sort: s === 'health' ? null : s, offset: null, gesture: null })} picked={item ? rowKey(item) : null} again={opens} onpick={pick} {picks} several={list.clusters.length > 1} stale={poll.status === 'failed'} />
        {:else if as === 'workers'}
          {#if health}
            <Workers health={within ? health.filter((h) => h.name === within) : health} items={list.items} picked={item ? rowKey(item) : null} again={opens} onpick={pick} />
          {:else if healthPoll.status === 'failed'}
            <p data-testid="connect-workers-error">{t('common.error', { msg: healthPoll.message })}</p>
          {:else}
            <p class="muted loading">{t('common.loading')}</p>
          {/if}
        {:else}
          <Rows items={list.items} clusters={list.clusters} now={readAt} picked={item ? rowKey(item) : null} again={opens} onpick={pick} />
        {/if}
      </Card>
      {#if total > LIMIT}
        <div class="pager">
          <span class="muted small" data-testid="connect-range">{t('org.range', { from: num(offset + 1), to: num(Math.min(offset + LIMIT, total)), total: num(total) })}</span>
          <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - LIMIT) || null })} aria-label={t('org.prev')} data-testid="connect-prev">‹</button>
          <button disabled={offset + LIMIT >= total} onclick={() => router.set({ offset: offset + LIMIT })} aria-label={t('org.next')} data-testid="connect-next">›</button>
        </div>
      {/if}
    </div>
  {/if}
{/if}
</Screen>

<style>
  .small {
    font-size: var(--t1);
  }
  .past {
    margin: 0;
  }
  .page {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .page > :global(.carte) {
    flex: 0 1 auto;
  }
  .page.fill > :global(.carte) {
    flex: 1;
  }
  .pager {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
  }
</style>
