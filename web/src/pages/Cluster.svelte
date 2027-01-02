<script lang="ts">
  import { menuOuvert } from '../lib/menu';
  // The screens of a cluster: the band on top, then what is wrong and the
  // map, or the zoom on a rack, a machine or a broker. Date, filter and
  // simulation live in the address: every view is a permalink.
  import { setContext, tick, untrack } from 'svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import BrokerView from '../components/BrokerView.svelte';
  import Icon from '../components/Icon.svelte';
  import Foot from '../components/frame/Foot.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import SimBanner from '../components/SimBanner.svelte';
  import TimeBand from '../components/TimeBand.svelte';
  import { api, type FleetOperation, type Scope } from '../lib/api';
  import { BrokerHealth, layoutKey } from '../lib/brokerHealth.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { t, type Key } from '../lib/i18n';
  import { CLUSTER_CONTEXT, frameCounts, offreOf, type ClusterContext } from '../lib/frame.svelte';
  import { notice } from '../lib/notice.svelte';
  import { screenOf } from '../lib/tree';
  import { Player } from '../lib/player.svelte';
  import { Poll } from '../lib/poll.svelte';
  import { eachBroker, formatSim, parseSim, Reading } from '../lib/reading.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { crossingAddress } from '../lib/crossingAddress';
  import { keep, link } from '../lib/links';
  import Alerts from './Alerts.svelte';
  import Compare from './compare/Compare.svelte';
  import Events from './Events.svelte';
  import Flow from './flow/FlowPage.svelte';
  import Group from './Group.svelte';
  import Journal from './Journal.svelte';
  import Moves from './moves/Moves.svelte';
  import OperationStrip from '../components/operations/OperationStrip.svelte';
  import VersionsStrip from '../components/versions/VersionsStrip.svelte';
  import Operations from './Operations.svelte';
  import Versions from './versions/Versions.svelte';
  import Spread from './spread/Spread.svelte';
  import Approvals from './Approvals.svelte';
  import Menage from './Menage.svelte';
  import Checks from './checks/Board.svelte';
  import Replays from './Replays.svelte';
  import Messages from './Messages.svelte';
  import Teams from './teams/Board.svelte';
  import Notes from './notes/Board.svelte';
  import Racks from './Racks.svelte';
  import Topics from './topics/Board.svelte';
  import Groups from './groups/Board.svelte';
  import FamiliesBoard from './families/Board.svelte';
  import Connect from './Connect.svelte';
  import Schemas from './Schemas.svelte';
  import DashboardPage from '../components/dashboard/DashboardPage.svelte';
  import Security from './Security.svelte';
  import StreamApp from './StreamApp.svelte';
  import Connector from './Connector.svelte';
  import Streams from './Streams.svelte';
  import Topic from './Topic.svelte';

  let {
    view,
    cluster,
    rack,
    machine,
    broker,
    topic,
    group,
    app,
    connect,
    connector,
  }: {
    view: string;
    cluster: string;
    rack?: string;
    machine?: string;
    broker?: number;
    topic?: string;
    group?: string;
    /** An application of Kafka Streams, by the name of its group. */
    app?: string;
    /** One connector of one Kafka Connect cluster, by their names. */
    connect?: string;
    connector?: string;
  } = $props();

  // The reading of the screen of a broker. The home and the zooms (`Racks`) read their own and give it back (`onreading`): it feeds the
  // banners, the window of the replay and the crumbs below, through `read`.
  const reading = new Reading();
  let homeReading = $state.raw<Reading | null>(null);
  const read = $derived(view === 'broker' ? reading : homeReading);
  // The figures of the cards of the brokers: the map, and the bytes that `/brokers` adds, read once a minute.
  const health = new BrokerHealth(() => reading.map, () => clusters.diskTarget());

  const at = $derived(router.num('at'));
  const focusId = $derived(router.query.get('focus'));
  const simParam = $derived(router.query.get('sim'));
  // The problem in focus gives the replay its window (play).
  const issue = $derived(read?.issues?.items?.find((i) => i.id === focusId));
  const sim = $derived(parseSim(simParam));
  const info = $derived(clusters.byId(cluster));
  const base = $derived(`/c/${enc(cluster)}`);
  // The map and the issues are read on their screens only.
  // The count on the tab of the approvals comes with the summary of the cluster: read it again from time to time.
  const submits = $derived(!!info?.approval?.length);
  $effect(() => {
    if (!submits) return;
    const timer = setInterval(() => void clusters.load(), 20_000);
    return () => clearInterval(timer);
  });
  const onMap = $derived(view === 'cluster' || view === 'rack' || view === 'machine' || view === 'broker');
  // A gesture proposed by a remedy that is gone says so on every page of the cluster (the banner of `RemedyOrigin`), and its address is
  // consumed: the pages that prepare a plan have their own listener, this one takes none. The home, the rack and the machine are served
  // by `Racks`, which listens alone there (one form, opened once).
  preparedPlan(
    () => cluster,
    () => false,
    () => !(view === 'cluster' || view === 'rack' || view === 'machine'),
  );
  // What the last action said belongs to the cluster it was done on.
  const here = $derived(cluster);
  $effect(() => {
    void here;
    return () => {
      notice.clear();
    };
  });
  $effect(() => {
    const [c, d, s] = [cluster, at, parseSim(simParam)];
    if (view !== 'broker') return;
    return untrack(() => reading.watch(c, d, s));
  });

  // Booleans and keys derived: they change when something does, not at each reading of the map or of the summary of the cluster.
  const mapped = $derived(!!reading.map);
  const hasAgents = $derived(!!info?.agents);
  const layout = $derived(layoutKey(reading.map));
  // The figures of the cards are read for the screen of a broker only: the home and the zooms (`Racks`) read their own.
  const cardsShown = $derived(view === 'broker' && mapped);
  // At a date in the past each image of a replay asks for another: the readings wait for it to stop for a moment.
  const SETTLE_MS = 300;
  // The bytes of `/brokers` are live only; the CPU and the memory are read where the cluster has agents, for the brokers of the map: they
  // are read again when the brokers change (the map of another date).
  $effect(() => {
    const [c, d, agents] = [cluster, at, hasAgents];
    void layout;
    if (!cardsShown) {
      untrack(() => health.stop());
      return;
    }
    const timer = setTimeout(() => untrack(() => health.start(c, d, agents)), d === undefined ? 0 : SETTLE_MS);
    return () => clearTimeout(timer);
  });
  $effect(() => () => health.stop());

  // The operation declared and in progress, said at the top of every page of the cluster (not on its own tab, not on a past date).
  // Read with the same pace as the alerts: once a minute, from the engine alone.
  let declared = $state.raw<FleetOperation | null>(null);
  const declaredPoll = new Poll();
  $effect(() => {
    const c = cluster;
    untrack(() => {
      declared = null;
      declaredPoll.start(
        async (signal) => {
          const r = await api.operationCurrent(c, signal);
          if (!signal.aborted) declared = r.current;
        },
        true,
        60_000,
      );
    });
    return () => declaredPoll.stop();
  });
  // The count on the tab of the alerts: those under way, without the ones that are gone. Read once a minute, on every screen of the cluster.
  let alertCount = $state(0);
  // What the screens of the frame read of the cluster (Screen, line 2), and the alerts for the bar of the domains in the header.
  setContext<ClusterContext>(CLUSTER_CONTEXT, {
    get cluster() {
      return cluster;
    },
    get offre() {
      const o = offreOf(cluster);
      return { ...o, approvals: o.approvals || view === 'approvals' };
    },
    get alertCount() {
      return alertCount;
    },
    get pending() {
      return info?.pending_approvals;
    },
  });
  $effect(() => {
    frameCounts.alertCount = alertCount;
    return () => (frameCounts.alertCount = 0);
  });
  // A former address of a group read on one topic: the page of the group answers it, filtered; no entry of the history.
  $effect(() => {
    if (view !== 'group' || group === undefined || topic === undefined) return;
    const to = href(`/c/${enc(cluster)}/g/${enc(group)}`, crossingAddress(topic, router.query));
    untrack(() => router.go(to, true));
  });
  const alertPoll = new Poll();
  $effect(() => {
    const c = cluster;
    untrack(() => {
      alertCount = 0;
      alertPoll.start(
        async (signal) => {
          const r = await api.alerts(c, signal);
          if (!signal.aborted) alertCount = r.summary?.open ?? (r.items ?? []).filter((a) => !a.gone).length;
        },
        true,
        60_000,
      );
    });
    return () => alertPoll.stop();
  });

  function simulate(scope: Scope, name: string) {
    router.set({ sim: formatSim({ scope, name }), focus: null }, false);
  }

  function leaveSim() {
    router.set({ sim: null }, false);
  }

  // The home and the zooms (`Racks`) have their own Escape; this one is the broker's.
  function keydown(e: KeyboardEvent) {
    if (view === 'broker' && e.key === 'Escape' && !e.defaultPrevented && !menuOuvert() && simParam) leaveSim();
  }

  // --- zoom ----------------------------------------------------------------------------
  const route = $derived(view);
  const flowFamily = $derived(router.query.get('family') ?? undefined);
  const flowTopic = $derived(router.query.get('topic') ?? undefined);
  const flowGroup = $derived(router.query.get('group') ?? undefined);
  const flowGroupFamily = $derived(router.query.get('group_family') ?? undefined);
  const zoomedFlow = $derived(view === 'flow' && !!(flowFamily || flowTopic || flowGroup || flowGroupFamily));
  // The table of the tree says which screen this is; a first-level view is an entry of the menu (the journal and a zoomed flow are not).
  const screen = $derived(screenOf(view, router.query, router.route.params));
  const topLevel = $derived(!!screen?.menu && screen.id !== 'journal' && !zoomedFlow);
  const place = $derived.by(() => {
    const map = read?.map;
    let atRack: string | undefined;
    let host: string | undefined;
    if (machine !== undefined) host = machine;
    if (rack !== undefined) atRack = rack;
    if (map)
      eachBroker(map, (b, m, r) => {
        if (b.id === broker) [atRack, host] = [r, m];
        if (m === machine) atRack = r;
      });
    return { rack: atRack, host };
  });
  // The tabs of a topic that show one partition: the one shown is in the path.
  const topicTab = $derived(router.query.get('tab') ?? '');
  // The six panes of lot D: history and curves are views of « Activité » (decision 1).
  const topicView = $derived(router.query.get('view') ?? '');
  const onPartition = $derived(view === 'topic' && (['messages', 'history', 'curves'].includes(topicTab) || (topicTab === 'activity' && ['history', 'curves'].includes(topicView))));
  const partition = $derived(onPartition ? router.num('partition') : undefined);
  // The kind of each object named in the path, written before its name.
  const kind = (k: 'group' | 'topic' | 'family' | 'groupFamily' | 'partition' | 'broker' | 'host' | 'rack' | 'application' | 'connector') => t(`crumbs.type.${k}`);
  const fullTrail = $derived.by(() => {
    // `lvl`: a level that lines 1 and 2 already say (the cluster, the list); it leaves the trail.
    const out: { label: string; href: string; type?: string; lvl?: true }[] = [{ label: info?.name ?? cluster, href: onMap ? link(base) : keep(base), lvl: true }];
    if (view === 'flow') {
      // Back up the flow, its level, its view, the detail of the consumers, the unit of the lag and its search stay.
      const q = router.query;
      const same = { level: q.get('level') ?? undefined, view: q.get('view') ?? undefined, members: q.get('members') ?? undefined, lag: q.get('lag') ?? undefined, q: q.get('q') ?? undefined };
      out.push({ label: t('tab.flow'), href: keep(`${base}/flow`, same) });
      const inside = { ...same, broker: q.get('broker') ?? undefined };
      if (flowTopic || flowGroup) {
        if (flowFamily) out.push({ label: flowFamily, type: kind('family'), href: keep(`${base}/flow`, { family: flowFamily, ...inside }) });
        if (flowGroupFamily) out.push({ label: flowGroupFamily, type: kind('groupFamily'), href: keep(`${base}/flow`, { group_family: flowGroupFamily, ...inside }) });
      }
      return out;
    }
    if (view === 'compare') {
      // Line 2 of the comparison does not carry the journal: its level stays in the trail.
      out.push({ label: t('tab.events'), href: keep(`${base}/events`) });
      return out;
    }
    if (view === 'stream') {
      out.push({ label: t('tab.streams'), href: keep(`${base}/streams`), lvl: true });
      return out;
    }
    if (view === 'connector') {
      // The list, then the list kept to the Kafka Connect cluster of the connector.
      out.push({ label: t('tab.connect'), href: keep(`${base}/connect`), lvl: true });
      out.push({ label: connect ?? '', href: keep(`${base}/connect`, { in: connect }) });
      return out;
    }
    if (view === 'topic' || view === 'group') {
      // Reached from a broker, the way back goes through it.
      const via = view === 'topic' ? router.query.get('broker') : null;
      // On the partitions the broker is a filter: the way up shows them all again.
      if (via && topicTab === 'partitions' && partition === undefined) out.push({ label: topic ?? '', type: kind('topic'), href: keep(`${base}/t/${enc(topic ?? '')}`, { tab: topicTab, view: topicView || undefined }) });
      else if (via) out.push({ label: via, type: kind('broker'), href: keep(`${base}/b/${via}`) });
      else out.push({ label: t(view === 'topic' ? 'org.topics' : 'org.groups'), href: keep(`${base}/org`, { tab: view === 'topic' ? 'topics' : 'groups' }), lvl: true });
      // Up from a partition, the same tab for the whole topic.
      if (partition !== undefined) out.push({ label: topic ?? '', type: kind('topic'), href: keep(`${base}/t/${enc(topic ?? '')}`, { broker: via ?? undefined, tab: topicTab, view: topicView || undefined }) });
      // The reading of a topic by a group sits under the group.
      if (view === 'group' && topic !== undefined) out.push({ label: group ?? '', type: kind('group'), href: keep(`${base}/g/${enc(group ?? '')}`) });
      return out;
    }
    if (place.rack && route !== 'rack') out.push({ label: place.rack, type: kind('rack'), href: link(`${base}/rack/${enc(place.rack)}`) });
    if (place.host && route === 'broker') out.push({ label: place.host, href: link(`${base}/m/${enc(place.host)}`) });
    return out;
  });
  // A rack, or a machine without one, leads back to the map by the same button as the other zooms.
  const trail = $derived.by(() => {
    const own = fullTrail.filter((l) => !l.lvl);
    return own.length || (view !== 'rack' && view !== 'machine') ? own : [{ label: t('phys.title.racks'), href: keep(base) }];
  });
  const current = $derived.by((): { label: string; type?: string; objet?: boolean; partie?: boolean } => {
    switch (view) {
      case 'broker':
        return { label: String(broker ?? ''), type: kind('broker'), objet: true };
      case 'machine':
        return { label: machine ?? '', type: kind('host'), objet: true };
      case 'topic':
        return partition === undefined ? { label: topic ?? '', type: kind('topic'), objet: true } : { label: String(partition), type: kind('partition'), partie: true };
      case 'stream':
        return { label: app ?? '', type: kind('application'), objet: true };
      case 'connector':
        return { label: connector ?? '', type: kind('connector'), objet: true };
      case 'group':
        return topic !== undefined ? { label: topic, type: kind('topic'), partie: true } : { label: group ?? '', type: kind('group'), objet: true };
      case 'flow':
        if (flowGroup) return { label: flowGroup, type: kind('group'), objet: true };
        if (flowTopic) return { label: flowTopic, type: kind('topic'), objet: true };
        if (flowGroupFamily) return { label: flowGroupFamily, type: kind('groupFamily'), objet: true };
        return { label: flowFamily ?? '', type: kind('family'), objet: true };
      case 'journal':
        return { label: t('journal.title') };
      case 'compare':
        return { label: t('compare.title') };
      default:
        return { label: rack ?? '', type: kind('rack'), objet: true };
    }
  });
  // The trail of the screens that carry an object; none on a list or the journal, where it is not drawn.
  const fil = $derived(topLevel || view === 'journal' ? undefined : [...trail, { label: current.label, type: current.type, objet: current.objet, partie: current.partie, href: '' }]);

  // --- replay ----------------------------------------------------------------------------
  const QUARTER = 15 * 60_000;
  const MAX_SLICES = 2000; // what the timeline of the API takes
  // The screens outside the map read on their own: the replay waits for them too.
  let pagePoll: Poll | undefined;
  const register = (p: Poll) => (pagePoll = p);
  const player = new Player(async (d) => {
    router.set({ at: d ?? null });
    await tick();
    await Promise.all([reading.poll.settled, pagePoll?.settled]);
  });

  async function play() {
    if (player.state === 'playing') return player.pause();
    if (player.state === 'paused') return player.resume();
    const now = Date.now();
    const end = at ?? now;
    const middle = issue?.since ?? at ?? now;
    const from = issue ? middle - QUARTER : end - 2 * QUARTER;
    const to = issue ? Math.min(middle + QUARTER, now) : end;
    await replay(from, to, at === undefined);
  }

  // Only what was read: nothing to replay before the first capture, located
  // finely enough to keep what comes just after it.
  async function replay(from: number, to: number, toLive: boolean) {
    const slices = await api.timeline(cluster, from, to, Math.min(MAX_SLICES, Math.ceil((to - from) / 10_000))).catch(() => []);
    const first = slices.find((b) => !b.no_history);
    if (!first) return;
    player.start(Math.max(from, first.to), to, toLive);
  }

  // A period of its own on the history of the alerts gives way to a choice made at the foot.
  const ownPeriod = () => (view === 'alerts' ? { since: null, from: null, to: null } : {});

  function changeDate(d: number | undefined) {
    player.stop();
    router.set({ at: d ?? null, ...ownPeriod() });
  }

  // A replay asked by the address, between two dates chosen freely.
  $effect(() => {
    const [from, to] = [router.num('play_from'), router.num('play_to')];
    if (from === undefined || to === undefined) return;
    untrack(() => {
      router.set({ play_from: null, play_to: null });
      void replay(from, to, false);
    });
  });

  $effect(() => () => player.stop());
