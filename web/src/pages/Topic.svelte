<script lang="ts">
  // A topic. Where it lives: the map of the cluster with, in each broker, one
  // tile per replica it holds, hovering a partition lights all its replicas, and
  // the groups that read it stand beside it. Then its messages, its configuration
  // and its partitions, each in a tab kept in the address.
  import { untrack } from 'svelte';
  import Access from '../components/Access.svelte';
  import Activity from './topic/Activity.svelte';
  import ActionPanel from '../components/ActionPanel.svelte';
  import AlignGroups from '../components/AlignGroups.svelte';
  import Icon from '../components/Icon.svelte';
  import { tip } from '../lib/tip';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { topicPhoto } from '../lib/photoObjects';
  import { photoSay } from '../lib/photoSay';
  import PlacementAction from '../components/PlacementAction.svelte';
  import StepSlider from '../components/StepSlider.svelte';
  import TopicConsumers from '../components/TopicConsumers.svelte';
  import TopicCopy from '../components/TopicCopy.svelte';
  import TopicMasking from '../components/TopicMasking.svelte';
  import TopicMessages from '../components/TopicMessages.svelte';
  import TopicPurge from '../components/TopicPurge.svelte';
  import TopicReplay from '../components/TopicReplay.svelte';
  import TopicSchemas from '../components/TopicSchemas.svelte';
  import { closed, growMarks, guardrails } from '../lib/actions';
  import { paneQuery } from '../lib/topicPanes';
  import { parseMarksScope } from '../lib/marks';
  import { MarksRead, provideMarks } from '../lib/marksRead.svelte';
  import { api, type ActionBody, type ClusterMap, type CurvePoint, type Flow, type Grid, type TopicDetail, type TopicMasking as Masking, type TopicTimeline } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { topicPlanAction } from '../lib/topicPlans';
  import { type RateWindow } from '../lib/flow';
  import { hiding } from '../lib/masking';
  import { num, shortTime } from '../lib/format';
  import { periodColumns } from '../lib/period';
  import { bandOff } from '../lib/usualBand';
  import Config from './topic/Config.svelte';
  import Description from './topic/Description.svelte';
  import Partitions, { type PartSeries } from './topic/Partitions.svelte';
  import Summary from './topic/Summary.svelte';
  import TopicFuture, { futureOf } from '../components/TopicFuture.svelte';
  import { topicState, type Say } from '../lib/topics/state';
  import { levelOf } from '../lib/level';
  import type { Etat } from '../lib/frame.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import type { Snippet } from 'svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import { t, tn, type Key } from '../lib/i18n';
  import { identityOf } from '../lib/topicFilBand';
  import { Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';

  let {
    cluster,
    base,
    name,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above the topic and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; href: string; type?: string }[];
    banners?: Snippet;
  } = $props();

  const poll = new Poll();
  // The catalogue is written by the operators of the cluster.
  const editable = $derived(clusters.operates(cluster));
  let topic = $state.raw<TopicDetail | null>(null);
  // When the answer came: the tour says how long it still takes, not at what time.
  let topicAt = $state(0);
  let map = $state.raw<ClusterMap | null>(null);
  let flow = $state.raw<Flow | null>(null);
  // The usual produced rate by hour for the thread (points of `usual-band`, `topic_end`, msg/s); empty when not asked or not known.
  let usualPts = $state.raw<CurvePoint[]>([]);
  // The size of a copy of the topic over the window of the thread (`topic_bytes`): the points, whether it is being read, the error.
  let sizePts = $state.raw<CurvePoint[]>([]);
  let sizeBusy = $state(false);
  let sizeError = $state<string | undefined>(undefined);
  let sizeTry = $state(0);
  const sizeRetry = () => sizeTry++;
  // The alerts under way that name this topic (the shortcut « Alertes (n) » of the Résumé); undefined while unknown.
  let alertsN = $state<number | undefined>(undefined);
  // The alerts of the groups name a group, which may bear the name of a topic: they do not count here. They are read on the Résumé only.
  const GROUP_ALERTS = new Set(['stopped_with_lag', 'growing_lag', 'group_stuck', 'group_no_position', 'group_rebalancing', 'group_member_lagging', 'group_emptied', 'group_coordinator_lost', 'members_unbalanced']);

  $effect(() => {
    const [c, n, d, th] = [cluster, name, at, filOn ? periodColumns(win) : null];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const [a, b, f, al, ub] = await Promise.all([
          api.topic(c, n, d, signal),
          api.map(c, d, signal),
          // The thread asks for the series over its window (as the group does); otherwise the call is the plain one.
          api.flow(c, th ? { topic: n, series: '1', cols: String(th.cols), from: String(to - th.cols * th.step * 1000), to: String(to) } : { topic: n }, d, signal).catch(() => null),
          d === undefined && tab === 'summary' ? api.alerts(c, signal).catch(() => null) : null,
          // What the topic usually produces, hour by hour (msg/s): live only, and a failure is an empty list.
          th && d === undefined && bandOff('topic_end', n, th.cols * th.step * 1000) === undefined ? api.usualBand(c, 'topic_end', n, to - th.cols * th.step * 1000, to, signal).catch((): CurvePoint[] => []) : [],
        ]);
        if (signal.aborted) return;
        usualPts = ub;
        if (d !== undefined) alertsN = undefined;
        else if (al) alertsN = (al.items ?? []).filter((x) => !x.gone && !GROUP_ALERTS.has(x.kind) && (x.subject === n || x.items?.includes(n))).length;
        topic = a;
        topicAt = Date.now();
        map = b;
        flow = f;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // The reservoir lane of the thread: read on its own, so that its failure leaves the other lanes intact. Live, it is read again at the
  // pace of the series of the flow; the busy mark and the error only change on the first read and on a retry (no jump on a plain turn).
  const sizeLoad = new Poll();
  $effect(() => {
    const [c, n, d, th] = [cluster, name, at, filOn ? periodColumns(win) : null, sizeTry];
    if (!th) return;
    untrack(() => {
      sizeBusy = true;
      sizeLoad.start(async (signal) => {
        const to = d ?? Date.now();
        try {
          const r = await api.curve(c, 'topic_bytes', n, to - th.cols * th.step * 1000, to, d, signal);
          if (signal.aborted) return;
          sizePts = r;
          sizeError = undefined;
        } catch (e) {
          if (signal.aborted) return;
          // A failure on a refresh keeps what is drawn; on the first read (or a retry) it says its message.
          if (!sizePts.length || sizeError !== undefined || sizeBusy) { sizePts = []; sizeError = e instanceof Error ? e.message : String(e); }
        } finally {
          if (!signal.aborted) sizeBusy = false;
        }
      }, d === undefined);
    });
    return () => sizeLoad.stop();
  });

  // The brokers that can hold a copy of a new topic.
  const alive = $derived((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost).length);

  const readers = $derived(flow?.groups ?? []);
  // What is produced into it, live from its last two readings, at a date from
  // the flow; then what its groups read of it, added up: read by two, it is
  // read twice as fast as it is produced.
  const produced = $derived(topic?.summary.rate ?? flow?.topics?.find((n) => n.kind === 'topic')?.rate);
  // What each is computed over: the last two readings of the offsets for the list's rate, the window of the flow
  // for the rest (the head falls back on the flow where the list has none), the slices of 5 minutes at a date.
  const producedOver: RateWindow = $derived(at !== undefined ? 'slice' : topic?.summary.rate !== undefined ? 'last' : 'flux');
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');

  // The seven panes of the topic (lot D, decision 1 of the plan): `tab` names the pane, `view` the view or the block shown in it.
  // The schemas of the topic are a block of the settings, there when its cluster declares a Schema Registry.
  const PANES = ['summary', 'description', 'messages', 'partitions', 'consumers', 'config', 'activity'] as const;
  const withSchemas = $derived(!!clusters.byId(cluster)?.schema_registry);

  // What the masking rules hide of this topic, and whether this account is exempted: read once per topic,
  // for the tab, the messages and the replay. A 403 is a caller who may not read the messages.
  let masking = $state.raw<Masking | null>(null);
  let maskingDenied = $state(false);
  // The effect depends on this boolean, not on the list of the clusters: a refresh of the list that changes nothing asks nothing again.
  const mayMasking = $derived(clusters.readsMasking(cluster));
  $effect(() => {
    const [c, n, may] = [cluster, name, mayMasking];
    const ctrl = new AbortController();
    masking = null;
    maskingDenied = false;
    // Without the right to read, the tab says the refusal without asking for it.
    if (!may) {
      maskingDenied = true;
      return;
    }
    api
      .topicMasking(c, n, ctrl.signal)
      .then((r) => {
        if (!ctrl.signal.aborted) masking = r;
      })
      .catch(() => {
        if (!ctrl.signal.aborted) maskingDenied = true;
      });
    return () => ctrl.abort();
  });
  const hidden = $derived(hiding(masking).length);
  const tab = $derived((PANES as readonly string[]).includes(router.query.get('tab') ?? '') ? router.query.get('tab')! : 'summary');
  const view = $derived(router.query.get('view'));
  // The thread is the Activité pane (`view=fil` is still accepted and changes nothing): only then are the series (and the usual band) asked for. `filOn` is part of what the poll watches, so a change between Activité and another pane restarts the poll (one read with or without the series); between two other panes it does not.
  const filOn = $derived(tab === 'summary');
  // What each pane shows by `view`: the history and the curves in Activity, the blocks in the settings.
  const inActivity = $derived(tab === 'activity' && (view === 'history' || view === 'changes' || view === 'curves' ? view : 'feed'));
  const inConfig = $derived(tab === 'config' && view !== null && ['schemas', 'access', 'masking'].includes(view) && (view !== 'schemas' || withSchemas) ? view : null);
  // The panes that show one partition keep it in the path; the others leave it,
  // so that the path never names a partition the screen does not show.
  const paneHref = (v: (typeof PANES)[number]) =>
    keep(`${base}/t/${enc(name)}`, paneQuery(v, router.query));
  // The views that keep the identifier of a tab of v33 (decision 2 of the plan), by pane.
  const inner = $derived<{ id: string; on: boolean; go: string | null }[]>(
    tab === 'config'
          ? [...(withSchemas ? [{ id: 'schemas', on: inConfig === 'schemas', go: 'schemas' }] : []), { id: 'access', on: inConfig === 'access', go: 'access' }, { id: 'masking', on: inConfig === 'masking', go: 'masking' }]
          : [],
  );
  // The three views of the partitions: one at a time, in the same place (the switch picks the first big block).
  const partsView = $derived(view === 'table' || view === 'balance' ? view : 'placement');
  const partViews = $derived([
    { id: 'placement', titre: t('topic.tab.placement'), picto: 'rack' as const, testid: 'topic-tab-placement' },
    { id: 'balance', titre: t('dist.title'), picto: 'balance' as const, testid: 'partitions-view-balance' },
    { id: 'table', titre: t('donnees.topic.view.table'), picto: 'configuration' as const, testid: 'partitions-view-table' },
  ]);
  const toView = (v: string | null) => router.set({ view: v, partition: tab === 'activity' && (v === 'history' || v === 'curves' || v === 'changes') ? router.query.get('partition') : null, ...(tab === 'activity' && inActivity === 'feed' ? { before: null } : {}) });
  const partition = $derived(router.num('partition'));

  // --- the marks of the curves (v33, lot D4a) ------------------------------------------------------------
  // The page reads the chronicle of the topic once a minute and puts it in the context its curves read; `marks` in the address says what they carry.
  const markRead = new MarksRead();
  provideMarks(markRead);
  const marksScope = $derived(parseMarksScope(router.query.get('marks')));
  $effect(() => {
    if (inActivity !== 'curves' && !filOn) return;
    const [c, n, d, w, sc] = [cluster, name, at, win, marksScope];
    untrack(() => markRead.start(c, 'topic', n, sc, d, w));
    return () => markRead.stop();
  });
  // A partition chosen on the page goes in the path, and Back returns.
  const choose = (id: number | null) => router.set({ partition: id }, false);

  // --- actions ---------------------------------------------------------------------------
  const shut = $derived(closed(cluster, at));
  // Producers and last write are read now: a past date does not have them.
  const live = $derived(at === undefined);
  let noteHost = $state<HTMLElement>();
  let acting = $state<'partitions' | 'delete' | 'purge' | 'copy' | 'replay' | 'move' | 'replication' | 'leaders' | 'rebalance' | 'align' | null>(null);
  let total = $state<number | null>(null);

  function open(a: NonNullable<typeof acting>) {
    total = null;
    initial = undefined;
    acting = acting === a ? null : a;
  }

  // A plan of the assistant on this topic: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  // A plan of the configuration of this topic: the tab of the configuration, the editor open on its settings.
  let configSeed = $state.raw<Record<string, string | null> | undefined>(undefined);
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (kind === 'topic.config') {
        // The editor is drawn for an operator only, and takes its settings when it is: a page that has not yet said so still takes the plan.
        if (body.topic !== name || !body.config) return false;
        configSeed = body.config;
        router.set({ tab: 'config', plan: null });
        return true;
      }
      // The plans of the number of partitions, of a purge and of a copy of this topic: their forms, set on the plan.
      const asked = topicPlanAction(kind, body, name);
      if (asked) {
        total = asked.total ?? null;
        initial = asked.initial;
        acting = asked.acting;
        reveal(asked.acting);
        return true;
      }
      // A move of several topics opens on the page of the first, the others added beside it.
      if ((body.parts ? body.parts[0]?.topic : body.topic) !== name || (kind !== 'placement.move' && kind !== 'placement.leaders' && kind !== 'placement.replication')) return false;
      total = null;
      initial = body;
      acting = kind === 'placement.move' ? 'move' : kind === 'placement.leaders' ? 'leaders' : 'replication';
      reveal(acting);
      return true;
    },
  );

  // A link from the crossing of a group and this topic: the purge opens on its fourth bound, at that group.
  $effect(() => {
    const g = router.query.get('purge_group');
    if (!g || !topic) return;
    // A cluster shut (no write is allowed) opens no form: the link is dropped from the address all the same.
    if (shut !== null) {
      untrack(() => router.set({ purge_group: null }));
      return;
    }
    untrack(() => {
      total = null;
      initial = { kind: 'topic.purge', topic: name, group: g };
      acting = 'purge';
      router.set({ purge_group: null, ...(BAR[tab as (typeof PANES)[number]]?.includes('purge') ? {} : { tab: 'messages' }) });
    });
  });

  // The topic is gone: back to the list, which says so at the top.
  const toList = () => router.go(keep(`${base}/org`, { tab: 'topics' }));

  // Partitions with no leader now: their timestamp cannot be read, they go to the end of the queue of the reading.
  const leaderless = $derived((topic?.partitions ?? []).filter((x) => x.leader < 0));
  // The state of the topic (the pill) and what to do about it (« Que faire ? »): the tour, the leaderless partitions and the messages of the
  // future are advice, with the identifiers of the banners they replace. The source is silent when the poll fails with a reading in hand.
  const say: Say = (key, params, n) => {
    const v = Object.fromEntries(Object.entries(params ?? {}).map(([k, x]) => [k, typeof x === 'number' ? num(x) : x]));
    return n === undefined ? t(key as Key, v) : tn(key as Parameters<typeof tn>[0], n, v);
  };
  const etat = $derived.by<Etat | undefined>(() => {
    if (!topic) return undefined;
    const past = at !== undefined;
    const lone = leaderless[0]?.newest?.read_at;
    const held = futureOf(topic)?.partitions ?? [];
    const state = topicState(
      {
        past,
        mute: !past && poll.status === 'failed' ? { since: shortTime(topic.at) } : undefined,
        tour: topic.tour ? { read: topic.tour.read, total: topic.tour.total, eta: shortTime(topicAt + topic.tour.eta) } : undefined,
        leaderless: leaderless.map((x, i) => ({ id: x.id, readAt: i === 0 && lone ? shortTime(lone) : undefined })),
        future: held,
        level: levelOf(topic.summary).niveau,
      },
      say,
    );
    // The details of the messages of the future (the partitions, the date until which the purge is held, the preparations, the links) follow its sentence.
    return { ...state, conseils: state.conseils?.map((c) => (c.texteTestid === 'topic-future' ? { ...c, suite: futureSuite } : c)) };
  });

  // --- the rate of each partition on the period of the band (v28) --------------------------------------
  // One reading of the axis of time of the topic, cut into the columns of the period: a micro-curve per row, on a scale shared by
  // the rows. The partitions are listed 48 at a time, the others when asked.
  const win = $derived(router.query.get('win'));
  let timeline = $state.raw<TopicTimeline | null>(null);
  let showAll = $state(false);
  // The detail of the partition chosen in the grid, given by the Partitions pane to the column of the screen.
  let side = $state.raw<Snippet | undefined>();
  // Read again each minute live, as the heatmap of the partitions is; a failure says its message beside the figures.
  const rates = new Poll();
  $effect(() => {
    if (tab !== 'partitions' && tab !== 'summary' && tab !== 'activity') return;
    const [c, n, d, w] = [cluster, name, at, win];
    untrack(() => {
      timeline = null;
      showAll = false;
      rates.start(
        async (signal) => {
          const r = await api.topicTimeline(c, n, { range: ['1h', '6h', '24h', '7d', '15d'].includes(w ?? '') ? w! : '24h', steps: periodColumns(w).cols, at: d }, signal);
          if (!signal.aborted) timeline = r;
        },
        d === undefined,
        60_000,
      );
    });
    return () => rates.stop();
  });
  // The size of each partition and the consumers active on it over the same columns (v28, lot 6): two kinds of `grid`, read together.
  // A null cell is unknown, not a zero.
  let partSeries = $state.raw<PartSeries | null>(null);
  const series = new Poll();
  $effect(() => {
    if (tab !== 'partitions') return;
    const [c, n, d, w] = [cluster, name, at, win];
    untrack(() => {
      partSeries = null;
      const { cols, step } = periodColumns(w);
      series.start(
        async (signal) => {
          const to = d ?? Date.now();
          const [size, readers] = await Promise.all(
            (['part_bytes', 'part_readers'] as const).map((kind) => api.grid(c, kind, { topic: n }, to - cols * step * 1000, to, cols, d, signal)),
          );
          if (signal.aborted) return;
          const byId = (g: Grid) => new Map(g.rows.map((r) => [Number(r.key.slice(r.key.lastIndexOf('/') + 1)), r.cells]));
          const counts = byId(readers);
          partSeries = { from: size.from, step: size.step, size: byId(size), readers: counts, readersMax: Math.max(1, ...[...counts.values()].flatMap((cells) => cells.map((v) => v ?? 0))) };
        },
        d === undefined,
        60_000,
      );
    });
    return () => series.stop();
  });
  // The bar of each pane (lot D, b12): the gestures it carries, in order; the dangerous ones go after the separator. The follow-up (photo, note) is on every pane.
  const BAR: Record<(typeof PANES)[number], string[]> = {
    summary: ['partitions', 'align', 'delete'],
    description: [],
    messages: ['produce', 'replay', 'copy', 'purge'],
    partitions: ['reassign', 'replication', 'leaders', 'partitions'],
    consumers: ['align'],
    config: ['delete'],
    activity: [],
  };
  // A gesture asked by an address or a plan opens the pane whose bar carries it, unless the current one does.
  const reveal = (a: NonNullable<typeof acting>) => {
    const here = tab as (typeof PANES)[number];
    const id = a === 'move' ? 'reassign' : a;
    if (BAR[here]?.includes(id)) return;
    const pane = a === 'rebalance' ? 'partitions' : PANES.find((v) => BAR[v].includes(id));
    if (pane) router.set({ tab: pane === 'summary' ? null : pane });
  };
  // The writing side of the messages: the gesture of the bar and the switch of the log are the same state, and it is closed as the cluster closes it.
  let producing = $state(false);
  const produceOpen = $derived(!!clusters.byId(cluster)?.actions_produce);
  const ALL = $derived<Record<string, Omit<ActionItem, 'id' | 'presse' | 'onclick'> & { a: NonNullable<typeof acting> }>>({
    reassign: { a: 'move', libelle: t('action.reassign'), testid: 'topic-reassign-action', icone: 'move' },
    replication: { a: 'replication', libelle: t('action.replication'), testid: 'topic-replication-action', icone: 'copy' },
    leaders: { a: 'leaders', libelle: t('action.leaders'), testid: 'topic-leaders-action', icone: 'user' },
    partitions: { a: 'partitions', libelle: t('action.title.partitions'), testid: 'topic-partitions-action', icone: 'plus' },
    align: { a: 'align', libelle: t('align.action'), testid: 'topic-align-action', icone: 'group' },
    copy: { a: 'copy', libelle: t('action.copy'), testid: 'topic-copy-action', icone: 'topic' },
    replay: { a: 'replay', libelle: t('action.replay'), testid: 'topic-replay-action', icone: 'send' },
    purge: { a: 'purge', libelle: t('action.purge'), danger: true, testid: 'topic-purge-action', icone: 'list' },
    delete: { a: 'delete', libelle: t('action.delete'), danger: true, testid: 'topic-delete-action', icone: 'trash' },
  });
  const items = $derived<ActionItem[]>(
    shut === null || shut === 'past'
      ? (BAR[tab as (typeof PANES)[number]] ?? []).map((id): ActionItem => {
          if (id === 'produce') {
            const closed = shut === 'past' ? t('action.past') : produceOpen ? undefined : t('msgs.produce.closed', { cluster: clusters.byId(cluster)?.name ?? cluster });
            return { id, libelle: t('action.produce'), testid: 'produce-action', icone: 'send', primaire: true, presse: producing && produceOpen, ferme: closed, onclick: () => (producing = !producing) };
          }
          const { a, ...rest } = ALL[id];
          // At a past date the gestures stay in place, closed, and the bubble says why (the key of v33).
          return { id, ...rest, presse: acting === a, onclick: () => open(a), ...(shut === 'past' ? { ferme: t('action.past') } : {}) };
        })
      : [],
  );
