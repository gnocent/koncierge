<script lang="ts">
  // One consumer group: its state, then its tabs, chosen in the address. The flow comes first (the group zoomed in the flow of the
  // cluster); the topics it reads and its members each have the lag in messages and in time; the history has the curves, the grid
  // of the lag by partition and the changes; then the rebalances, the retention of the log against its position, and the access.
  // What is wrong comes first, a filter narrows thousands of topics, and a topic opens its reading by this group, under the group.
  import { untrack } from 'svelte';
  import type { Fact } from '../lib/factsList';
  import { MAX_ROWS } from './group/shared';
  import Access from '../components/Access.svelte';
  import Activity from '../components/Activity.svelte';
  import ConnectorMentions from '../components/ConnectorMentions.svelte';
  import Curve from '../components/Curve.svelte';
  import { pageMarks } from '../lib/marksRead.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { groupPhoto } from '../lib/photoObjects';
  import { arrivalOf } from '../lib/partmap';
  import { photoSay } from '../lib/photoSay';
  import MarksPick from '../components/MarksPick.svelte';
  import Deviation from '../components/Deviation.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Blocks from '../components/Blocks.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import GroupAlerts from '../components/rules/GroupAlerts.svelte';
  import GroupHeat from '../components/GroupHeat.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import GroupMachines from '../components/GroupMachines.svelte';
  import GroupBrokers from '../components/group/GroupBrokers.svelte';
  import GroupRoles from '../components/group/GroupRoles.svelte';
  import MemberBalance from '../components/group/MemberBalance.svelte';
  import MemberFacts from '../components/group/MemberFacts.svelte';
  import GroupRebalanceList from '../components/GroupRebalanceList.svelte';
  import RebalanceRibbon from '../components/group/RebalanceRibbon.svelte';
  import GroupRebalances from '../components/GroupRebalances.svelte';
  import GroupType from '../components/GroupType.svelte';
  import GroupRetention from '../components/GroupRetention.svelte';
  import GroupTreemap from '../components/GroupTreemap.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import GroupFil from './group/Fil.svelte';
  import GroupIdentity from './group/Identity.svelte';
  import GroupDescription from './group/Description.svelte';
  import LagFigures from './group/LagFigures.svelte';
  import FilBand from './group/FilBand.svelte';
  import { groupBand, identityOf } from '../lib/groupFilBand';
  import { groupTarget } from '../lib/groupTarget';
  import { groupFigures } from '../lib/groupSummary';
  import Icon from '../components/Icon.svelte';
  import StreamMention from '../components/StreamMention.svelte';
  import GroupDeleteAction from '../components/GroupDeleteAction.svelte';
  import MemberRemoveAction from '../components/MemberRemoveAction.svelte';
  import NewGroupAction from '../components/NewGroupAction.svelte';
  import OffsetsAction, { type OffsetsKind } from '../components/OffsetsAction.svelte';
  import Rate from '../components/Rate.svelte';
  import TeamBadge from '../components/TeamBadge.svelte';
  import CriticalMark from '../components/CriticalMark.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { closed } from '../lib/actions';
  import ScopedFlow from '../components/ScopedFlow.svelte';
  import GroupSankey from '../components/group/GroupSankey.svelte';
  import SankeyDetail from '../components/group/SankeyDetail.svelte';
  import GroupPartDetail from '../components/group/GroupPartDetail.svelte';
  import MemberDetail from '../components/group/MemberDetail.svelte';
  import FlowPanel from '../components/FlowPanel.svelte';
  import { groupSankey } from '../lib/groupSankey';
  import { api, type ActionBody, type Behind, type ChronicleItem, type Flow, type GroupCommits, type GroupDetail, type GroupHolders, type GroupRetention as Corridor, type GroupTopic, type LagGrid, type Position, type Stall, type StoredEvent } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { ruleLines } from '../lib/clusterRules.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { eventLabel, eventText, eventTitle } from '../lib/events';
  import { behindWords, producedWords, rateWords, readWords, windowHelp, type RateWindow } from '../lib/flow';
  import { catchView } from '../lib/catchup';
  import { isRebalancing } from '../lib/groupState';
  import { retentionFigures } from '../lib/lagtrend';
  import { coincidesView, drainView, retentionView, slopeLine, trendView } from '../lib/lagtrendText';
  import { stateTip, stateWord } from '../lib/groupStateText';
  import { snapshotJob, type Format } from '../lib/export';
  import { dateTime, duration, num, timeOfDay } from '../lib/format';
  import { delayScale } from '../lib/heat';
  import { periodColumns } from '../lib/period';
  import { lagSeconds, readRef } from '../lib/lagtime';
  import { eagerPhrase } from '../lib/groupSuite';
  import type { Pin } from '../lib/filPins';
  import { rebalanceEvents as exactRebalances } from '../lib/rebalanceRibbon';
  import { clientsBands, rebalanceBands, rebalanceCause, removedBands } from '../lib/rebalances';
  import MemberHolders from '../components/group/MemberHolders.svelte';
  import { clientName, holdersByMember } from '../lib/groupClients';
  import Members from './group/Members.svelte';
  import Topics from './group/Topics.svelte';
  import History from './group/History.svelte';
  import GroupMoments from '../components/group/GroupMoments.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import type { ComponentProps, Snippet } from 'svelte';
  import Crossing from './Crossing.svelte';
  import { t, tn, type Key } from '../lib/i18n';
  import { DELAY_BAD, DELAY_WARN, delayRange, delayText, gravity, isStopped, rank, roundDelay, roundUp } from '../lib/lag';
  import { lagCause } from '../lib/shareGroup';
  import { levelOf } from '../lib/level';
  import { hasAdvances, proofText, verdictSource, groupTone, verdictWord } from '../lib/verdict';
  import { Poll } from '../lib/poll.svelte';
  import { tip } from '../lib/tip';
  import { crossing, enc, href, router } from '../lib/router.svelte';
  import { formOf, lagSubOf, LAG_SUBS, MEMBER_SUBS, memberSubOf } from '../lib/groupViews';
  import { crossingParams, type CrossingName } from '../lib/crossing-places';

  let {
    cluster,
    base,
    name,
    at,
    keep: keepRaw,
    register,
    screenId,
    fil,
    banners,
    topic,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above the group and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; href: string; type?: string }[];
    banners?: Snippet;
    /** The topic open under the group (the crossing): the page opens on the lag, mounts the block of the topic and registers no poll of its own. Constant for an instance. */
    topic?: string;
  } = $props();

  const CHANGES = 20;
  // The rebalances of the period read at most: past it the list says it is cut.
  const REBALANCES = 200;
  // Past this many topics, a filter.
  const FILTER = 8;
  // The filter reaches the server this long after the last key.
  const FILTER_DELAY_MS = 300;
  // A manual group's last commit by partition: this many of them are asked of the stream (the API's page, the oldest first).
  const STAMPS = 1000;

  const poll = new Poll();
  const holdersPoll = new Poll();
  let group = $state.raw<GroupDetail | null>(null);
  // « Held since » of the members tab: undefined when not asked, null when the reading failed.
  let holders = $state.raw<GroupHolders | null | undefined>(undefined);
  let flow = $state.raw<Flow | null>(null);
  // The block of the summary: the sankey of the machines (S-2) or the partitions and members (the flow of before). Local, not in the address.
  let flowBlock = $state<'machines' | 'partitions'>('machines');
  const flowChoices = $derived([
    { value: 'machines' as const, text: t('group.sk.machines') },
    { value: 'partitions' as const, text: t('group.sk.partitionsMembers') },
  ]);
  const sankey = $derived(flow ? groupSankey(flow) : null);
  // The node open in the column on the right: a node of the sankey (its id) or a node of « Partitions et membres » (its id, read by the block). Local, not in the address.
  let skPicked = $state<string | null>(null);
  let nodePicked = $state<string | null>(null);
  // The partition open in the column on the right (Retard › Partitions): local, not in the address; a second click or the cross closes it.
  let partPicked = $state<{ topic: string; partition: number } | null>(null);
  const pickPart = (topic: string, partition: number) => {
    memberPicked = null;
    partPicked = partPicked?.topic === topic && partPicked.partition === partition ? null : { topic, partition };
  };
  // The member open in the column on the right (the members of the group): local, not in the address; a second choice or the cross closes it.
  let memberPicked = $state<string | null>(null);
  const pickMember = (id: string) => {
    partPicked = null;
    memberPicked = memberPicked === id ? null : id;
  };
  let scoped = $state<ReturnType<typeof ScopedFlow>>();
  const skNode = $derived(skPicked && sankey ? ([...sankey.machines, ...sankey.topics].find((n) => n.id === skPicked) ?? null) : null);
  const nodeSheet = $derived(flowBlock === 'partitions' ? (scoped?.panelProps(nodePicked) ?? null) : null);
  $effect(() => {
    void flowBlock;
    skPicked = null;
    nodePicked = null;
  });
  $effect(() => {
    void [view, sub, at, name];
    partPicked = null;
  });
  $effect(() => {
    void [view, cluster, name];
    memberPicked = null;
  });
  // The address can name the member to open (`member=`, the shortcut of the advice): chosen once it exists, ignored otherwise.
  const askedMember = $derived.by(() => {
    const id = router.query.get('member');
    return id && members.some((m) => m.id === id) ? id : null;
  });
  $effect(() => {
    if (askedMember) memberPicked = askedMember;
  });
  let changes = $state.raw<StoredEvent[]>([]);
  let lagGrids = $state.raw<LagGrid[] | null>(null);
  // The rebalances of the period, read apart (their types only, many more than the lines of the changes): the bands and the tab hold them.
  let rebalanceEvents = $state.raw<StoredEvent[]>([]);
  let chronicle = $state.raw<ChronicleItem[]>([]);
  // The positions erased in the period (v32, B3b, figure 8b): bands on the curves, listed under them.
  let removedEvents = $state.raw<StoredEvent[]>([]);
  let commits = $state.raw<GroupCommits | null>(null);
  // The corridor of retention (view « Rétention »): undefined while it is read, null when it could not be; every partition on request.
  let corridor = $state.raw<Corridor | null | undefined>(undefined);
  let allParts = $state(false);
  // The last commit of each partition of a manual group, live.
  let stamps = $state.raw<GroupCommits | null>(null);
  let q = $state('');
  // What the server was asked: it sends the positions of the topics kept, which
  // the page of the most behind of the group may not hold.
  let serverQ = $state('');

  const win = $derived(router.query.get('win'));
  // A share group: the broker holds its positions and counts its lag; Koncierge reads, and changes nothing.
  // The query that the links keep (the date), once: a group of 2,000 topics draws thousands of partitions, each with the link to its broker.
  // The topic isolated in the thread (?lu=) goes on in the links of this page, as the date does; the other addresses do not carry them.
  const keep = (path: string, extra: Record<string, string | undefined> = {}) =>
    keepRaw(path, path === `${base}/g/${enc(name)}` ? { lu: router.query.get('lu') ?? undefined, ...extra } : extra);
  const brokerQuery = $derived(keep('/b').slice('/b'.length));
  // The label of the link of a partition to its broker, worded once (a group of thousands of partitions draws thousands of them).
  const leaderTipOf = $derived.by(() => {
    const word = t('group.member.leaderBroker', { id: '\u0000' });
    return (id: number) => word.replace('\u0000', String(id));
  });
  // The spread between the members of the thread over time, told by the thread (null while it does not know it).
  let balanceSerie = $state<{ cells: (number | null)[]; from: number; step: number } | null>(null);
  const share = $derived(group?.summary.type === 'share');
  // The leader, named in the bubble of CompletingRebalance when the page knows it (v31, lot B3).
  const leaderName = $derived(group?.roles?.leader ? group.roles.leader.client_id || group.roles.leader.member : undefined);

  // The tabs, the one shown in the address (view=). The flow opens the page, the lag by topic and by member are sub-views of the tabs.
  const VIEWS = ['flow', 'description', 'topics', 'members', 'access', 'activity'] as const;
  type View = (typeof VIEWS)[number];
  // The pages that read under a tab: the corridor of retention and the curves and the heatmap of the lag (under the lag), the curves (under the activity).
  type Shown = View | 'history' | 'retention' | 'curves';
  // A share group has no flow of members' reads, no rebalance of its own to list and no corridor of retention: nothing it is told has a position to read.
  const SHARE_VIEWS: readonly View[] = ['topics', 'access', 'activity'];
  const views = $derived<readonly View[]>(share ? SHARE_VIEWS : topic !== undefined ? VIEWS.filter((v) => v !== 'description') : VIEWS);
  const firstView = $derived<View>(share || topic !== undefined ? 'topics' : 'flow');
  // The addresses of before the tabs: view=messages is the lag in messages of the members, view=time the lag in time of the topics read.
  const ALIASES: Record<string, View> = { messages: 'members', time: 'topics' };
  const asked = $derived(router.query.get('view') ?? '');
  // The head of the page (the verdict, the figures, the roles...) is read under the first view: the summary, and the lag for a share group (which has no summary).
  const head = $derived<View>(share ? 'topics' : 'flow');
  const view = $derived<View>(views.find((v) => v === (ALIASES[asked] ?? asked)) ?? (share && asked === 'messages' ? 'topics' : firstView));
  // The thread of the group, the arrival of the page: on the flow pane of a group that is not a share one, with no crossing open (?fil=1 is still accepted and changes nothing).
  const filOn = $derived(!share && topic === undefined && view === 'flow');
  let noteHost = $state<HTMLElement>();
  // The addresses of v34 that name a page under a tab: sub=retention under the lag (the corridor), sub=curves under the activity (the curves). The tab keeps its value of view=;
  // `shown` is the page that reads, the one of the v33 tabs it stands for.
  const subAsked = $derived(router.query.get('sub'));
  // The lag of a consumer group with no topic open reads two pages (map, trajectory); its `shown` is the topics one, the old values of sub= being folded in by `lagSubOf`.
  const lagTwo = $derived(view === 'topics' && !share && topic === undefined);
  const lagRead = $derived(lagSubOf({ view, asked, sub: subAsked, topic, share }));
  const shown = $derived<Shown>(lagTwo ? 'topics' : view === 'topics' && !share && subAsked === 'retention' ? 'retention' : view === 'topics' && !share && (subAsked === 'curves' || subAsked === 'heatmap') ? 'curves' : view === 'activity' && share && subAsked === 'curves' ? 'history' : view);
  // With a topic, sub=flow under the lag is the flow of the topic (a view of the block, written by its switch): the lag keeps its tiles tab, the block shows the flow.
  const crossFlow = $derived(topic !== undefined && view === 'topics' && !share && subAsked === 'flow');
  type BlocPart = NonNullable<ComponentProps<typeof Crossing>['bloc']>['part'];
  // The part of the block of the topic shown for (view, sub); Summary and Settings show none of it (the Access of the group is the same component).
  const blocPart = $derived.by<BlocPart | undefined>(() => {
    if (topic === undefined) return undefined;
    if (view === 'topics') return crossFlow ? 'flow' : (({ time: 'timeline', retention: 'retention', messages: 'partitions', curves: 'curves', heatmap: 'heatmap' }) as Partial<Record<Sub, BlocPart>>)[sub] ?? 'tiles';
    if (view === 'members') return 'members';
    if (view === 'activity') return shown === 'history' ? 'history' : 'rebalances';
    return undefined;
  });
  // The jumps to a view of the crossing: the place of the view in the page of the group (see `lib/crossing-places.ts`).
  const crossP = (n: CrossingName) => crossingParams(n, true);
  // The entries of the bar of the topic, given by the block: with a topic, the bar of the group draws these and no entry of its own.
  let barre = $state<{ items: ActionItem[]; past: boolean }>();
  const marks = pageMarks(() => ({ cluster, kind: 'group', name, at, win, on: shown === 'history' || shown === 'curves' || filOn || (lagTwo && sub === 'trajectory') }));
  // With a topic open the tabs keep it (the block reads under them); the trail of the block is the one way out.
  // The Summary is the one tab that leaves it: `view=flow` with a topic is the v33 address of the flow of the crossing, which the table of places rewrites to Retard.
  const viewHref = (v: View) => keep(topic !== undefined && v !== 'flow' ? `${base}/g/${enc(name)}/t/${enc(topic)}` : `${base}/g/${enc(name)}`, { view: v === firstView || v === 'flow' ? undefined : v });
  // The Activity holds two pages, one at a time: the facts and rebalances, the curves.
  const actSub = $derived<'events' | 'curves'>(subAsked === 'curves' ? 'curves' : 'events');
  const actChoices = $derived([
    { id: 'events', titre: t('group.sub.events'), picto: 'events' as const, testid: 'group-sub-events' },
    { id: 'curves', titre: t('group.sub.curves'), picto: 'chart-line' as const, testid: 'group-sub-curves' },
  ]);
  // The rebalances of the Activity, as a ribbon or as the table (the choice is in the address, rbview=table; the ribbon first, the table last). A rebalance asked by `rb=` is read in the table.
  const rbChoices = $derived([
    { id: 'ribbon', titre: t('group.rebalances.view.ribbon'), picto: 'chart-bars' as const, testid: 'group-rebalances-view-ribbon' },
    { id: 'table', titre: t('group.rebalances.view.table'), picto: 'configuration' as const, testid: 'group-rebalances-view-table' },
  ]);
  const rbShown = $derived(router.num('rb') !== undefined || router.query.get('rbview') === 'table' ? 'table' : 'ribbon');
  // The curves have one place for each kind of group: under the lag for a consumer group, under the activity for a share group. The old place is left by a replace (no entry of the history).
  $effect(() => {
    if (!group) return;
    if (!share && view === 'activity' && subAsked === 'curves') router.set({ view: 'topics', sub: 'curves', before: null });
    else if (lagTwo && subAsked !== null && (lagRead.sub !== subAsked || (lagRead.form === 'table' && formOf(router.query) !== 'table'))) router.set({ sub: lagRead.sub, form: lagRead.form === 'table' ? 'table' : router.query.get('form') })
    else if (memberTwo && memberRead.view === 'topics') router.set({ view: 'topics', sub: 'map', by: memberRead.by });
    else if (memberTwo && memberRead.sub !== subAsked) router.set({ sub: memberRead.sub });
    else if (share && view === 'topics' && (subAsked === 'curves' || subAsked === 'heatmap')) router.set({ view: 'activity', sub: 'curves' });
  });
  const setActSub = (v: 'events' | 'curves') => router.set({ view: 'activity', sub: v === 'events' ? null : v, before: null });
  // The sub-views of the topics read and of the members, kept in the address (sub=); view=time and view=messages, of before the
  // tabs, open the one in time of the topics and the one in messages of the members.
  const SUBS_TOPICS = ['treemap', 'time', 'retention', 'curves', 'heatmap', 'messages'] as const;
  const SUBS_MEMBERS = ['balance', 'treemap', 'machines', 'time', 'messages'] as const;
  type Sub = (typeof MEMBER_SUBS)[number] | (typeof SUBS_MEMBERS)[number] | (typeof SUBS_TOPICS)[number] | (typeof LAG_SUBS)[number];
  // A share group has no corridor of retention: its lag has no sub-view of it.
  // The balance between the members is the first view of the Members when it has an object: neither a share group nor a manual one (`not_applicable`), nor a group without member.
  const balanceOn = $derived(!!group?.balance && !share && group.balance.state !== 'not_applicable' && group.balance.state !== 'no_member');
  // The members of a consumer group (not shared, not manual) read two pages, chain and balance; the old values of sub= are folded in by `memberSubOf`.
  const memberTwo = $derived(view === 'members' && !share && group?.summary.coordination !== 'manual');
  const memberRead = $derived(memberSubOf({ view, asked, sub: subAsked, share, manual: group?.summary.coordination === 'manual' }));
  const subList = $derived<readonly Sub[]>(lagTwo ? LAG_SUBS : memberTwo ? MEMBER_SUBS : view === 'members' ? SUBS_MEMBERS.filter((x) => x !== 'balance' || balanceOn) : share ? SUBS_TOPICS.filter((x) => x !== 'retention' && x !== 'curves' && x !== 'heatmap') : SUBS_TOPICS);
  const subFallback: Sub = $derived(lagTwo ? 'map' : asked === 'time' ? 'time' : asked === 'messages' ? 'messages' : view === 'members' && balanceOn ? 'balance' : 'treemap');
  const sub = $derived<Sub>(subList.find((x) => x === (lagTwo ? lagRead.sub : memberTwo ? memberRead.sub : router.query.get('sub'))) ?? (subList.includes(subFallback) ? subFallback : memberTwo ? 'chain' : 'treemap'));
  const setSub = (v: Sub) => router.set({ view, sub: v });
  const form = $derived(lagRead.form ?? formOf(router.query));
  const subChoices = $derived<{ value: Sub; text: string }[]>(subList.map((x) => ({ value: x, text: t(`group.sub.${x}` as Key) })));

  $effect(() => {
    const fo = filOn;
    const traj = lagTwo && sub === 'trajectory';
    const mem = view === 'members' && !share;
    const memGrids = mem && sub === 'balance';
    const [c, n, d, w, filter, v, full, cols] = [cluster, name, at, windowMs(win), serverQ, shown, allParts, (view === 'flow' || view === 'description') && !share ? periodColumns(win) : null];
    untrack(() => {
      if (topic === undefined) register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        // The commits are the history's, and live only.
        const [g, f, e, cm, co, rb, rm] = await Promise.all([
          api.group(c, n, d, signal, filter),
          // The summary band draws its curves from the columns of this same flow: asked on the summary only.
          api.flow(c, cols ? { group: n, members: '1', series: '1', cols: String(cols.cols), from: String(to - cols.cols * cols.step * 1000), to: String(to) } : { group: n }, d, signal).catch(() => null),
          api.events(c, to - w, to, { subject: n, types: 'group_members_changed,group_state_changed,group_rebalanced' }, CHANGES, signal).catch(() => []),
          (v === 'history' || v === 'activity') && d === undefined ? api.groupCommits(c, n, signal).catch(() => null) : Promise.resolve(null),
          v === 'retention' || traj ? api.groupRetention(c, n, { at: d, all: full }, signal).catch(() => null) : Promise.resolve(undefined),
          v === 'history' || v === 'curves' || v === 'activity' || fo || traj || mem ? api.events(c, to - w, to, { subject: n, types: 'group_rebalanced,group_members_changed' }, REBALANCES, signal).catch(() => null) : Promise.resolve(null),
          v === 'history' || v === 'curves' || traj ? api.events(c, to - w, to, { subject: n, types: 'offsets_removed,group_clients_changed' }, REBALANCES, signal).catch(() => null) : Promise.resolve(null),
        ]);
        if (signal.aborted) return;
        // A manual group lists its partitions with their last commit: asked once the group is known to be one.
        const st = g.summary.coordination === 'manual' && d === undefined && v === 'members' ? await api.groupCommits(c, n, signal, STAMPS).catch(() => null) : null;
        if (signal.aborted) return;
        // The balance of the members draws their lag over 24 h: the grids of the most behind topics, 8 at the most.
        let gr: LagGrid[] | null = null;
        if (memGrids && g.positions?.length) {
          const sums = new Map<string, number>();
          for (const p of g.positions) sums.set(p.topic, (sums.get(p.topic) ?? 0) + (p.lag ?? 0));
          const top = [...sums.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, 8).map(([k]) => k);
          const period = { from: to - 86_400_000, to, cols: 24 };
          gr = await Promise.all(top.map((tp) => api.lagGrid(c, n, tp, d, signal, period))).catch(() => null);
          if (signal.aborted) return;
        }
        lagGrids = gr;
        group = g;
        flow = f;
        changes = e;
        if (rb) rebalanceEvents = rb;
        if (rm) removedEvents = rm;
        commits = cm;
        corridor = co;
        stamps = st;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // « Held since » reads the whole group: a filter on its topics does not read it again. Asked only where it is shown (the members, their messages
  // view, a group with members): a load given up after its delay says "not read" (null), a load stopped by a change of view changes nothing.
  $effect(() => {
    const [c, n, d, on] = [cluster, name, at, !manual && view === 'members' && (sub === 'messages' || (!share && memberPicked !== null))];
    if (!on) {
      holders = undefined;
      return;
    }
    let current = true;
    untrack(() => {
      holders = undefined;
      holdersPoll.start(async (signal) => {
        const ho = await api.groupHolders(c, n, d, signal).catch(() => null);
        if (current) holders = ho;
      }, d === undefined);
    });
    return () => {
      current = false;
      holdersPoll.stop();
    };
  });

  // The holders folded by member, once for the members of the page.
  const holdersBy = $derived(holdersByMember(holders ?? undefined));

  // Its delay: the partition the furthest behind, whatever the topic.
  const behind = $derived.by<Behind | null>(() => {
    const known = (group?.readings ?? []).flatMap((d) => (d.behind ? [d.behind] : []));
    if (!known.length) return null;
    return { lo: Math.max(...known.map((b) => b.lo)), hi: Math.max(...known.map((b) => b.hi ?? b.lo)), open: known.some((b) => b.open) };
  });

  const node = $derived(flow?.groups?.find((g) => g.name === name));
  // The one level of the group on this page: the one the server served (the pill, the head, the catch-up, the slope), never the flow's.
  const level = $derived(levelOf(group?.summary).niveau);
  // The six figures of the band of the summary, from what the page holds; each links to the pane that tells it.
  const bandView: Record<string, { view: string; sub?: string }> = { lag: { view: 'topics' }, delay: { view: 'topics', sub: 'time' }, read: { view: 'topics', sub: 'curves' }, produced: { view: 'description' }, members: { view: 'members' }, balance: { view: 'members', sub: 'balance' }, orphans: { view: 'members' } };
  const figures = $derived.by(() => (group && !share ? groupFigures(group, flow, name, beyondGroup, balanceOn) : null));
  const bandHref = (key: string) => keep(`${base}/g/${enc(name)}`, bandView[key]);
  // What its rate is computed over: the window of the flow live, the slices of 5 minutes at a date.
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
  const members = $derived(group?.group.members ?? []);
  // The positions are a page, the most behind of the group (of the topics kept by
  // the filter): the bars of the members and their scale come from it. What is
  // said of a topic comes from its sum, which holds every position.
  const positions = $derived(group?.positions ?? []);
  const sums = $derived(group?.topics ?? []);
  const sumOf = $derived(new Map(sums.map((s) => [s.topic, s])));
  const lag = $derived(group?.summary.lag ?? sums.reduce((n, s) => n + s.lag, 0));
  // A group that assigns its partitions itself has no member: its commits tell whether it runs (`active`, absent in a
  // view at a date, where nothing is judged).
  const manual = $derived(group?.summary.coordination === 'manual');
  const activity = $derived(manual ? group?.summary.active : undefined);
  const fromStream = $derived(group?.summary.active_source === 'stream');
  const stopped = $derived(!!group && lag > 0 && isStopped(group.summary));
  // Counted from the date of the reading (that of the page in a view at a date), not from the clock of the browser.
  const ago = (ms: number) => t('group.ago', { d: duration((group?.at ?? Date.now()) - ms) });
  // The last commit by partition, when the stream gives it.
  const stampOf = $derived(new Map((stamps?.source === 'stream' ? (stamps.partitions ?? []) : []).map((p) => [`${p.topic}/${p.partition}`, p.at])));
  // The verdict, the one word of the head of the page, with its proofs and where they were read.
  const verdict = $derived(group?.summary.verdict);
  // With the thread the alerts rise above it: which of them exist (a healthy verdict stays where it is).
  const upVerdict = $derived(!!verdict && groupTone(group?.summary) !== 'ok');
  const upBlocked = $derived(at === undefined ? (group?.summary.blocked ?? []) : []);
  const upManual = $derived(manual && (activity === 'active' || activity === undefined));
  const hasAlerts = $derived(!!group && (!!group.coord_lost || upBlocked.length > 0 || upVerdict || upManual || !!group.summary.rebalances?.over));
  // A partition committed past the end of its log (live only: a view at a date does not tell): its lag reads 0 and says
  // nothing of the reading, so the head of the page does not say "up to date", nor show the state of Kafka as green.
  const beyondGroup = $derived(positions.some((p) => p.beyond_end) || !!verdict?.proofs?.some((p) => p.code === 'beyond_end'));
  // The catch-up of the head: the one formula of the server (the lag over what is read less what is produced, for the
  // longest of its topics), its base said beside it, over the window of its speeds. A group that stands still says what the
  // verdict says: "stopped" is for a stopped group alone, a group that is stuck says so.
  const catchup = $derived.by(() => {
    const view = catchView(group?.summary.catchup, readOver, beyondGroup);
    if (!view) return undefined;
    const health = level === 'mute' ? '' : level;
    let [word, note, tone] = [view.word, view.note, health];
    if (view.state === 'stopped' && verdict?.name === 'stuck') [word, note] = [t('group.catchup.stuck'), ''];
    if (view.state === 'stopped' && verdict?.name === 'unknown') [word, note, tone] = [t('group.unknownWord'), '', ''];
    // Not catching up is not a danger in itself: a group that keeps its small lag reads as fast as it is written. The colour is the health.
    if (view.state === 'unknown') tone = '';
    if (beyondGroup && word === t('gravity.beyondEnd')) tone = 'warn';
    return { view, word, note, tone };
  });
  // The slope of the lag, said beside the catch-up (the same formula, the same window): it rises, stays or falls, and what coincides with it
  // (live, a group to deal with). The date of the reading counts the « depuis », never the clock of the screen. Up to date, nothing to say.
  const slope = $derived(group && group.summary.catchup ? trendView(group.summary.catchup, group.at, true) : undefined);
  // The colour is the health of the group, as for the catch-up and the crossing: only a lag that rises is coloured, and not without the flow to say the health.
  const slopeTone = $derived(slope?.kind === 'rising' && (level === 'bad' || level === 'warn') ? level : '');
  // The hour the lag is empty at: the date of the reading plus the time the catch-up says (« ≈ 52 min · vers 11:02 »), as in the list.
  const drain = $derived(group ? drainView(group.summary.catchup, group.at) : undefined);
  const coincides = $derived(coincidesView(group?.summary.lag_context, group?.summary.catchup?.topic));
  // The deadline of the retention, a lower bound: live only, absent for a group with nothing waiting.
  const retention = $derived(group?.summary.retention_left ? retentionView(group.summary.retention_left) : undefined);
  const filBand = $derived.by(() => (group && figures ? groupBand({ group, figures, catchup, retention }) : null));
  // The rebalances of the window, named on the thread (those read for the ribbon; a baseline is not one).
  const pins = $derived<Pin[]>(exactRebalances(rebalanceEvents).map((e) => ({ at: e.ts_hi, label: t('group.fil.rebalance'), title: `${t('group.fil.rebalance')} · ${rebalanceCause(e)}` })));
  // The gauge of the margin: the part of the retention left (the time left over the retention of the topic); none when the deadline is open or the retention unknown.
  const marginRatio = $derived.by(() => {
    const f = retentionFigures(group?.summary.retention_left);
    return f.kind === 'ms' && f.ms !== undefined && f.retentionMs ? Math.min(1, Math.max(0, f.ms / f.retentionMs)) : null;
  });
  const filMargin = $derived(retention && at === undefined ? { label: t('group.fil.margin', { x: retention.main }), tone: retention.tone, ratio: marginRatio } : undefined);
  const verdictSrc = $derived(group ? verdictSource(group.summary) : undefined);
  // The verdict is the state of the screen on every pane (its level and its word); « Que faire ? » carries its proofs, the way to the retention and each blocked crossing.
  // The blocks themselves (`group-verdict`, `group-blocked`, `group-reprocess`) stay in the content of the summary.
  // The retention is read at the foot of the trajectory (lag of a consumer group) or in the block of a crossing: the links to it go away once it is open.
  const retentionOpen = $derived(shown === 'retention' || (lagTwo && sub === 'trajectory'));
  const etat = $derived.by<Etat | undefined>(() => {
    if (!group || !verdict) return undefined;
    const tone = groupTone(group.summary);
    const conseils: NonNullable<Etat['conseils']> = (verdict.proofs ?? []).map((p) => ({ texte: proofText(p, group!.at), texteTestid: 'group-advice-proof' }));
    if (verdict.name === 'retention' && !retentionOpen) conseils.push({ texte: t('group.advice.retention'), texteTestid: 'group-advice-retention', href: keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'trajectory' }), lien: t('retention.link'), testid: 'group-advice-retention-link' });
    // The tile Équilibre says « déséquilibré »: a piece of advice, not an alert (the level of the verdict stays), in the words and the figures of the tile.
    const bal = filBand?.balance;
    if (bal?.code === 'unbalanced') {
      const range = bal.min !== null && bal.max !== null ? ` (${t('group.band.balanceRange', { min: num(Math.round(bal.min)), max: num(Math.round(bal.max)) })})` : '';
      conseils.push({ texte: t('group.advice.balance', { word: t('group.sum.balance.unbalanced'), range }), texteTestid: 'group-advice-balance', href: keep(`${base}/g/${enc(name)}`, { view: 'members' }), lien: t('group.advice.balanceLink'), testid: 'group-advice-balance-link' });
    }
    if (at === undefined) {
      for (const b of group.summary.blocked ?? []) {
        const cross = `${base}/g/${enc(name)}/t/${enc(b.topic)}`;
        const skip = [b.partition, ...(b.others ?? [])].join(',');
        conseils.push({
          texte: t('group.blocked.text', { topic: b.topic, p: String(b.partition), since: b.since ? dateTime(b.since) : '', lag: num(b.lag ?? 0) }),
          texteTestid: 'group-advice-blocked',
          ...(shut === null
            ? { action: { texte: b.others?.length ? tn('group.blocked.skipMany', b.others.length + 1) : t('group.blocked.skip'), run: () => router.go(keep(cross, { ...crossP('partitions'), skip })) }, testid: 'group-advice-blocked-skip' }
            : { href: keep(cross, crossP('partitions')), lien: t('group.blocked.see'), testid: 'group-advice-blocked-see' }),
        });
      }
    }
    // A member behind the epoch of the group (consumer protocol): the verdict says « À surveiller » whatever the lag says, and the advice names the member (a check, nothing is written).
    const behind = Object.keys(group.lagging ?? {});
    const watch = behind.length > 0 && levelOf(group.summary).cause === 'group_member_lagging';
    if (watch) {
      const model = groupTarget(group.group);
      for (const id of behind) {
        const m = members.find((x) => x.id === id);
        const named = m?.client_id ?? id;
        const mt = model?.members.find((x) => x.id === id);
        const since = duration(Date.now() - (group.lagging?.[id] ?? Date.now()));
        // What it still holds that is no longer in its target (to_give_up) when the collection knows it, else only its epoch against the group's.
        const gives = (mt?.cells ?? []).filter((c) => c.kind === 'give').map((c) => `${c.topic} ${c.partition}`);
        const detail = gives.length
          ? tn('group.advice.lagging.holds', gives.length, { list: gives.join(', ') })
          : t('group.advice.lagging.unknown', { epoch: mt?.epoch ?? '?', group: model?.epoch ?? '?' });
        conseils.push({
          texte: `${t('group.advice.lagging.title', { member: named, since })} ${detail} ${t('remedy.group_member_lagging.fix')}`,
          texteTestid: 'group-advice-member-lagging',
          // A snippet takes its parameters as getters once compiled (the types hide it): `id` alone would be called as a function and throw in the column.
          suite: ((anchor: unknown) => (memberLink as unknown as (a: unknown, id: () => string) => void)(anchor, () => id)) as unknown as NonNullable<Etat['conseils']>[number]['suite'],
        });
      }
    }
    return { niveau: tone === 'bad' || tone === 'warn' || tone === 'ok' ? tone : 'mute', texte: watch && verdict.name === 'healthy' ? t('frame.state.warn') : verdictWord(verdict.name), conseils };
  });
  // What lags and no longer moves: the server says it (`stalled`), by partition from the stream, by topic from the captures.
  // A manual group is told so while it runs (a stopped one is stopped as a whole: its verdict says so); a coordinated one always.
  const stalled = $derived(manual && activity !== 'active' ? [] : (group?.summary.stalled ?? []));
  const stallOf = $derived(new Map(stalled.filter((s) => s.partition !== undefined).map((s) => [`${s.topic}/${s.partition}`, s])));
  const showStamps = $derived(stampOf.size > 0 || stallOf.size > 0);
  // The members' bars have a column of last advances when the stream gave some, or a partition is frozen.
  const advCol = $derived(!manual && (hasAdvances(positions) || stallOf.size > 0));
  const stalledTopics = $derived(stalled.filter((s) => s.partition === undefined && kept(s.topic)));
  // Committed partitions of a manual group: the topics as the page orders them, the partitions in order, the most
  // behind only past MAX_ROWS. The stalled ones are marked.
  const committed = $derived.by(() => {
    if (!manual) return { rows: [] as { p: Position; at?: number; stall?: Stall }[], cut: 0 };
    const keptRows = positions.filter((p) => kept(p.topic));
    const cutRows = keptRows.length > MAX_ROWS ? [...keptRows].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, MAX_ROWS) : keptRows;
    const rows = cutRows
      .map((p) => ({ p, at: stampOf.get(`${p.topic}/${p.partition}`), stall: stallOf.get(`${p.topic}/${p.partition}`) }))
      .sort((a, b) => (order.get(a.p.topic) ?? 0) - (order.get(b.p.topic) ?? 0) || a.p.topic.localeCompare(b.p.topic) || a.p.partition - b.p.partition);
    return { rows, cut: keptRows.length - cutRows.length };
  });
  // One scale for the whole group, at a round number, ten messages at least:
  // a full bar says how much, and a lag of one message does not fill it. The
  // most behind partition of the group is known live: the filter does not change the scale.
  // A loop, not a spread: a page may hold more positions than a call takes arguments.
  const scale = $derived(roundUp(positions.reduce((m, p) => Math.max(m, p.lag ?? 0), Math.max(10, group?.summary.lag_max ?? 0))));

  // The topics, what is wrong first, each with how serious its reading is.
  const readingOf = $derived(new Map((group?.readings ?? []).map((r) => [r.topic, r])));
  const topics = $derived.by(() => {
    const names = new Set([...(group?.summary.topics ?? []), ...sumOf.keys()]);
    return [...names]
      .map((topic) => ({ topic, lag: sumOf.get(topic)?.lag ?? 0, reading: readingOf.get(topic) }))
      .sort((a, b) => rank(a.reading?.health) - rank(b.reading?.health) || b.lag - a.lag || a.topic.localeCompare(b.topic));
  });
  const order = $derived(new Map(topics.map((x, i) => [x.topic, i])));
  // The topics of the grid of the lag, the most behind first, as the server says it (topics_by_lag of the list: the lag,
  // then the name): not the order above, which puts a topic in trouble first whatever its lag.
  const gridTopics = $derived([...topics].sort((a, b) => b.lag - a.lag || (a.topic < b.topic ? -1 : a.topic > b.topic ? 1 : 0)).map((x) => x.topic));
  // A topic with a position past the end of the log is not "up to date": its lag reads 0 and says nothing of the reading.
  const beyondTopics = $derived(new Set(positions.filter((p) => p.beyond_end).map((p) => p.topic)));
  const saidOf = (topic: string, r: GroupTopic | undefined): string => {
    const word = gravity(r, stopped);
    return beyondTopics.has(topic) && word === t('gravity.ok') ? t('gravity.beyondEnd') : word;
  };
  const beyondSaid = (topic: string, r: GroupTopic | undefined): boolean => beyondTopics.has(topic) && gravity(r, stopped) === t('gravity.ok');
  // The point of a topic: amber for one told "past the end", the colour of its health otherwise.
  const dotOf = (topic: string, r: GroupTopic | undefined, h: string): string => (beyondSaid(topic, r) ? 'warn' : h);
  // The filter is that of the topics and the members only: elsewhere it is ignored (what is typed stays, and takes effect again on return).
  const filterOn = $derived(view === 'topics' || view === 'members');
  const needle = $derived(filterOn ? q.trim().toLowerCase() : '');
  const kept = (topic: string) => !needle || topic.toLowerCase().includes(needle);
  // How many are told (the server lists the oldest 1000 and counts them all); with a filter, those of the topics kept.
  const staleCount = $derived(needle ? stalled.filter((s) => kept(s.topic)).length : (group?.summary.stalled_total ?? stalled.length));
  const shownTopics = $derived(topics.filter((x) => kept(x.topic)));
  const health = (topic: string) => readingOf.get(topic)?.health ?? 'none';

  $effect(() => {
    const next = needle;
    const timer = setTimeout(() => (serverQ = next), FILTER_DELAY_MS);
    return () => clearTimeout(timer);
  });

  // Positions of the topics kept that the page does not hold: the least behind.
  const matching = $derived(sums.reduce((n, s) => (kept(s.topic) ? n + s.partitions : n), 0));
  const listed = $derived(positions.reduce((n, p) => (kept(p.topic) ? n + 1 : n), 0));
  const partial = $derived(listed > 0 && matching > listed);
  const partialNote = $derived(tn('group.positionsPartial', listed, { total: num(matching) }));

  // By member, in one pass; the filter applies before the cut to the worst.
  const ofMember = $derived.by(() => {
    const by = new Map<string, Position[]>(members.map((m) => [m.id, []]));
    const rest: Position[] = [];
    for (const p of positions) {
      if (!kept(p.topic)) continue;
      const list = p.member ? by.get(p.member) : undefined;
      (list ?? rest).push(p);
    }
    return { by, rest };
  });
  // A share group is assigned by the broker, a streams group by tasks: a partition without a
  // member is not a hole there, so the zone is left out.
  const byPartition = $derived(group?.summary.type !== 'share' && group?.summary.type !== 'streams');
  const orphans = $derived(byPartition ? ofMember.rest : []);

  // --- a share group ---------------------------------------------------------------------
  // Why the broker did not give its lag (the whole group or one partition): then no number is shown, and never 0.
  const unreadable = $derived(share ? group?.summary.lag_unreadable : undefined);
  // The lag of a share group, undefined when none is known (not read, not yet sampled, or none in the series of the date): a dash, never 0.
  const shareLag = $derived(share && !unreadable ? group?.summary.lag : undefined);
  // What a view at a date holds of a topic of a share group: the lag of its series, when it has one (no partition is kept).
  const keptLagOf = (topic: string) => {
    const s = sumOf.get(topic);
    return s && !s.lag_unreadable && !readingOf.get(topic)?.lag_unreadable && !unreadable ? s.lag : undefined;
  };
  // None known when the lag was not read (no partition was listed).
  const sharePartitions = $derived(group?.summary.partitions || group?.positions_total || undefined);
  // Its partitions as the broker counts them, by topic then partition; the most behind only past MAX_ROWS.
  const shareRows = $derived.by(() => {
    if (!share) return { rows: [] as Position[], cut: 0 };
    const keptRows = positions.filter((p) => kept(p.topic));
    const cutRows = keptRows.length > MAX_ROWS ? [...keptRows].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, MAX_ROWS) : keptRows;
    const rows = [...cutRows].sort((a, b) => (order.get(a.topic) ?? 0) - (order.get(b.topic) ?? 0) || a.topic.localeCompare(b.topic) || a.partition - b.partition);
    return { rows, cut: keptRows.length - cutRows.length };
  });
  // A lag that was not read has no partition to list: the topics it reads, with dashes.
  const shareTopicsOnly = $derived(share && !positions.length ? topics.filter((x) => kept(x.topic)).map((x) => x.topic) : []);
  const causeOf = (topic: string) => lagCause(readingOf.get(topic)?.lag_unreadable ?? unreadable ?? '');
  /** The partitions of the members, as the broker assigned them. */
  const assignedCount = (a: Record<string, number[]> | undefined) => Object.values(a ?? {}).reduce((n, ps) => n + ps.length, 0);
  // A group of hundreds of members (Connect, Streams) would draw hundreds of
  // sections of bars: the most behind only, the filter reaching the others.
  const MAX_MEMBERS = 50;
  const shownMembers = $derived(
    members
      .map((m) => ({ m, lag: sum(ofMember.by.get(m.id) ?? []) }))
      .sort((a, b) => b.lag - a.lag || a.m.id.localeCompare(b.m.id))
      .slice(0, MAX_MEMBERS)
      .map((x) => x.m),
  );

  // By topic, worst first, the partitions in order; only the worst when there are too many.
  function byTopic(rows: Position[]) {
    const cut = rows.length > MAX_ROWS ? [...rows].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, MAX_ROWS) : rows;
    const by = new Map<string, Position[]>();
    for (const p of cut) {
      if (!by.has(p.topic)) by.set(p.topic, []);
      by.get(p.topic)?.push(p);
    }
    return [...by]
      .sort(([a], [b]) => (order.get(a) ?? 0) - (order.get(b) ?? 0))
      .map(([topic, list]) => ({ topic, rows: list.sort((a, b) => a.partition - b.partition) }));
  }

  const stuckIn = (rows: Position[]) => rows.filter((p) => stallOf.has(`${p.topic}/${p.partition}`)).length;
  const sum = (rows: Position[]) => rows.reduce((n, p) => n + (p.lag ?? 0), 0);
  const assigned = (a: Record<string, number[]> | undefined) => Object.entries(a ?? {}).sort(([x], [y]) => x.localeCompare(y));
  // The positions of a topic, from the page that the group holds: the most behind only past MAX_ROWS, by partition.
  const rowsOf = $derived.by(() => {
    const by = new Map<string, Position[]>();
    for (const p of positions) by.set(p.topic, [...(by.get(p.topic) ?? []), p]);
    return by;
  });
  const partsOf = (topic: string): Position[] => {
    const rows = rowsOf.get(topic) ?? [];
    const cut = rows.length > MAX_ROWS ? [...rows].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, MAX_ROWS) : rows;
    return [...cut].sort((a, b) => a.partition - b.partition);
  };
  const partRow = $derived(partPicked ? (rowsOf.get(partPicked.topic) ?? []).find((p) => p.partition === partPicked!.partition) : undefined);
  const partSheet = $derived(!share && ((view === 'topics' && (sub === 'treemap' || (sub === 'map' && form === 'map'))) || (view === 'members' && sub === 'chain')) && partPicked && partRow ? partPicked : null);
  const memberSheet = $derived(view === 'members' && !share && memberPicked ? (members.find((m) => m.id === memberPicked) ?? null) : null);
  const clientOf = $derived(new Map(members.map((m) => [m.id, m.client_id])));
  // The mean read rate of the period of the band, by topic (one column of `grid` over the whole period, for the pairs group|topic) and for the
  // whole group (their sum): what a lag is converted at when the group has no usual (lib/lagtime.ts). Read once for a group and a period, for the
  // tabs that convert, 200 pairs a call.
  const periodKey = $derived(`${cluster}|${name}|${at}|${win}`);
  let periodRates = $state.raw<{ key: string; topics: Map<string, number> } | null>(null);
  const periodPoll = new Poll();
  const topicNames = $derived(topics.map((x) => x.topic).join('\n'));
  $effect(() => {
    const [c, n, d, w, key, v, names] = [cluster, name, at, win, periodKey, view, topicNames];
    if ((v !== 'topics' && v !== 'members') || share || !names) return;
    // Already read for this group and this period.
    if (untrack(() => periodRates?.key) === key) return;
    untrack(() => {
      periodPoll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const keys = names.split('\n').map((x) => `${n}|${x}`);
          const chunks = Array.from({ length: Math.ceil(keys.length / 200) }, (_, i) => keys.slice(i * 200, (i + 1) * 200));
          const grids = await Promise.all(chunks.map((ks) => api.grid(c, 'group_commit', { keys: ks }, to - windowMs(w), to, 1, d, signal)));
          if (signal.aborted) return;
          const means = new Map<string, number>();
          for (const g of grids)
            for (const r of g.rows) if (r.cells[0] !== null && r.cells[0] !== undefined) means.set(r.key.slice(n.length + 1), r.cells[0]);
          periodRates = { key, topics: means };
        },
        false,
      );
    });
    return () => periodPoll.stop();
  });
  const periodMeans = $derived(periodRates?.key === periodKey ? periodRates.topics : null);
  const groupMean = $derived(periodMeans ? [...periodMeans.values()].reduce((a, b) => a + b, 0) : undefined);
  // The usual of the group, served live only, and what each topic is of what the group reads: over every topic, whatever the filter of the page.
  const usualRead = $derived(at === undefined ? group?.summary.usual : undefined);
  const topicStats = $derived.by(() => {
    const rates = new Map(topics.map((x) => [x.topic, sumOf.get(x.topic)?.rate ?? x.reading?.rate ?? 0]));
    const total = [...rates.values()].reduce((a, b) => a + b, 0);
    return new Map(
      topics.map((x) => {
        const rate = rates.get(x.topic) ?? 0;
        const part = total > 0 ? rate / total : undefined;
        const ref = readRef({ usual: part === undefined ? undefined : usualRead, share: part, period: periodMeans?.get(x.topic) });
        return [x.topic, { rate, share: part, period: periodMeans?.get(x.topic), ref, secs: x.lag === 0 ? 0 : lagSeconds(x.lag, ref?.rate) }] as const;
      }),
    );
  });

  // What each member reads and lags, from the page of positions (the most behind of the group: « partial » when it is not the whole): its lag,
  // what it reads (msg/s), its partitions, and its lag in time, converted as the topics are (the usual of the group shared in proportion to what
  // each member reads, its own rate when there is no usual).
  const memberStats = $derived.by(() => {
    const list = members.map((m) => {
      const rows = ofMember.by.get(m.id) ?? [];
      const rates = rows.filter((p) => (p.rate ?? 0) > 0).sort((a, b) => (b.rate ?? 0) - (a.rate ?? 0));
      return { id: m.id, name: m.client_id, host: m.client_host.replace(/^\//, ''), leader: group?.roles?.leader?.member === m.id, lag: sum(rows), rate: rows.reduce((n, p) => n + (p.rate ?? 0), 0), partitions: rows.length || assignedCount(m.assigned), rates: rates.slice(0, 8).map((p) => ({ label: `${p.topic}/${p.partition}`, rate: p.rate ?? 0 })) };
    });
    const total = list.reduce((n, x) => n + x.rate, 0);
    const usual = at === undefined ? group?.summary.usual : undefined;
    return list.map((x) => {
      const share = total > 0 ? x.rate / total : undefined;
      // Without a usual, the mean read rate of the period of the group, shared among its members in proportion to what each reads.
      const ref = readRef({ usual: share === undefined ? undefined : usual, share, period: groupMean !== undefined && share !== undefined ? groupMean * share : undefined });
      const secs = x.lag === 0 ? 0 : lagSeconds(x.lag, ref?.rate);
      const cls = secs === null ? null : x.lag === 0 ? 'a0' : delayScale(ref!.rate).cls(x.lag);
      return { ...x, share, period: groupMean !== undefined && share !== undefined ? groupMean * share : undefined, ref, secs, cls };
    });
  });
  // A position past the end of its log has a lag of 0 and a distance past it: a lag of 0 beside it would say « up to date ».
  const beyondOf = (rows: Position[]) => rows.reduce((n, p) => n + (p.beyond_end ?? 0), 0);
  const lagWords = (lag: number, rows: Position[]) => (lag === 0 && beyondOf(rows) > 0 ? t('group.beyondBy', { n: num(beyondOf(rows)) }) : tn('flow.lag', lag));
  // In time, the topics whose partitions are open.
  let openTime = $state<string[]>([]);
  const toggleTime = (topic: string) => (openTime = openTime.includes(topic) ? openTime.filter((x) => x !== topic) : [...openTime, topic]);
  /** What the lag of a partition of a topic is in time: its lag at its share of what the group reads of the topic; null without a rate. */
  const partSeconds = (topic: string, lag: number | undefined): number | null => {
    const [ref, parts] = [topicStats.get(topic)?.ref, sumOf.get(topic)?.partitions ?? 0];
    return ref && parts > 0 ? lagSeconds(lag ?? 0, ref.rate / parts) : null;
  };

  // The rebalances of the period, as spans over the curves and the heatmap: the ones the events hold, and the one in progress when the state says it.
  const rebalanceHref = (rb?: number) => keep(`${base}/g/${enc(name)}`, { view: 'activity', rb: rb === undefined ? undefined : String(rb) });
  const openRebalance = $derived.by(() => {
    const going = at === undefined && isRebalancing(group?.group.state ?? '');
    if (!going) return undefined;
    // Since when is said only when a change of the period says it: no date is made up.
    const start = changes.filter((e) => e.type !== 'group_rebalanced' || !e.details.baseline).reduce((m, e) => Math.max(m, e.ts_lo), 0);
    const last = changes.find((e) => e.ts_lo === start);
    return { since: start || undefined, cause: last ? rebalanceCause(last) : t('group.cause.moved') };
  });
  const bands = $derived([...rebalanceBands(rebalanceEvents, openRebalance, (e) => rebalanceHref(e.id), rebalanceHref()), ...removedBands(removedEvents, () => ''), ...clientsBands(removedEvents, () => '')]);

  // --- export of the positions, as the page holds them --------------------------------------
  const exported = $derived(positions.filter((p) => kept(p.topic)));
  const exportFilters = $derived<Record<string, unknown>>({ group: name, topic: needle || undefined });
  const exportJob = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'group-positions',
      at: when,
      filters: exportFilters,
      format: format as 'csv' | 'json',
      items: () => exported.map((p) => ({ topic: p.topic, partition: p.partition, member: p.member ? (clientOf.get(p.member) ?? p.member) : '', commit: p.commit, end: p.end, lag: p.lag, beyond_end: p.beyond_end })),
    });

  // --- in time -----------------------------------------------------------------------------
  // The delay of each topic in time is its lag converted at the rate it is read at (lib/lagtime.ts); the age of the oldest unread, measured, is a
  // quantity of its own, said apart.
  const timed = $derived(
    shownTopics
      .map((x) => ({ ...x, stat: topicStats.get(x.topic) }))
      .sort((a, b) => rank(a.reading?.health) - rank(b.reading?.health) || (b.stat?.secs ?? -1) - (a.stat?.secs ?? -1) || b.lag - a.lag),
  );
  const span = $derived(roundDelay(Math.max(0, ...[...topicStats.values()].map((x) => x.secs ?? 0))));
  const at01 = (s: number) => Math.min(1, s / span);

  // --- actions ---------------------------------------------------------------------------
  const shut = $derived(closed(cluster, at));
  let acting = $state<OffsetsKind | null>(null);
  // The gestures on the group itself, beside the offsets: a new group made from it. One panel at a time.
  let making = $state<'fresh' | 'delete' | null>(null);
  const streams = $derived(group?.summary.type === 'streams');
  // The static member being removed (the panel is on the tab of the members), opened by its button or by ?remove=<instance> (the guide of a group that is active).
  let removing = $state<{ id: string; instance_id?: string; client_host: string } | null>(null);
  $effect(() => {
    const want = router.query.get('remove');
    if (topic !== undefined || !want || !group || !clusters.loaded) return;
    if (shut !== null) return router.set({ remove: null });
    const m = members.find((x) => x.instance_id === want);
    if (m) removing = m;
    router.set({ remove: null });
  });
  // A plan of the assistant on this group: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  // The topic is constant for an instance: with one, the crossing block holds the only listener of the plan.
  // svelte-ignore state_referenced_locally
  if (topic === undefined)
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (topic !== undefined || body.group !== name || share) return false;
      // A jump is made on one partition of one topic: it opens on the page of that crossing, where its form is.
      if (kind === 'offsets.skip') {
        if (shut !== null) return true;
        const id = router.query.get('plan');
        const topic = body.parts?.length === 1 ? body.parts[0].topic : '';
        if (id && topic) router.go(href(crossing(cluster, name, topic), { plan: id }), true);
        return false;
      }
      // Shut gestures (past date, reader, closed cluster): the plan leaves the address and nothing opens.
      if (shut !== null) return true;
      // The gestures on the group itself: its deletion, and the removal of a static member, each in its panel (the person confirms there).
      if (kind === 'group.delete') {
        making = 'delete';
        return true;
      }
      if (kind === 'group.remove_member') {
        const m = members.find((x) => x.instance_id === body.instance);
        if (!m) return false;
        removing = m;
        return true;
      }
      // A new group made from this one: the form of the new group, filled.
      if (kind === 'offsets.reset' && body.fresh) {
        initial = body;
        making = 'fresh';
        return true;
      }
      if (kind !== 'offsets.reset') return false;
      initial = body;
      acting = 'reset';
      return true;
    },
    // The members are those of the reading: a removal looks its member up among them, so the plan waits for the first one.
    () => clusters.loaded && (!!group || poll.status === 'notfound'),
  );
  // The partitions the group does not move on, `topic/partition`: the scope of a reset rings them.
  const stuckPartitions = $derived(new Set((group?.summary.blocked ?? []).flatMap((b) => [b.partition, ...(b.others ?? [])].map((p) => `${b.topic}/${p}`))));
  const kinds: { kind: OffsetsKind; icon: string; label: Key; testid: string; danger?: boolean }[] = [
    { kind: 'reset', testid: 'group-action-reset', icon: 'move', label: 'action.reset' },
    { kind: 'align', testid: 'group-action-align', icon: 'path', label: 'action.align' },
    { kind: 'delete', testid: 'group-action-delete', icon: 'trash', label: 'action.offsetsDelete', danger: true },
    { kind: 'clean', testid: 'group-action-clean', icon: 'trash', label: 'action.clean', danger: true },
  ];
  const items = $derived<ActionItem[]>(
    topic === undefined && shut === null && !share
      ? [
          ...kinds.map((a) => ({
            id: a.kind,
            libelle: t(a.label),
            danger: a.danger,
            presse: acting === a.kind,
            onclick: () => ((initial = undefined), (making = null), (acting = acting === a.kind ? null : a.kind)),
            testid: a.testid,
            icone: a.icon,
          })),
          ...(streams
            ? []
            : [
                { id: 'fresh', libelle: t('action.fresh'), presse: making === 'fresh', onclick: () => ((initial = undefined), (acting = null), (making = making === 'fresh' ? null : 'fresh')), testid: 'group-action-fresh', icone: 'group' },
                { id: 'group-delete', libelle: t('action.groupDelete'), danger: true, presse: making === 'delete', onclick: () => ((initial = undefined), (acting = null), (making = making === 'delete' ? null : 'delete')), testid: 'group-action-group-delete', icone: 'trash' },
              ]),
        ]
      : [],
  );