</script>

<svelte:window onkeydown={keydown} />

<!-- The band of the date is in the foot, on every screen; greyed where the date does not apply. -->
{#snippet timeBand()}
<TimeBand
  {at}
  {cluster}
  win={router.query.get('win')}
  onwin={(w) => router.set({ win: w, ...ownPeriod() })}
  onchange={changeDate}
  load={(from, to, buckets, signal) => api.timeline(cluster, from, to, buckets, signal)}
  play={player}
  onplay={play}
  onstop={() => player.stop()}
  foldable
  off={(view === 'journal' && (router.query.get('as') === 'table' || !!router.query.get('plan'))) || view === 'compare' || (view === 'alerts' && router.query.get('view') !== 'history') || view === 'moves' || view === 'replays' || view === 'messages' || view === 'approvals' || view === 'cleanup' || view === 'checks' || view === 'security' || view === 'schemas' ? t(`band.off.${view}` as Key) : undefined}
/>
{/snippet}
<Foot>{@render timeBand()}</Foot>

{#snippet untitled()}{/snippet}

{#if (clusters.loaded && !info) || (clusters.error && !clusters.loaded)}
  {#snippet unknownTitle()}<h1>{cluster}</h1>{/snippet}
  <Screen id="" titre={unknownTitle}>
    {#if clusters.loaded}
      <div class="banner warn" data-testid="cluster-unknown">{t('cluster.unknown', { id: cluster })} <a href="/">{t('absent.list')}</a></div>
    {:else}
      <div class="banner warn" role="alert" data-testid="cluster-list-failed">{t('clusters.failed')} <button onclick={() => void clusters.load()} data-testid="cluster-list-retry">{t('fleet.retry')}</button></div>
    {/if}
  </Screen>
{:else}
  {#snippet banners()}
  {#if declared && at === undefined && view !== 'operations'}
    <OperationStrip current={declared} href={keep(`${base}/operations`)} />
  {/if}
  {#if at === undefined && view !== 'operations' && view !== 'versions'}
    <VersionsStrip {cluster} href={keep(`${base}/versions`)} active={declared?.op === 'version_upgrade'} />
  {/if}

  {#if notice.current}
    <div class="banner done" role="status" data-testid="action-done">
      <Icon name="check" size={16} />
      <span>{notice.current.text}</span>
      {#if notice.current.href}<a href={notice.current.href}>{notice.current.link}</a>{/if}
      {#if notice.current.more}<a href={notice.current.more.href} data-testid="action-done-more">{notice.current.more.link} ↗</a>{/if}
      <span class="spacer"></span>
      <button class="close" aria-label={t('common.close')} onclick={() => notice.clear()}>×</button>
    </div>
  {/if}

  {#if sim && onMap && read && view !== 'cluster'}
    <SimBanner {sim} exposure={read.exposure} failed={read.exposureFailed} onexit={leaveSim} />
  {/if}
  {#if onMap && read && read.poll.status === 'failed' && read.map}
    <div class="banner warn">{t('panel.failed', { msg: read.poll.message })}</div>
  {/if}
  {/snippet}
  {#snippet pages()}
  {#if view === 'journal'}
    <Journal {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'events'}
    <Events {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'compare'}
    <Compare {cluster} {base} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'alerts'}
    <Alerts {cluster} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'moves'}
    <Moves {cluster} {base} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'operations'}
    <Operations {cluster} {base} {at} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'versions'}
    <Versions {cluster} {base} {at} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'spread'}
    <Spread {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'dashboard'}
    <DashboardPage scope={cluster} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'replays'}
    <Replays {cluster} {base} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'messages'}
    <Messages {cluster} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'cleanup'}
    <Menage {cluster} {base} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'approvals'}
    <Approvals {cluster} {base} {keep} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'checks'}
    <Checks {cluster} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'security'}
    <!-- A form or a declaration being written belongs to its cluster: another one starts from nothing. -->
    {#key cluster}
      <Security {cluster} {base} screenId={screen?.id ?? ''} {fil} {banners} />
    {/key}
  {:else if view === 'schemas'}
    <Schemas {cluster} {base} {at} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'connect'}
    <Connect {cluster} {base} {at} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'streams'}
    <Streams {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'stream' && app !== undefined}
    {#key app}
      <StreamApp {cluster} {base} name={app} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
    {/key}
  {:else if view === 'connector' && connect !== undefined && connector !== undefined}
    {#key `${connect}/${connector}`}
      <Connector {cluster} {base} {at} {keep} {register} {connect} {connector} screenId={screen?.id ?? ''} {fil} {banners} />
    {/key}
  {:else if view === 'flow'}
    <Flow {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'org' && router.query.get('tab') === 'topics'}
    <Topics {cluster} {base} {at} {keep} {register} {fil} {banners} />
  {:else if view === 'org' && router.query.get('tab') === 'groups'}
    <Groups {cluster} {base} {at} {keep} {register} {fil} {banners} />
  {:else if view === 'org' && router.query.get('tab') === 'teams'}
    <Teams {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'org' && router.query.get('tab') === 'notes'}
    <Notes {cluster} {base} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
  {:else if view === 'org'}
    <FamiliesBoard {cluster} {base} {at} {keep} {register} {fil} {banners} />
  {:else if view === 'topic' && topic !== undefined}
    {#key topic}
      <Topic {cluster} {base} name={topic} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
    {/key}
  {:else if view === 'group' && group !== undefined && topic === undefined}
    {#key group}
      <Group {cluster} {base} name={group} {at} {keep} {register} screenId={screen?.id ?? ''} {fil} {banners} />
    {/key}
  {:else if route === 'broker' && broker !== undefined}
    {#key broker}
      <BrokerView {cluster} id={broker} {at} exposure={reading.exposure} health={health.summary} map={reading.map} onsim={() => simulate('broker', String(broker))} screenId={screen?.id ?? ''} {fil} {banners} />
    {/key}
  {:else if view === 'cluster' || view === 'rack' || view === 'machine'}
    <Racks {cluster} {base} {at} {keep} {register} {view} {rack} {machine} {fil} {banners} onreading={(r) => (homeReading = r)} />
  {/if}
  {/snippet}
  <!-- The pages of the cluster each have their own Screen: the banners are given to them. -->
  {@render pages()}
{/if}

<style>
  .done {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding-block: 0.3rem;
    margin-bottom: 0.5rem;
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 10%, var(--surface));
    font-size: 0.9rem;
  }
  .done .close {
    padding: 0 0.4rem;
    border: none;
    background: none;
    box-shadow: none;
    color: var(--muted);
  }
</style>