</script>

{#snippet title()}
  <h1 class="name" data-testid="topic-title"><Icon name="topic" size={20} /> <span use:tip={topic?.summary.name ?? name}>{topic?.summary.name ?? name}</span></h1>
{/snippet}

{#snippet futureSuite()}
  {#if topic}
    <TopicFuture
      {topic}
      readHref={(p, o) => keep(`${base}/messages`, { topic: name, partition: String(p), around: String(o), wait: '1' })}
      canAct={editable && shut === null}
      canRead={clusters.readsMasking(cluster)}
      onlimit={() => {
        configSeed = { 'message.timestamp.after.max.ms': '3600000' };
        router.set({ tab: 'config' });
      }}
      onpurge={(p, to) => {
        total = null;
        initial = { kind: 'topic.purge', topic: name, to: String(to), only: [p] };
        acting = 'purge';
      }}
    />
  {/if}
{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if at === undefined && topic}<ObjectActs {cluster} object={{ kind: 'topic', name: topic.summary.name }} photo={() => topicPhoto(topic!, cluster, photoSay)} host={noteHost} onposted={() => markRead.reload()} />{/if}
    {#if shut === 'past'}
      <span class="muted past" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  </ActionBar>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: v === 'summary' ? t('donnees.topic.pane.summary') : t(`topic.tab.${v}` as Key), href: paneHref(v), testid: `topic-tab-${v}` }))} courant={tab} />
{/snippet}