</script>

{#snippet memberLink(id: string)}
  {' '}<a href={keep(`${base}/g/${enc(name)}`, { view: 'members', member: id })} data-testid="group-advice-member-link" data-member={id}><CurveIcon name="people" size={12} testid="group-advice-member-icon" /> {t('group.advice.memberLink')} ↗</a>
{/snippet}

{#snippet title()}
  <h1 class="name" title={name}><Icon name="group" size={20} /> <span>{name}</span></h1>
{/snippet}

{#snippet bar()}
  <ActionBar items={topic !== undefined ? (barre?.items ?? []) : items}>
    {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'group', name }} photo={() => groupPhoto(group!, cluster, photoSay, num, stateWord, { filter: serverQ.trim(), when: timeOfDay })} host={noteHost} onposted={() => marks.read.reload()} />{/if}
    {#if shut === 'past' && !share}
      <span class="muted past" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  {#if topic === undefined && !share && (view === 'members' || view === 'topics') && exported.length}
    <ExportButton
      {cluster}
      view="group-positions"
      title={t('export.title.positions')}
      {at}
      filters={exportFilters}
      formats={[{ id: 'csv' }, { id: 'json' }]}
      start={exportJob}
      probe={async () => exported.length}
      rows={{ label: t('export.positions'), text: (n) => (n === undefined ? '' : tn('export.positions', n)) }}
      what={t('export.what.positions')}
      compact />
  {/if}
  </ActionBar>
{/snippet}

{#snippet panes()}
  <PanelTabs items={views.map((v) => ({ id: v, titre: t(`group.view.${v}` as Key), href: viewHref(v), testid: `group-view-${v}` }))} courant={view} />
{/snippet}

{#snippet side()}
  {#if skNode}
    <SankeyDetail
      node={skNode}
      machineHref={keep(`${base}/g/${enc(name)}`, { view: 'members', sub: 'machines' })}
      topicHref={keep(`${base}/t/${enc('name' in skNode ? skNode.name : '')}`)}
      lagHref={keep(`${base}/g/${enc(name)}`, { view: 'topics' })}
      onclose={() => (skPicked = null)} />
  {:else if nodeSheet}
    <FlowPanel {...nodeSheet} onclose={() => (nodePicked = null)} />
  {:else if memberSheet}
    {@const held = assigned(memberSheet.assigned)}
    {@const heldRows = ofMember.by.get(memberSheet.id) ?? []}
    <MemberDetail
      member={memberSheet}
      {held}
      lag={lagWords(sum(heldRows), heldRows)}
      leader={group?.roles?.leader?.member === memberSheet.id}
      timeouts={group?.timeouts?.[memberSheet.id]}
      machineHref={keep(`${base}/g/${enc(name)}`, { view: 'members', sub: 'machines' })}
      removeHref={memberSheet.instance_id && shut === null && !streams && !share ? keep(`${base}/g/${enc(name)}`, { view: 'members', sub: 'balance', remove: memberSheet.instance_id }) : undefined}
      target={at === undefined && group ? groupTarget(group.group)?.members.find((x) => x.id === memberSheet.id) : undefined}
      epoch={at === undefined && group ? groupTarget(group.group)?.epoch : undefined}
      nameOf={(id) => members.find((x) => x.id === id)?.client_id ?? id}
      {holders}
      holdersBy={holdersBy}
      isNew={!!group && !group.clients?.unread && !group.clients?.churning && !!group.clients?.new?.includes(clientName(memberSheet.client_id))}
      newSince={group?.clients?.since_ms !== undefined ? dateTime(group.clients.since_ms) : undefined}
      stuck={stuckIn(heldRows)}
      onclose={() => (memberPicked = null)} />
  {:else if partSheet}
    {@const holderMember = partRow?.member ? members.find((m) => m.id === partRow.member) : undefined}
    <GroupPartDetail
      topic={partSheet.topic}
      row={partRow!}
      seconds={partSeconds(partSheet.topic, partRow?.lag)}
      arrival={partRow ? arrivalOf(partRow, rowsOf.get(partSheet.topic) ?? []) : undefined}
      member={holderMember}
      leader={!!holderMember && group?.roles?.leader?.member === holderMember.id}
      timeouts={holderMember ? group?.timeouts?.[holderMember.id] : undefined}
      {ago}
      crossingHref={keep(crossing(cluster, name, partSheet.topic))}
      topicHref={keep(`${base}/t/${enc(partSheet.topic)}`)}
      membersHref={keep(`${base}/g/${enc(name)}`, { view: 'members' })}
      onclose={() => (partPicked = null)} />
  {/if}
{/snippet}

{#snippet flowSection()}
    <section class="panel zone" aria-label={t('miniflow.groupTitle')} data-testid="group-flow-view" data-anchor="flow">
      <header>
        <h2>{t('miniflow.groupTitle')}</h2>
        <span class="spacer"></span>
        <!-- A shortcut to another axis: the pictogram of the tab it leads to, and the arrow. -->
        <a data-go class="act" href={keep(`${base}/flow`, { group: name, members: '1' })} data-testid="group-flow"><Icon name="flows" size={14} /> {t('group.openFlow')}</a>
      </header>
      <div class="row subbar"><Blocks label={t('group.sk.block')} choices={flowChoices} value={flowBlock} onchange={(v) => (flowBlock = v)} name="group-flow-block" bare /></div>
      {#if flowBlock === 'machines'}
        {#if sankey}<GroupSankey {sankey} picked={skPicked} onpick={(id) => (skPicked = skPicked === id ? null : id)} />{:else}<p class="muted loading">{t('common.loading')}</p>{/if}
      {:else}
        <ScopedFlow bind:this={scoped} {cluster} {base} {keep} scope={{ group: name }} {at} {win} testid="group-flowchart" panel={false} bind:selected={nodePicked} />
      {/if}
    </section>
{/snippet}

<Screen id={screenId} {fil} aide={topic !== undefined ? t('pagehelp.crossing') : undefined} {etat} titre={title} actions={group ? bar : undefined} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !group) ? undefined : panes} droite={group && ((view === 'description' && (skNode || nodeSheet)) || partSheet || memberSheet) ? side : undefined}>
{@render banners?.()}
{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="group-unknown">{t('group.unknown', { name })}</div>
  {#if at === undefined}<p class="muted small" data-testid="group-gone-note">{t('note.groupGone', { name })} {t('note.gone')}</p>{/if}
  <!-- A new group prepared by the assistant does not exist yet: its page is where its form is. -->
  {#if topic === undefined && making === 'fresh' && initial?.fresh}
    <NewGroupAction {cluster} group={initial.source ?? name} topics={initial.topics ?? []} {initial} onclose={() => ((making = null), (initial = undefined))} />
  {/if}
{:else if poll.status === 'nodata' && !group}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if !group}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  <div class="row head">
    <span class="pill {beyondGroup ? 'warn' : level === 'mute' ? 'none' : level}" data-testid="group-state" data-state={level === 'mute' ? 'none' : level} use:tip={stateTip(group.summary.state, leaderName)}><i></i>{stateWord(group.summary.state)}</span>
    <GroupType type={group.summary.type} protocol={group.summary.protocol} />
    {#if group.group.type === 'consumer' && group.group.epoch !== undefined}<span class="badge" data-testid="group-epoch">{t('group.target.epoch', { epoch: group.group.epoch })}</span>{/if}
    {#if manual}
      <span class="badge" data-testid="group-manual">{t('group.manual')}</span>
      {#if activity === 'unknown'}
        <span class="badge" data-testid="group-activity" data-activity="unknown">{t('group.manual.badge.unknown')}</span>
      {:else if activity === 'inactive' && !group.summary.indiscernible}
        <!-- Stopped, or stuck, or committing rarely, and nothing tells which: the verdict says "unknown", not a red badge. -->
        <span class="badge bad" data-testid="group-activity" data-activity="inactive">{t('group.manual.badge.stopped')}</span>
      {:else if activity === 'active' && !fromStream}
        <span class="badge ok" data-testid="group-activity" data-activity="active">{t('group.manual.badge.activePositions')}</span>
      {/if}
    {/if}
    {#if group.summary.team}<TeamBadge team={group.summary.team} href={keep(`${base}/org`, { tab: 'groups', team: group.summary.team })} testid="group-team" />{/if}
    <CriticalMark
      {cluster}
      kind="group"
      {name}
      critical={group.summary.critical === true}
      editable={clusters.operates(cluster) && at === undefined}
      onchanged={(v) => {
        if (group) group = { ...group, summary: { ...group.summary, critical: v || undefined } };
      }}
    />
    <span class="spacer"></span>
    <a data-go class="act" href={keep(`${base}/flow`, { group: name, view: 'physical' })} data-testid="group-flow-physical" title={t('flow.viewHelp')}
      ><Icon name="node" size={14} /> {t('group.flowPhysical')}</a
    >
  </div>
  <div bind:this={noteHost} data-testid="note-host"></div>

  <!-- With a topic open the crossing has its own tiles: the band of the group would double them and push the first screen past its budget of commands. -->
  {#snippet coordLost()}
  {#if group?.coord_lost}
    <div class="banner warn" role="status" data-testid="group-coord-lost">
      {t('group.coordLost', { since: timeOfDay(group.coord_lost.since, true), cause: (group.coord_lost.cause === 'aside' ? t('group.coordLost.aside') : t('group.coordLost.no_leader')), broker: group.coord_lost.broker ?? '?' })}
    </div>
  {/if}
  {/snippet}
  {#snippet blockedBanners(list: typeof upBlocked)}
    {#each list as b (b.topic)}
      {@const cross = `${base}/g/${enc(name)}/t/${enc(b.topic)}`}
      <div class="banner warn blocked" role="alert" data-testid="group-blocked" data-topic={b.topic} data-partition={b.partition}>
        <span data-testid="group-blocked-text">{t('group.blocked.text', { topic: b.topic, p: String(b.partition), since: b.since ? dateTime(b.since) : '', lag: num(b.lag ?? 0) })}</span>
        {#if b.others?.length}
          <!-- The other partitions of the topic that stand still: named, and taken by the same jump. -->
          <span data-testid="group-blocked-others" data-partitions={b.others.join(',')}>{tn('group.blocked.others', b.others.length, { list: b.others.join(', ') })}</span>
        {/if}
        {#if shut === null}
          <!-- Opens the preview of the jump only: nothing is written before the confirmation there. -->
          <button type="button" class="act" onclick={() => router.go(keep(cross, { ...crossP('partitions'), skip: [b.partition, ...(b.others ?? [])].join(',') }))} data-testid="group-blocked-skip">{b.others?.length ? tn('group.blocked.skipMany', b.others.length + 1) : t('group.blocked.skip')}</button>
        {/if}
        <a data-go class="act" href={keep(cross, crossP('partitions'))} data-testid="group-blocked-see">{t('group.blocked.see')}</a>
      </div>
    {/each}
  {/snippet}
  {#snippet verdictBlock()}
  {#if verdict && group}
    <div class="verdict {groupTone(group.summary)}" role="group" aria-label={t('verdict.label')} data-testid="group-verdict" data-verdict={verdict.name}>
      <span class="name" data-testid="group-verdict-name">{verdictWord(verdict.name)}</span>
      <div>
        <ul>
          {#each verdict.proofs as p, i (i)}
            <li data-testid="group-verdict-proof" data-code={p.code}>{proofText(p, group.at)}{#if p.code === 'hot_partition' && p.values?.member}
                {' '}<span data-testid="group-verdict-holder">{t('group.member.holder', { who: String(p.values.client_id || p.values.member), host: String(p.values.host ?? ''), rack: p.values.rack ? t('group.member.holderRack', { rack: String(p.values.rack) }) : '' })}</span>
                {' '}<a href={keep(`${base}/g/${enc(name)}`, { view: 'members', sub: 'machines' })} data-testid="group-verdict-holder-link"><CurveIcon name="machine" size={12} testid="group-verdict-holder-icon" /> {t('group.member.holderLink')} ↗</a>{/if}</li>
          {/each}
        </ul>
        {#if verdictSrc}<span class="src" data-testid="group-verdict-source" data-source={verdictSrc}>{t(`verdict.source.${verdictSrc}` as Key)}</span>{/if}
        {#if verdict.name === 'retention' && !retentionOpen}<a class="lnk" href={keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'trajectory' })} data-testid="group-verdict-retention">{t('retention.link')}</a>{/if}
      </div>
    </div>
  {/if}
  {/snippet}
  {#snippet manualBanners()}
    {#if activity === 'active'}
      <div class="banner" data-testid="group-manual-banner" data-kind={fromStream ? 'active' : 'active-positions'}>{t(fromStream ? 'group.manual.active' : 'group.manual.activePositions')}</div>
    {:else if activity === undefined}
      <!-- The banners "stopped", "indiscernible" and "unknown" of the v15 are proofs of the verdict now. -->
      {#if at === undefined}
        <div class="banner" data-testid="group-manual-banner" data-kind="pending">{t('group.manual.pending')}</div>
      {:else}
        <div class="banner" data-testid="group-manual-banner" data-kind="past">{t('group.manual.past')}</div>
      {/if}
    {/if}
  {/snippet}

  {#if filOn && group && hasAlerts}
    <div class="fil-alerts" data-testid="group-fil-alerts">
      {@render coordLost()}
      {@render blockedBanners(upBlocked)}
      {#if upVerdict}{@render verdictBlock()}{/if}
      <GroupRebalances rebalances={group.summary.rebalances} {base} now={group.at} part="banner" />
      {#if upManual}{@render manualBanners()}{/if}
    </div>
  {/if}
  {#if group && figures && filBand && (filOn || (!share && topic === undefined && view !== 'description' && view !== 'topics'))}
    <GroupIdentity identity={identityOf(group)} href={bandHref} />
    <FilBand band={filBand} {figures} target={at === undefined ? groupTarget(group.group) : null} balanceSerie={balanceSerie} href={bandHref} live={at === undefined} usual={group.summary.usual?.read} cap={level} pin={{ cluster, group: name }} />
  {/if}

  {#if filOn && group}<GroupFil {pins} onSpread={(s) => (balanceSerie = s)} {flow} {group} {name} {at} {cluster} {base} {keep} margin={filMargin} selected={router.query.get('lu') || null} />{/if}

  {#if view === head}
  {#if !filOn}{@render coordLost()}{/if}

  <!-- A share group has no Description: its roles and mentions stay at its head, as before (the others are in the Description). -->
  {#if share}
  <div class="summary-lines" data-testid="group-summary-lines">
    {#if group.roles}<GroupRoles roles={group.roles} {base} {keep} assignor={group.summary.protocol} />{/if}
    <ConnectorMentions {cluster} {base} group={name} row />
    {#if group.streams_app}<StreamMention {cluster} {base} {name} {at} {keep} row />{/if}
  </div>
  {/if}

  {/if}

  {#if view === head}
  <!-- A topic read whose crossing has a blocked verdict (the server judges it, as on the crossing): said at the top, with the way to the jump. -->
  {#if at === undefined && !filOn}{@render blockedBanners(group.summary.blocked ?? [])}{/if}

  {#if verdict && !(filOn && upVerdict) && (share || upVerdict)}{@render verdictBlock()}{/if}

  {/if}

  {#if view === head}
  {#if share}
    <div class="banner" data-testid="group-share-banner">{t('group.share.banner')}</div>
    {#if group.summary.lag_unreadable}
      <div class="banner warn" data-testid="group-share-unreadable">{t('group.share.unreadable', { cause: lagCause(group.summary.lag_unreadable) })}</div>
    {/if}
    <div class="panel strip" data-testid="group-share-strip">
      <div class="figure" data-testid="group-members-figure"><b>{num(members.length)}</b><span>{t('group.members')}</span></div>
      <div class="figure"><b>{num(group.summary.topics?.length ?? 0)}</b><span>{t('group.topics')}</span></div>
      <div class="figure" data-testid="group-share-partitions-figure"><b>{num(sharePartitions)}</b><span>{t('col.partitions')}</span></div>
      <div class="figure" class:warn={lag > 0} data-testid="group-share-lag" title={t('group.share.lagHelp')}>
        <b>{shareLag === undefined ? '—' : num(shareLag)}</b><span>{t('group.lag')}</span><small>{t('group.share.lagHelp')}</small>
      </div>
    </div>
  {/if}

  {/if}

  {#if manual && !filOn}{@render manualBanners()}{/if}

  {#if topic === undefined && making === 'fresh'}
    <NewGroupAction {cluster} group={name} topics={topics.map((x) => x.topic)} {initial} onclose={() => ((making = null), (initial = undefined))} />
  {/if}

  {#if topic === undefined && removing && removing.instance_id}
    {#key removing.id}
      <MemberRemoveAction {cluster} group={name} member={removing} onclose={() => (removing = null)} />
    {/key}
  {/if}

  {#if topic === undefined && making === 'delete'}
    <GroupDeleteAction
      {cluster}
      group={name}
      onkeep={(way) => {
        making = null;
        if (way === 'fresh') making = 'fresh';
        else {
          initial = { kind: 'offsets.reset', group: name, to: 'latest' };
          acting = 'reset';
        }
      }}
      onclose={() => (making = null)}
    />
  {/if}

  {#if topic === undefined && acting}
    {#key acting}
      <OffsetsAction
        {cluster}
        group={name}
        kind={acting}
        topics={topics.map((x) => x.topic)}
        stuck={stuckPartitions}
        {initial}
        onclose={() => {
          acting = null;
          initial = undefined;
        }}
      />
    {/key}
  {/if}

  <div class="row bar">
    <span class="spacer"></span>
    {#if shown !== 'history' && shown !== 'curves' && shown !== 'retention' && filterOn && topics.length > FILTER}
      <span class="muted small count" data-testid="group-shown">{tn('group.shown', shownTopics.length, { total: num(topics.length) })}</span>
      <input type="search" placeholder={t('group.filter')} aria-label={t('group.filter')} bind:value={q} data-testid="group-filter" />
    {/if}
  </div>

  {#snippet dot(h: string)}<i class="dot {h}" aria-hidden="true"></i>{/snippet}

  <!-- The lag of a position; past the end of the log it is a negative one, in amber, shown as it is (the sums keep 0). -->
  {#snippet lagOf(p: Position)}
    {#if p.beyond_end}<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <span class="beyond" tabindex="0" use:tip={t('group.beyondEnd')} data-testid="group-beyond">−{num(p.beyond_end)}</span>{:else}{num(p.lag ?? 0)}{/if}
  {/snippet}

  <!-- The words of the scale of the bars and of their colours; « up to date » is not said of a group past the end of its log. -->
  {#snippet legendLine()}
    <p class="muted small legend" data-testid="group-legend">
      {t('group.scale.help', { max: num(scale) })}
      {#if !beyondGroup || topics.some((x) => !beyondTopics.has(x.topic))}<span class="key">{@render dot('ok')} {t('group.legend.ok')}</span>{/if}
      {#if beyondGroup}<span class="key">{@render dot('warn')} {t('group.legend.beyond')}</span>{/if}
      <span class="key">{@render dot('warn')} {t('group.legend.warn')}</span>
      <span class="key">{@render dot('bad')} {t('group.legend.bad')}</span>
    </p>
  {/snippet}

  {#snippet bars(rows: Position[])}
    {#each byTopic(rows) as tp (tp.topic)}
      {@const h = health(tp.topic)}
      <h4 class={h} data-testid="group-bar-topic" data-health={h}>
        {@render dot(dotOf(tp.topic, readingOf.get(tp.topic), h))}<a href={keep(crossing(cluster, name, tp.topic))}>{tp.topic}</a>
        <span class="said" class:beyond-end={beyondSaid(tp.topic, readingOf.get(tp.topic))}>{saidOf(tp.topic, readingOf.get(tp.topic))}</span>
      </h4>
      <ol class="bars">
        {#each tp.rows as p (p.partition)}
          {@const st = stallOf.get(`${p.topic}/${p.partition}`)}
          <li data-testid="group-partition" class:stuck={!!st} data-stuck={!!st}>
            <span class="p">{p.partition}{#if p.leader !== undefined}<a class="pleader" href={`${base}/b/${p.leader}${brokerQuery}`} data-testid="group-partition-leader" data-broker={p.leader} title={leaderTipOf(p.leader)} aria-label={leaderTipOf(p.leader)}>b{p.leader}</a>{/if}</span>
            <span class="track"><i class={h} style:--w={(p.lag ?? 0) / scale}></i></span>
            <span class="v">{@render lagOf(p)}</span>
            {#if advCol}
              {@const at = p.last_advance ?? (st && !st.no_commit ? st.since : undefined)}
              <span class="adv" data-testid="group-advance">
                {#if st?.no_commit}{t('group.stuckNever', { since: timeOfDay(st.since) })}{:else}{at === undefined ? '—' : ago(at)}{#if st}{' · '}{t('group.stuckRow')}{/if}{/if}
              </span>
            {/if}
          </li>
        {/each}
      </ol>
    {/each}
    {#if rows.length > MAX_ROWS}<p class="muted small">{t('group.more', { n: num(rows.length - MAX_ROWS) })}</p>{/if}
  {/snippet}

  {#snippet rbTable(items?: Fact[], row?: Snippet<[Fact]>)}
    <GroupRebalanceList
      {cluster}
      {name}
      events={rebalanceEvents}
      cut={rebalanceEvents.length >= REBALANCES}
      now={at ?? Date.now()}
      topics={topics.map((x) => x.topic)}
      open={openRebalance}
      eager={group?.eager}
      selected={router.num('rb')}
      historyHref={keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'curves' })}
      flowHref={(when) => keep(`${base}/flow`, { group: name, at: String(when) })}
      {items}
      {row}
      bare={items !== undefined} />
  {/snippet}
  {#snippet rbSwitch()}
    <div class="row subbar"><ViewSwitch items={rbChoices} valeur={rbShown} onchange={(id) => router.set({ rbview: id === 'table' ? 'table' : null, rb: null })} /></div>
  {/snippet}
  {#snippet rbRibbon()}
    {#if group?.eager}<div class="banner" data-testid="group-eager">{eagerPhrase(name, group.eager)}</div>{/if}
    <RebalanceRibbon events={rebalanceEvents} from={(at ?? Date.now()) - windowMs(win)} to={at ?? Date.now()} open={openRebalance} now={at ?? Date.now()} cut={rebalanceEvents.length >= REBALANCES} href={(id) => (id === undefined ? undefined : rebalanceHref(id))} />
  {/snippet}
  {#snippet rebalanceList()}
    {@render rbSwitch()}
    {#if rbShown === 'ribbon'}{@render rbRibbon()}{:else}{@render rbTable()}{/if}
  {/snippet}
  <!-- The frieze of the Activity when the rebalances are read as lines: they take their place among the other facts by their dates. -->
  {#snippet frieze(items: Fact[], row: Snippet<[Fact]>)}{@render rbTable(items, row)}{/snippet}
  {#snippet curvesView()}
    {#if group}<History part="curves" {cluster} {base} {name} {at} {win} {share} {group} {marks} {bands} {changes} {commits} {gridTopics} {removedEvents} {rebalanceHref} />{/if}
  {/snippet}
  {#snippet momentsView()}
    <GroupMoments events={removedEvents} journal={(entry) => href(`${base}/journal`, { entry })} operates={clusters.operates(cluster)} />
  {/snippet}
  {#snippet heatmapView()}
    {#if group}<History part="heatmap" {cluster} {base} {name} {at} {win} {share} {group} {marks} {bands} {changes} {commits} {gridTopics} {removedEvents} {rebalanceHref} />{/if}
  {/snippet}
  {#snippet retentionView()}
    <GroupRetention data={corridor} all={allParts} onall={(v) => (allParts = v)} />
  {/snippet}
  <!-- With a topic open, its block sits right under the switch of the views of the group, the treemap of the group under it (human pass v34, point 4): the component of the topics is drawn twice around it (part). -->
  {#snippet topicsEl(part?: 'bar' | 'tree')}
    {#if group}<Topics by={router.query.get('by')} {part} {retentionView} {momentsView} {curvesView} {heatmapView} {cluster} {base} {name} {at} {keep} {group} {share} {topic} flow={crossFlow} {sub} {form} {subChoices} {setSub} {partial} {partialNote} {sharePartitions} {shareRows} {shareTopicsOnly} {causeOf} {keptLagOf} {assignedCount} {members} {shownTopics} {topics} {timed} {topicStats} {sumOf} {rowsOf} {partsOf} {partSeconds} {clientOf} {scale} {span} {at01} {openTime} {toggleTime} {ago} {dot} {saidOf} {lagWords} {partPicked} {pickPart} />{/if}
  {/snippet}
  {#snippet crossEl()}
    {#if topic !== undefined && blocPart}<Crossing {cluster} {base} group={name} {topic} {at} {keep} {register} bloc={{ part: blocPart }} onsub={(x) => router.set({ view: 'topics', sub: x })} bind:barre />{/if}
  {/snippet}
  {#if view === 'topics'}
    {#if !share && topic === undefined && group}<LagFigures {group} {name} {base} {at} {keep} {manual} {members} {lag} {beyondGroup} {behind} {catchup} {drain} {readOver} {slope} {slopeTone} {coincides} {retention} {stopped} {fromStream} {node} {verdictSrc} {shown} {ago} />{/if}
    {#if topic !== undefined && blocPart}{@render topicsEl('bar')}{:else}{@render topicsEl()}{/if}
  {:else if view === 'description' && group}
    <GroupDescription {group} href={bandHref} flow={flowSection} lu={router.query.get('lu')} settingsHref={keep(`${base}/g/${enc(name)}`, { view: 'access' })} {cluster} {base} {name} {at} {keep} />
  {:else if view === 'members'}
    {#if topic === undefined}
    <Members lagGrids={lagGrids} rebalances={exactRebalances(rebalanceEvents).map((e) => e.ts_hi / 1000)} {pickPart} {lag} {cluster} {base} {name} {at} {keep} {group} {manual} {share} {streams} {sub} {setSub} {partial} {partialNote} {memberStats} {committed} {matching} {staleCount} {stalledTopics} {showStamps} {ago} {lagOf} {advCol} {scale} {legendLine} {bars} {dot} {shownMembers} {ofMember} {holders} {holdersBy} {stuckIn} {sum} {lagWords} {assigned} {needle} {members} {positions} {orphans} {shownTopics} {topics} {dotOf} {saidOf} {beyondSaid} {rowsOf} {stopped} {memberPicked} {pickMember} />
    {/if}
  {:else if view === 'activity' && shown === 'history'}
    <div class="row subbar"><ViewSwitch items={actChoices} valeur={actSub} onchange={(id) => setActSub(id as 'events' | 'curves')} /></div>
    {#if topic === undefined}
    <History part="curves" {cluster} {base} {name} {at} {win} {share} {group} {marks} {bands} {changes} {commits} {gridTopics} {removedEvents} {rebalanceHref} />
    <History part="heatmap" {cluster} {base} {name} {at} {win} {share} {group} {marks} {bands} {changes} {commits} {gridTopics} {removedEvents} {rebalanceHref} />
    <History part="facts" {cluster} {base} {name} {at} {win} {share} {group} {marks} {bands} {changes} {commits} {gridTopics} {removedEvents} {rebalanceHref} />
    {/if}
  {:else if view === 'activity' && share}
    <div class="row subbar"><ViewSwitch items={actChoices} valeur={actSub} onchange={(id) => setActSub(id as 'events' | 'curves')} /></div>
    {#if topic === undefined}
    <Activity {cluster} kind="group" {name} {at} {win} before={Number(router.query.get('before')) || undefined} />
    {@render rebalanceList()}
    {/if}
  {:else if view === 'activity'}
    {#if topic === undefined}
    {#if group}<GroupRebalances rebalances={group.summary.rebalances} {base} now={group.at} part="banner" />{/if}
    <section class="actblock" data-testid="group-activity-block" aria-labelledby="group-activity-title">
      <header><h2 id="group-activity-title">{t('group.activity.title')}</h2><span class="muted small">{t('group.activity.sub')}</span>{#if group}<GroupRebalances rebalances={group.summary.rebalances} {base} now={group.at} part="inline" />{/if}</header>
      <Activity {cluster} kind="group" {name} {at} {win} before={Number(router.query.get('before')) || undefined} bind:items={chronicle} />
      {#snippet rbHead()}{@render rbSwitch()}{#if rbShown === 'ribbon'}{@render rbRibbon()}{/if}{/snippet}
      {#if group}<History part="facts" between={rbHead} {cluster} {base} {name} {at} {win} {share} {group} {marks} {bands} {changes} {commits} {gridTopics} {removedEvents} {rebalanceHref} rebalances={rbShown === 'table' ? rebalanceEvents : undefined} frieze={rbShown === 'table' ? frieze : undefined} {chronicle} />{:else}{@render rbHead()}{#if rbShown === 'table'}{@render rbTable()}{/if}{/if}
    </section>
    {/if}
  {:else if view === 'access'}
    <Access {cluster} {base} type="group" {name} dots act={shut === null && clusters.changesSecurity(cluster)} />
    {#if at === undefined}<GroupAlerts {cluster} {name} delay={behind?.hi} />{/if}
    <!-- Two shortcuts to other axes (v34, C4a.2): the positions are the table of the lag; the access of an open topic is on its own page. -->
    <p class="row shortcuts">
      <a href={keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'messages' })} data-testid="group-settings-positions"><CurveIcon name="messages" size={12} testid="group-settings-positions-icon" /> {t('group.settings.positions')} ↗</a>
      {#if topic !== undefined}<a href={keep(`${base}/t/${enc(topic)}`, { tab: 'config', view: 'access' })} data-testid="group-settings-topic-access"><CurveIcon name="lock" size={12} testid="group-settings-topic-access-icon" /> {t('group.settings.topicAccess')} ↗</a>{/if}
    </p>
  {/if}
  <!-- The block of the topic open, mounted once whatever the tab (its data, its forms and its trends survive a change of tab): under the switch of the views of the group in the lag, the treemap of the group under it (human pass v34, point 4). -->
  {#if topic !== undefined && blocPart}{@render crossEl()}{#if view === 'topics'}{@render topicsEl('tree')}{/if}{/if}
{/if}
</Screen>

<style>
  .actblock {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .actblock > header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .actblock h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .head {
    margin-bottom: var(--s2);
  }
  /* A long name is cut by an ellipsis on one line (said whole in its title): the bar of the title never wraps. */
  h1.name {
    margin: 0;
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
  .past {
    font-size: var(--t1);
  }
  .bar {
    gap: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  /* A bar with neither count nor filter holds nothing: no row, no margin (the 64 px tiles of the band took the 10 px that Activité had to spare at 1440 x 900). */
  .bar:not(:has(.count, input)) {
    display: none;
  }
  /* The band is spaced by the smallest step of the charter: Activité holds in 1440 x 900 under the two rows of 64 px tiles. */
  :global(div.band[data-testid='group-summary-band']) {
    margin-bottom: var(--s1);
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .bar input {
    width: 16rem;
  }
  .count {
    font-variant-numeric: tabular-nums;
  }
  /* A curve is as wide as its comparison blocks need to stand on one line (about 33 rem, the root being 14 px): as many columns as fit, all of one width. */
  .curves {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(33rem, 1fr));
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  @media (max-width: 800px) {
    .curves {
      grid-template-columns: minmax(0, 1fr);
    }}
  .change {
    margin: 0;
    font-size: var(--t1);
  }
  .when {
    font-variant-numeric: tabular-nums;
  }
  /* The state of Kafka in words, what it means for the delay in colour. */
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
  .pill.bad i {
    background: var(--bad);
  }
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s5);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .figure small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .badge.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .badge.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .badge.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .banner.blocked {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  .figure.slope {
    flex: 0 1 17rem;
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  h4 {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    margin: var(--s1) 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  h4 a {
    word-break: break-all;
  }
  .said {
    font-weight: 500;
    color: var(--muted);
  }
  .warn .said {
    color: var(--warn-ink);
  }
  .bad .said {
    color: var(--bad-ink);
  }
  .said.beyond-end {
    color: var(--warn-ink);
  }
  .dot {
    flex: none;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    background: var(--role-follower);
  }
  .dot.ok {
    background: var(--ok);
  }
  .dot.warn {
    background: var(--warn);
  }
  .dot.bad {
    background: var(--bad);
  }
  .main {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  /* The scale of the bars, in view while the members scroll by. */
  .scale {
    position: sticky;
    top: var(--sticky-top);
    z-index: 1;
    display: grid;
    grid-template-columns: 2.4rem minmax(0, 1fr) 5.5rem;
    gap: var(--s2);
    align-items: end;
    padding: var(--s1) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
    background: var(--bg);
  }
  .scale .v {
    text-align: right;
  }
  /* The column of the last advances: wider rows, the frozen partitions in amber. */
  .adv .scale,
  .scale .adv {
    text-align: left;
  }
  .bars li .adv {
    white-space: nowrap;
  }
  .bars li.stuck {
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
  .bars li.stuck .adv {
    color: var(--warn-ink);
    font-weight: 600;
  }
  /* The verdict: one word in the colour of its gravity, what decided it beside. */
  .verdict {
    display: flex;
    gap: var(--s3);
    align-items: flex-start;
    padding: var(--s2) var(--s3);
    margin: 0 0 var(--s2);
    border-radius: var(--r2);
    border: 1px solid var(--border);
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .verdict.bad {
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    box-shadow: var(--shadow), inset 4px 0 0 var(--bad);
  }
  .verdict.warn {
    border-color: color-mix(in srgb, var(--warn) 60%, transparent);
    box-shadow: var(--shadow), inset 4px 0 0 var(--warn);
  }
  .verdict.ok {
    box-shadow: var(--shadow), inset 4px 0 0 var(--ok);
  }
  .verdict .name {
    font-weight: 600;
    font-size: var(--t3);
    white-space: nowrap;
  }
  .verdict.bad .name {
    color: var(--bad-ink);
  }
  .verdict.warn .name {
    color: var(--warn-ink);
  }
  .verdict.ok .name {
    color: var(--ok-ink);
  }
  .verdict ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  /* One proof alone is the sentence of the verdict, not a list: no bullet. */
  .verdict ul:has(> li:only-child) {
    list-style: none;
    padding-left: 0;
  }
  .verdict .src {
    font-size: var(--t1);
    color: var(--muted);
  }
  .verdict .lnk {
    display: block;
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .axis {
    position: relative;
    height: 1.1rem;
    border-bottom: 1px solid var(--border-strong);
  }
  .axis i {
    position: absolute;
    bottom: 0.1rem;
    font-style: normal;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    transform: translateX(-50%);
  }
  .axis i:first-child {
    transform: none;
  }
  .axis i:last-child:not(:first-child) {
    transform: translateX(-100%);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin: calc(-1 * var(--s1)) 0 0;
    padding: 0 var(--s3);
  }
  .key {
    display: inline-flex;
    align-items: center;
  }
  .partial {
    margin: calc(-1 * var(--s1)) 0 0;
    padding: 0 var(--s3);
  }
  .host {
    font-size: var(--t1);
  }
  .total {
    font-size: var(--t1);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
  }
  .orphans {
    border-style: dashed;
    border-color: var(--warn);
  }
  .topic {
    display: grid;
    gap: 0;
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--tile-border);
  }
  .topic .name {
    display: inline-flex;
    align-items: center;
    font-weight: 500;
    color: var(--text);
    word-break: break-all;
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
  }
  .stop {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .bars {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .bars li {
    display: grid;
    grid-template-columns: 2.4rem minmax(0, 1fr) 5.5rem;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .p {
    color: var(--muted);
    text-align: right;
    white-space: nowrap;
  }
  .p .pleader {
    margin-left: var(--s1);
    font-size: var(--t1);
  }
  .track {
    position: relative;
    height: 10px;
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .track i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--role-follower);
    transition: transform 420ms var(--ease);
  }
  .track i.ok {
    background: var(--ok);
  }
  .track i.warn {
    background: var(--warn);
  }
  .track i.bad {
    background: var(--bad);
  }
  .v {
    text-align: right;
  }
  /* A position committed past the end of the log: its lag is negative, which is not "none". */
  .beyond {
    color: var(--warn-ink);
    font-weight: 600;
    cursor: help;
  }
  .delay {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .warn .delay {
    color: var(--warn-ink);
  }
  .bad .delay {
    color: var(--bad-ink);
  }
  .track.time {
    height: 12px;
  }
  /* Up to the low bound for sure, then up to the high one, lighter. */
  .track.time i.hi {
    left: calc(var(--from) * 100%);
    right: auto;
    width: 100%;
    opacity: 0.4;
  }
  .track.time i.hi.open {
    background-image: linear-gradient(90deg, transparent 50%, var(--surface) 100%);
  }
  .none {
    margin: 0;
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s1) 0 0;
  }
  .fil-alerts {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
</style>
