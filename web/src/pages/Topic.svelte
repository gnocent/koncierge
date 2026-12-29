<script lang="ts">
  // A topic. Where it lives: the map of the cluster with, in each broker, one
  // tile per replica it holds, hovering a partition lights all its replicas, and
  // the groups that read it stand beside it. Then its messages, its configuration
  // and its partitions, each in a tab kept in the address.
  import Absent from '../components/Absent.svelte';
  import { absentState } from '../lib/absent';
  import { untrack } from 'svelte';
  import ActionPanel from '../components/ActionPanel.svelte';
  import AlignGroups from '../components/AlignGroups.svelte';
  import Icon from '../components/Icon.svelte';
  import { tip } from '../lib/tip';
  import CurveIcon from '../components/CurveIcon.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { topicPhoto } from '../lib/photoObjects';
  import { photoSay } from '../lib/photoSay';
  import PlacementAction from '../components/PlacementAction.svelte';
  import StepSlider from '../components/StepSlider.svelte';
  import TopicCopy from '../components/TopicCopy.svelte';
  import TopicPurge from '../components/TopicPurge.svelte';
  import TopicReplay from '../components/TopicReplay.svelte';
  import { closed, closedWhy, growMarks, guardrails } from '../lib/actions';
  import { paneQuery } from '../lib/topicPanes';
  import { parseMarksScope } from '../lib/marks';
  import { MarksRead, provideMarks } from '../lib/marksRead.svelte';
  import { api, type ActionBody, type ClusterMap, type Flow, type TopicDetail, type TopicMasking as Masking, type TopicTimeline } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { topicPlanAction } from '../lib/topicPlans';
  import { hiding } from '../lib/masking';
  import { num, shortTime, sinceClock } from '../lib/format';
  import { when } from '../lib/groupSay';
  import { prefs } from '../lib/prefs.svelte';
  import { objectEtat, type AdviceGesture, type AdviceTarget } from '../lib/objectAdvice';
  import { periodColumns } from '../lib/period';
  import Messages from './topic/Messages.svelte';
  import CriticalMark from '../components/CriticalMark.svelte';
  import TopicFuture, { futureOf } from '../components/TopicFuture.svelte';
  import { topicState, type Say } from '../lib/topics/state';
  import { levelOf } from '../lib/level';
  import type { Etat } from '../lib/frame.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import type { Snippet } from 'svelte';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { writesApi, type Writes } from '../lib/api/writes';
  import { topicSlow } from '../lib/writes/topicSlow';
  import { topicRedirect } from '../lib/topics/address';
  import { TABS, type Acting, type Open, type TabProps, type TopicTab } from './topic/tabs';
  import { enc, router } from '../lib/router.svelte';
  import type { Way } from '../lib/ways';
  import Around from '../components/frame/Around.svelte';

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
  $effect(() => {
    // The Activity and the Description read their own flows.
    const [c, n, d, own] = [cluster, name, at, tab === 'summary' || tab === 'description'];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const [a, b, f] = await Promise.all([
          api.topic(c, n, d, signal),
          api.map(c, d, signal),
          own ? null : api.flow(c, { topic: n }, d, signal).catch(() => null),
        ]);
        if (signal.aborted) return;
        topic = a;
        topicAt = Date.now();
        map = b;
        flow = f;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // The route `writes`, where the cluster has agents: read on its own, it delays nothing; a failure leaves the paragraph out.
  let writes = $state.raw<Writes | null>(null);
  const wpoll = new Poll();
  // Derived: the list of the clusters is read again all the time, and only a change of this answer starts the reading over.
  const measured = $derived(!!clusters.byId(cluster)?.agents);
  $effect(() => {
    const [c, d, read] = [cluster, at, measured];
    untrack(() => {
      writes = null;
      if (!read) return wpoll.stop();
      wpoll.start(async (signal) => {
        const w = await writesApi.writes(c, d, signal).catch(() => null);
        if (!signal.aborted) writes = w;
      }, d === undefined);
    });
    return () => wpoll.stop();
  });

  // The brokers that can hold a copy of a new topic.
  const alive = $derived((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost).length);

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
  // A tab that is redrawn takes the whole screen; an address of its older views is sent to the one of today.
  const Tab = $derived(TABS[tab as TopicTab]);
  // The curves of the History tab are as tall as they are: the page scrolls, the screen does not hold in the window.
  const curves = $derived(tab === 'activity' && view === 'curves');
  $effect(() => {
    const set = topicRedirect(router.query, TABS);
    if (set) untrack(() => router.set(set));
  });
  let droite = $state<Snippet>();
  let pied = $state<Snippet>();
  let tabVoies = $state.raw<Way[]>();
  let conseils = $state.raw<Etat['conseils']>();
  let edit = $state.raw<TabProps['edit']>();
  // The panes that show one partition keep it in the path; the others leave it,
  // so that the path never names a partition the screen does not show.
  const paneHref = (v: (typeof PANES)[number]) =>
    keep(`${base}/t/${enc(name)}`, paneQuery(v, router.query));
  const partition = $derived(router.num('partition'));

  // --- the marks of the curves (v33, lot D4a) ------------------------------------------------------------
  // The page reads the chronicle of the topic once a minute and puts it in the context its curves read; `marks` in the address says what they carry.
  const markRead = new MarksRead();
  provideMarks(markRead);
  const marksScope = $derived(parseMarksScope(router.query.get('marks')));
  $effect(() => {
    if (!curves && tab !== 'summary') return;
    const [c, n, d, w, sc] = [cluster, name, at, win, marksScope];
    untrack(() => markRead.start(c, 'topic', n, sc, d, w));
    return () => markRead.stop();
  });
  // A partition chosen on the page goes in the path, and Back returns.
  const choose = (id: number | null) => router.set({ partition: id }, false);

  // --- actions ---------------------------------------------------------------------------
  const shut = $derived(closed(cluster, at));
  let noteHost = $state<HTMLElement>();
  let acting = $state<Acting | null>(null);
  let total = $state<number | null>(null);

  const open: Open = (a, set = {}) => {
    total = set.total ?? null;
    initial = set.initial;
    acting = acting === a ? null : a;
  };

  // A plan of the assistant on this topic: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  // A plan of the configuration of this topic: the tab of the configuration, the editor open on its settings.
  let configSeed = $state.raw<Record<string, string | null> | undefined>(undefined);
  // A past date, a reader, a closed cluster: no form stays open to be confirmed.
  $effect(() => {
    if (shut !== null) [acting, initial, configSeed] = [null, undefined, undefined];
  });
  preparedPlan(
    () => cluster,
    (kind, body) => {
      // Shut: the plan leaves the address and no form opens; the one of the configuration still shows its tab, which reads.
      if (shut !== null) {
        if (kind === 'topic.config' && body.topic === name) router.set({ tab: 'config', plan: null });
        return true;
      }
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
    // The list of the clusters says whether actions are open here: until it is read, `shut` is not the answer.
    () => clusters.loaded,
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
  // The server judges the topic once for every tab; the page only adds what its own reading says (silent source, tour, messages of the future).
  const adviceHref = (to: AdviceTarget): string | undefined => {
    const own = `${base}/t/${enc(name)}`;
    if (to.to === 'brokers') return keep(base);
    if (to.to === 'config') return to.topic && to.topic !== name ? keep(`${base}/t/${enc(to.topic)}`, { tab: 'config' }) : tab === 'config' ? undefined : keep(own, { tab: 'config' });
    if (to.to === 'topic') return to.topic === name ? undefined : keep(`${base}/t/${enc(to.topic)}`);
    if (to.to === 'group') return keep(`${base}/g/${enc(to.group)}`);
    if (to.to === 'members') return keep(`${base}/g/${enc(to.group)}`, { view: 'members' });
    if (to.to === 'connector') return keep(`${base}/connect/${enc(to.connect)}/${enc(to.connector)}`);
    if (to.to === 'team') return keep(`${base}/org`, { tab: 'teams', lu: `team:${to.team}` });
    if (to.to === 'partitions') return tab === 'partitions' ? undefined : keep(own, { tab: 'partitions' });
    return undefined;
  };
  const adviceGesture = (g: AdviceGesture) => (g.do === 'elect' || g.do === 'rebalance' ? () => open(g.do === 'elect' ? 'leaders' : 'rebalance') : undefined);
  const judged = (own: NonNullable<Etat['conseils']>): Etat | undefined => {
    if (!topic) return undefined;
    const past = at !== undefined;
    const silent = !past && poll.status === 'failed';
    const lone = leaderless[0]?.newest?.read_at;
    const held = futureOf(topic)?.partitions ?? [];
    const reading = topicState(
      {
        past,
        mute: silent ? { since: shortTime(topic.at) } : undefined,
        tour: topic.tour ? { read: topic.tour.read, total: topic.tour.total, eta: shortTime(topicAt + topic.tour.eta) } : undefined,
        // The server says the partitions without a leader, unless it did not judge the topic.
        leaderless: topic.advice ? [] : leaderless.map((x, i) => ({ id: x.id, readAt: i === 0 && lone ? shortTime(lone) : undefined })),
        future: held,
        level: levelOf(topic.summary).niveau,
        state: topic.summary.state,
      },
      say,
    );
    // The details of the messages of the future (the partitions, the date until which the purge is held, the preparations, the links) follow its sentence.
    const notices = (reading.conseils ?? []).filter((c) => c.texteTestid !== 'topic-advice-none').map((c) => (c.texteTestid === 'topic-future' ? { ...c, suite: futureSuite } : c));
    const slow = silent ? null : topicSlow(writes, topic.partitions);
    if (slow) {
      const since = when(slow.since / 1000, (at ?? Date.now()) / 1000);
      const total = num(slow.total);
      const link = (to: string, lien: Key, vars?: Record<string, string>) => ({ href: to, lien: t(lien, vars) });
      if (slow.kind === 'named') {
        const broker = t('oadv.broker', { id: slow.broker });
        const parts = tn('oadv.writes.copies', slow.n, { total });
        notices.push({ texte: t('oadv.writes.waits', { broker, since, parts }), texteTestid: 'topic-writes-slow', gras: [broker], ...link(keep(`${base}/b/${slow.broker}`, { tab: 'health', by: 'write' }), 'oadv.link.writeBroker', { id: String(slow.broker) }) });
      } else {
        const one = slow.brokers.length === 1;
        const broker = t('oadv.broker', { id: slow.brokers[0] });
        const parts = tn('oadv.writes.led', slow.n, { total });
        const to = one ? keep(`${base}/b/${slow.brokers[0]}`, { tab: 'health', by: 'write' }) : keep(base, { by: 'write' });
        const texte = tn('oadv.writes.through', slow.brokers.length, { broker, since, parts });
        notices.push({ texte, texteTestid: 'topic-writes-slow', gras: one ? [broker] : [], ...(one ? link(to, 'oadv.link.writeBroker', { id: String(slow.brokers[0]) }) : link(to, 'oadv.link.writeBrokers')) });
      }
    }
    const served = objectEtat(silent ? {} : topic, 'topic', {
      href: adviceHref,
      gesture: editable && shut === null ? adviceGesture : undefined,
      notices,
      own,
      tr: { t, tn, num, since: (ms) => sinceClock(ms, topic!.at), lang: prefs.lang },
    });
    // A tab with lines of its own: « nothing to do » is then not said above them.
    const conseils = own.length ? served.conseils?.filter((c) => c.texteTestid !== 'topic-advice-none') : served.conseils;
    // A silent source, or a server that serves no state: the word of the reading.
    return silent || !topic.state ? { ...served, niveau: reading.niveau, texte: reading.texte, conseils } : { ...served, conseils };
  };
  const etat = $derived(judged([]));
  const said = $derived(conseils?.length ? judged(conseils) : etat);

  const patch = (summary: Partial<TopicDetail['summary']>) => {
    if (topic) topic = { ...topic, summary: { ...topic.summary, ...summary } };
  };

  // --- the rate of each partition on the period of the band (v28) --------------------------------------
  // The messages written in each partition over the columns of the period.
  const win = $derived(router.query.get('win'));
  let timeline = $state.raw<TopicTimeline | null>(null);
  // Read again each minute live, as the heatmap of the partitions is.
  const rates = new Poll();
  $effect(() => {
    if (tab !== 'summary' && !(tab === 'activity' && router.query.get('parts') === '1')) return;
    const [c, n, d, w] = [cluster, name, at, win];
    untrack(() => {
      timeline = null;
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
  // The writing side of the messages: the gesture of the bar and the tab « Produire » are the same address, closed as the cluster closes it.
  const producing = $derived(router.query.get('mode') === 'produce');
  const produceOpen = $derived(!!clusters.byId(cluster)?.actions_produce);
  const ALL = $derived<Record<string, Omit<ActionItem, 'id' | 'presse' | 'onclick'> & { a: NonNullable<typeof acting> }>>({
    reassign: { a: 'move', libelle: t('action.reassign'), testid: 'topic-reassign-action', icone: 'move' },
    replication: { a: 'replication', libelle: t('action.replication'), court: t('action.replication.court'), testid: 'topic-replication-action', icone: 'copy' },
    leaders: { a: 'leaders', libelle: t('action.leaders'), testid: 'topic-leaders-action', icone: 'crown' },
    partitions: { a: 'partitions', libelle: t('action.title.partitions'), court: t('action.partitions.court'), testid: 'topic-partitions-action', icone: 'plus' },
    align: { a: 'align', libelle: t('align.action'), testid: 'topic-align-action', icone: 'path' },
    copy: { a: 'copy', libelle: t('action.copy'), testid: 'topic-copy-action', icone: 'topic' },
    replay: { a: 'replay', libelle: t('action.replay'), testid: 'topic-replay-action', icone: 'send' },
    purge: { a: 'purge', libelle: t('action.purge'), danger: true, testid: 'topic-purge-action', icone: 'list' },
    delete: { a: 'delete', libelle: t('action.delete'), danger: true, testid: 'topic-delete-action', icone: 'trash' },
  });
  // « Modifier » of the redrawn configuration: it stays for a reader or a shut cluster, closed, and its bubble says why.
  const change = $derived<ActionItem[]>(
    tab === 'config' && Tab
      ? [{ id: 'edit', libelle: t('action.config.edit'), court: t('tset.detail.edit'), testid: 'config-edit', icone: 'pencil', ferme: closedWhy(shut) ?? edit?.blocked, onclick: () => edit?.run() }]
      : [],
  );
  const gestures = $derived<ActionItem[]>(
    shut === null || shut === 'past'
      ? (BAR[tab as (typeof PANES)[number]] ?? []).map((id): ActionItem => {
          if (id === 'produce') {
            const closed = shut === 'past' ? t('action.past') : produceOpen ? undefined : t('msgs.produce.closed', { cluster: clusters.byId(cluster)?.name ?? cluster });
            return { id, libelle: t('action.produce'), testid: 'produce-action', icone: 'send', primaire: true, presse: producing && produceOpen, ferme: closed, onclick: () => router.set({ mode: producing ? null : 'produce', saved: null }, false) };
          }
          const { a, ...rest } = ALL[id];
          // At a past date the gestures stay in place, closed, and the bubble says why (the key of v33).
          return { id, ...rest, presse: acting === a, onclick: () => open(a), ...(shut === 'past' ? { ferme: t('action.past') } : {}) };
        })
      : [],
  );
  // « Aligner »: its short name on the first tab where the row has no room, the whole one in the bubble; closed only where the topic has no reader.
  const items = $derived<ActionItem[]>(
    [...change, ...gestures].map((i) => (i.id !== 'align' ? i : { ...i, ...(tab === 'summary' ? { repli: t('align.action.court') } : {}), ...(topic?.groups?.length === 0 && !i.ferme ? { ferme: t('align.action.none') } : {}) })),
  );
</script>

{#snippet title()}
  <h1 class="name" data-testid="topic-title"><Icon name="topic" size={20} /> <span use:tip={topic?.summary.name ?? name}>{topic?.summary.name ?? name}</span></h1>
  {#if topic?.summary.critical}<CriticalMark {cluster} kind="topic" {name} critical editable={false} onchanged={() => {}} />{/if}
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
    {#if shut === 'past'}
      <span class="muted past" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  </ActionBar>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: v === 'summary' ? t('donnees.topic.pane.summary') : t(`topic.tab.${v}` as Key), href: paneHref(v), testid: `topic-tab-${v}` }))} courant={tab} />
{/snippet}

<!-- What writes nothing on the cluster: at the foot of the column on the right, on every tab. -->
{#snippet foot()}
  {#if at === undefined && topic}<ObjectActs {cluster} object={{ kind: 'topic', name: topic.summary.name }} photo={() => topicPhoto(topic!, cluster, photoSay)} host={noteHost} onposted={() => markRead.reload()} />{/if}
  {@render pied?.()}
{/snippet}

<Screen id={screenId} {fil} etat={poll.status === 'notfound' ? absentState(keep(`${base}/org`, { tab: 'topics' })) : said} conseilsEnTete titre={title} actions={topic && map ? bar : undefined} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !topic) || topic?.undescribable ? undefined : panes} tient={!curves} pied={topic && map ? foot : undefined} voies={topic ? undefined : tabVoies} {droite}>
  {#snippet liens()}
    {#if topic}<Around {cluster} target={{ kind: 'topic', name }} {keep} {at} titled extra={tabVoies?.filter((w) => w.testid !== 'topic-live-alerts' && w.testid !== 'activity-events-link')} unread={topic.summary.state === 'no_reader'} testids={{ flowTestid: 'topic-flow-physical', alertsTestid: 'topic-live-alerts', eventsTestid: 'activity-events-link' }} />{/if}
  {/snippet}
{@render banners?.()}
{#if poll.status === 'notfound'}
  <Absent testid="topic-unknown" live={t('absent.topic', { name })} past={t('topic.unknown', { name })} list={keep(`${base}/org`, { tab: 'topics' })} />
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


  {#if Tab}
    <Tab {cluster} {name} {base} {keep} {at} {win} {topic} {map} {flow} {timeline} {etat} mute={at === undefined && poll.status === 'failed' ? topic.at : undefined} {shut} editable={editable && at === undefined} {patch} {withSchemas} {configSeed} propose={(config) => { configSeed = config; router.set({ tab: 'config', lu: null }, false); }} seedDone={() => (configSeed = undefined)} {masking} {maskingDenied} {hidden} {marksScope} {markRead} {open} bind:droite bind:pied bind:conseils bind:edit bind:voies={tabVoies} />
  {:else}
    <Messages {cluster} {name} {at} bind:droite bind:pied bind:conseils />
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
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s1) 0 0;
  }
</style>