<!-- The views of a pane that are not panes themselves (b8): the switch of the Activity (one view at a time, pressed), the blocks of the settings and the table of the partitions (folded blocks, expanded when open). -->
{#snippet views()}
  {#if tab === 'config'}
    <div class="pick" role="group" aria-label={t('donnees.topic.views')}>
      <button aria-pressed={inConfig === null} onclick={() => toView(null)} data-testid="config-view-settings">{t('topic.tab.config')}</button>
      {#each inner as b (b.id)}
        <button aria-expanded={b.on} onclick={() => toView(b.on ? null : b.go)} data-testid={`topic-tab-${b.id}`}>{t(`topic.tab.${b.id}` as Key)}{#if b.id === 'masking' && hidden} <span class="badge" data-testid="masking-count">{hidden}</span>{/if}</button>
      {/each}
    </div>
  {:else if tab === 'partitions'}
    <ViewSwitch items={partViews} valeur={partsView} onchange={(id) => toView(id === 'placement' ? null : id)} />
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} titre={title} actions={topic && map ? bar : undefined} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !topic) || topic?.undescribable ? undefined : panes} droite={tab === 'partitions' ? side : undefined}>
{@render banners?.()}
{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="topic-unknown">{t('topic.unknown', { name })} <a href={keep(`${base}/org`, { tab: 'topics' })} data-testid="topic-unknown-list">{t('topic.unknownList')}</a></div>
{:else if topic?.undescribable}
  <div class="banner warn" data-testid="topic-undescribable">{t('topic.undescribable')} <a href={keep(`${base}/org`, { tab: 'topics' })} data-testid="topic-undescribable-list">{t('topic.unknownList')}</a></div>
{:else if poll.status === 'nodata' && !topic}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if !topic || !map}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  {@const s = topic.summary}
  <div bind:this={noteHost} data-testid="note-host"></div>

  {#if acting === 'partitions'}
    {@const n = s.partitions}
    {@const g = guardrails(cluster)}
    <ActionPanel
      {cluster}
      title={t('action.title.partitions')}
      help={t('action.help.partitions')}
      request={total ? { kind: 'topic.partitions', topic: name, partitions: total } : null}
      label={t('action.confirm.partitions')}
      onclose={() => (acting = null)}
    >
      <!-- Only upwards: from 1 to now is greyed, then up to four times as many. -->
      <StepSlider
        label={t('action.partitions.total')}
        marks={growMarks(n, g.max_partitions)}
        value={total}
        onchange={(v) => (total = v)}
        words={(v) => t('action.partitions.grow', { total: tn('unit.partitions', v), added: num(v - n), ratio: num(Math.round((v / n) * 10) / 10) }) + (v > g.max_partitions ? ` · ${t('guard.beyond')}` : '')}
        impossible={(v) => v <= n || (g.strict && v > g.max_partitions)}
        beyond={(v) => v > g.max_partitions}
        why={(v) => (v <= n ? t('action.partitions.only', { n: num(n) }) : t('action.partitions.strict', { max: num(g.max_partitions) }))}
        exact={{ label: t('slider.more') }}
        name="action-total"
      />
    </ActionPanel>
  {:else if acting === 'delete'}
    <ActionPanel {cluster} title={t('action.title.delete', { topic: name })} request={{ kind: 'topic.delete', topic: name }} label={t('action.confirm.delete')} reload={false} onclose={() => (acting = null)} ondone={toList} />
  {:else if acting === 'purge'}
    {#key initial}<TopicPurge {cluster} topic={name} partitions={topic.partitions ?? []} {initial} onclose={() => (acting = null)} />{/key}
  {:else if acting === 'copy'}
    {#key initial}<TopicCopy {cluster} topic={name} partitions={s.partitions} replication={s.replication} brokers={alive} {initial} onclose={() => (acting = null)} />{/key}
  {:else if acting === 'replay'}
    <TopicReplay {cluster} topic={name} partitions={topic.partitions ?? []} {masking} onclose={() => (acting = null)} />
  {:else if acting === 'align'}
    <AlignGroups {cluster} topic={name} onclose={() => (acting = null)} />
  {:else if acting}
    {#key acting}
      <PlacementAction
        {cluster}
        kind={acting}
        topic={name}
        partitions={topic.partitions ?? []}
        replication={s.replication}
        minIsr={s.min_isr}
        {initial}
        onclose={() => {
          acting = null;
          initial = undefined;
        }}
      />
    {/key}
  {/if}


  {@render views()}
  {#if tab === 'messages'}
    <TopicMessages {cluster} {name} {at} canWrite={shut === null} {masking} bind:producing />
  {:else if tab === 'description'}
    <Description
      {topic}
      {cluster}
      {base}
      {name}
      {at}
      {win}
      editable={editable && at === undefined}
      {keep}
      {readOver}
      {readers}
      identity={identityOf(topic.summary, topic.retention, at !== undefined, readers.length)}
      {flow}
      {map}
      load={(sig) => api.topicConfig(cluster, name, sig)}
      onsaved={(e) => {
        if (topic) topic = { ...topic, summary: { ...topic.summary, description: e.description || undefined, tags: e.tags.length ? e.tags : undefined } };
      }}
    />
  {:else if tab === 'activity'}
    <Activity {cluster} {base} {name} {at} {win} {keep} {topic} mode={inActivity || 'feed'} {partition} before={Number(router.query.get('before')) || undefined} {marksScope} {markRead} {produced} {timeline} {choose} onmode={(m) => toView(m === 'feed' ? null : m)} />
  {:else if inConfig === 'masking'}
    <TopicMasking {masking} denied={maskingDenied} />
  {:else if inConfig === 'schemas'}
    <TopicSchemas {cluster} {base} {name} />
  {:else if inConfig === 'access'}
    <Access {cluster} {base} type="topic" {name} dots act={shut === null && clusters.changesSecurity(cluster)} />
  {:else if tab === 'consumers'}
    <TopicConsumers {cluster} {name} {at} {win} {keep} producers={flow?.producers?.find((p) => p.id === `p:t:${name}`) ?? flow?.producers?.[0]} {produced} onalign={shut === null ? () => open('align') : undefined} />
  {:else if tab === 'config'}
    {#if view === 'schemas' && !withSchemas}<p class="muted" data-testid="config-schemas-absent">{t('donnees.set.schemasAbsent')}</p>{/if}
    <Config {cluster} {base} {name} {at} {keep} {topic} {shut} {configSeed} {view} load={(sig) => api.topicConfig(cluster, name, sig)} />
  {:else if tab === 'partitions'}
    <Partitions
      {cluster}
      {base}
      {name}
      {at}
      {keep}
      {topic}
      {map}
      {view}
      {live}
      operator={editable && shut === null}
      {rates}
      {series}
      {timeline}
      {partSeries}
      bind:showAll
      chosen={partition ?? null}
      onchoose={choose}
      onside={(d) => (side = d)}
      onelect={() => open('leaders')}
      onrebalance={() => {
        open('rebalance');
        initial = { kind: 'placement.rebalance', within: { topics: [name] } };
      }}
      onprepare={(kind, n) => {
        open(kind === 'delete' ? 'delete' : kind);
        if (kind === 'partitions') total = n;
        else if (kind === 'copy') initial = { kind: 'topic.copy', source: name, topic: '', partitions: n };
      }}
    />
  {:else}
  <Summary
    {topic}
    {cluster}
    {base}
    {name}
    {at}
    editable={editable && at === undefined}
    {keep}
    {producedOver}
    {flow}
    {usualPts}
    {sizePts}
    {sizeBusy}
    {sizeError}
    onSizeRetry={sizeRetry}
    reader={router.query.get('reader')}
    {timeline}
    alerts={alertsN}
    mute={at === undefined && poll.status === 'failed' ? { since: shortTime(topic.at) } : undefined}
    oncritical={(v) => {
      if (topic) topic = { ...topic, summary: { ...topic.summary, critical: v || undefined } };
    }}
  />
  {/if}
{/if}
</Screen>

<style>
  .past {
    font-size: var(--t1);
  }
  /* A long name is cut by an ellipsis on one line (said whole in a bubble): the bar of the title never wraps. */
  h1.name {
    flex: 0 1 auto;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: var(--s2);
    white-space: nowrap;
  }
  h1.name span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .pick {
    display: inline-flex;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .pick > button {
    border: 0;
    border-radius: 0;
    background: var(--surface);
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    cursor: pointer;
  }
  .pick > button[aria-pressed='true'],
  .pick > button[aria-expanded='true'] {
    background: var(--accent);
    color: var(--surface);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s1) 0 0;
  }
</style>
