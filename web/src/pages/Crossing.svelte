<script lang="ts">
  // The reading of one topic by one group, under the group: what is produced
  // into the topic and what the group reads of it, how far behind in messages
  // and in time, where the group stands on each partition against the end of
  // its log, and the members that hold them. The offsets actions of the group
  // keep to this topic, and its reading can pass to another group.
  import Timeline from './crossing/Timeline.svelte';
  import Partitions from './crossing/Partitions.svelte';
  import { SPARK_COLS } from './crossing/shared';
  import { untrack } from 'svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import MemberCards from '../components/group/MemberCards.svelte';
  import { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Access from '../components/Access.svelte';
  import Curve from '../components/Curve.svelte';
  import { pageMarks } from '../lib/marksRead.svelte';
  import MarksPick from '../components/MarksPick.svelte';
  import GroupHeat from '../components/GroupHeat.svelte';
  import GroupRebalanceList from '../components/GroupRebalanceList.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import GroupRetention from '../components/GroupRetention.svelte';
  import Icon from '../components/Icon.svelte';
  import ScopedFlow from '../components/ScopedFlow.svelte';
  import OffsetsAction, { type OffsetsKind } from '../components/OffsetsAction.svelte';
  import SkipAction from '../components/SkipAction.svelte';
  import SkipManyAction from '../components/SkipManyAction.svelte';
  import Rate from '../components/Rate.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { closed } from '../lib/actions';
  import { api, type ActionBody, type Crossing, type FlowNode, type GroupRetention as Corridor, type GroupUsual, type LagGrid, type Position, type StoredEvent, type TimelineCommit, type TrendWindow, type TopicDetail, type TopicTimeline } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import { periodColumns } from '../lib/period';
  import { producedWords, rateWords, readWords, windowHelp, type RateWindow } from '../lib/flow';
  import { num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { delayText, gravity, isStopped, roundUp } from '../lib/lag';
  import { rebalanceBands, rebalanceCause } from '../lib/rebalances';
  import { catchView } from '../lib/catchup';
  import { isRebalancing } from '../lib/groupState';
  import { drainView, trendView } from '../lib/lagtrendText';
  import { tip } from '../lib/tip';
  import { Poll } from '../lib/poll.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { crossing, enc, router } from '../lib/router.svelte';
  import { crossingParams, crossingSet, type CrossingName } from '../lib/crossing-places';

  let {
    cluster,
    base,
    group,
    topic,
    at,
    keep,
    register,
    bloc,
    onsub,
    barre = $bindable(),
  }: {
    cluster: string;
    base: string;
    group: string;
    topic: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** Mounted as a block of the page of the group: no screen, title, tabs or help; `part` is the view shown, and the actions go out by `barre`. */
    bloc?: { part: Part };
    /** In a block: the page of the group writes the switch of the topic (`flow`, or null for the tiles) in its address; this block does not navigate. */
    onsub?: (sub: 'flow' | null) => void;
    /** In a block: the entries of the action bar of the topic, and whether the date is past, for the bar of the group to draw. */
    barre?: { items: ActionItem[]; past: boolean };
  } = $props();

  const poll = new Poll();
  let data = $state.raw<Crossing | null>(null);
  // For the flow: the rate produced into each partition, and the producers counted.
  let detail = $state.raw<TopicDetail | null>(null);
  let producers = $state.raw<FlowNode | null>(null);
  // The changes of the group over the period of the band (its rebalances), and the corridor of retention of this topic, read for its tab.
  let changes = $state.raw<StoredEvent[]>([]);
  // The rebalances of the period, read apart (their types only, up to REBALANCES): the bands and the tab hold them.
  let rebalanceEvents = $state.raw<StoredEvent[]>([]);
  // What the group usually reads, and what it reads now of each of its topics: the rate its lag on this topic is converted at.
  let usual = $state.raw<GroupUsual | undefined>(undefined);
  let groupReads = $state.raw<{ topic: string; rate?: number }[]>([]);
  const REBALANCES = 200;
  // The log of the topic on an axis of time, for this group (tab « Frise du log »): live only, a group is dated by the marks of the present.
  let timeline = $state.raw<TopicTimeline | null>(null);
  // The axis is read by a poll of its own, every 30 s (a big answer), and its failure is said where it is drawn.
  const TIMELINE_MS = 30_000;
  const tlPoll = new Poll();
  $effect(() => {
    const [c, g, tp, d, w, v] = [cluster, group, topic, at, win, view];
    if (v !== 'timeline') return;
    untrack(() => {
      tlPoll.start(
        async (signal) => {
          const r = await api.topicTimeline(c, tp, { range: RANGES.find((x) => x === w) ?? '24h', steps: periodColumns(w).cols, group: d === undefined ? g : undefined, at: d }, signal);
          if (!signal.aborted) timeline = r;
        },
        d === undefined,
        TIMELINE_MS,
      );
    });
    return () => tlPoll.stop();
  });
  // What was picked on the strip: the date, and the partition of the line when it was one. It stays in the tab, and the link leads to the messages.
  let picked = $state<{ ms: number; partition?: number } | null>(null);
  let corridor = $state.raw<Corridor | null | undefined>(undefined);
  let allParts = $state(false);
  const win = $derived(router.query.get('win'));
  // The speeds written and read by partition over the period of the band, 24 columns (the grid of the lag, which gives them with `rates`): two
  // micro-curves a row. The grid draws the 48 partitions that were most late; a row beyond them has none.
  const RANGES = ['1h', '6h', '24h', '7d', '15d'];
  // The period of the band, which the curves of the rows cover: the one chosen, 24 h by default.
  const period = $derived(RANGES.find((x) => x === win) ?? '24h');
  let rates = $state.raw<LagGrid | null>(null);
  const ratesPoll = new Poll();
  $effect(() => {
    const [c, g, tp, d, w, v] = [cluster, group, topic, at, windowMs(win), view];
    if (v !== 'partitions') return;
    untrack(() => {
      ratesPoll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.lagGrid(c, g, tp, d, signal, { from: to - w, to, cols: SPARK_COLS, rates: true });
          if (!signal.aborted) rates = r;
        },
        d === undefined,
        30_000,
      );
    });
    return () => ratesPoll.stop();
  });
  const exportJob = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: 'crossing-partitions',
      at: when,
      filters: { group, topic },
      format: format as 'csv' | 'json',
      items: () => positions.map((p) => ({ partition: p.partition, member: p.member ? (clientOf.get(p.member) ?? p.member) : '', commit: p.commit, end: p.end, lag: p.lag, read_rate: p.rate })),
    });

  // The trends of the partitions are asked with the cadence of the grid (30 s), not with each reading of the page: between two, the last ones are kept
  // for the same group, topic and period.
  const TREND_MS = 30_000;
  let trends: { key: string; at: number; by: Map<number, Pick<Position, 'trend' | 'net_rate'>>; window?: TrendWindow } | undefined;
  $effect(() => {
    const [c, g, tp, d, w, v, full] = [cluster, group, topic, at, windowMs(win), view, allParts];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const key = `${c}/${g}/${tp}/${w}`;
        const trended = v === 'partitions' && d === undefined;
        const fresh = trended && trends?.key === key && Date.now() - trends.at < TREND_MS;
        const [r, td, f, e, co, rb, gd] = await Promise.all([
          api.crossing(c, g, tp, d, signal, trended && !fresh ? { from: to - w, to } : undefined),
          api.topic(c, tp, d, signal).catch(() => null),
          api.flow(c, { topic: tp }, d, signal).catch(() => null),
          api.events(c, to - w, to, { subject: g, types: 'group_members_changed,group_state_changed,group_rebalanced' }, 20, signal).catch(() => []),
          v === 'retention' ? api.groupRetention(c, g, { at: d, all: full, topic: tp }, signal).catch(() => null) : Promise.resolve(undefined),
          v === 'history' || v === 'rebalances' ? api.events(c, to - w, to, { subject: g, types: 'group_rebalanced,group_members_changed' }, REBALANCES, signal).catch(() => null) : Promise.resolve(null),
          // The group, its positions filtered to this topic: its usual and what it reads of each topic (the share of this one).
          v === 'history' ? api.group(c, g, d, signal, tp).catch(() => null) : Promise.resolve(null),
        ]);
        if (signal.aborted) return;
        if (trended && r.trend_window) {
          trends = { key, at: Date.now(), by: new Map(r.positions.map((p) => [p.partition, { trend: p.trend, net_rate: p.net_rate }])), window: r.trend_window };
        } else if (fresh && trends) {
          r.trend_window = trends.window;
          for (const p of r.positions) Object.assign(p, trends.by.get(p.partition));
        }
        data = r;
        changes = e;
        if (rb) rebalanceEvents = rb;
        if (gd) {
          usual = d === undefined ? gd.summary.usual : undefined;
          groupReads = (gd.topics ?? []).map((x) => ({ topic: x.topic, rate: x.rate }));
        }
        corridor = co;
        detail = td;
        producers = f?.producers?.find((p) => p.id === `p:t:${tp}`) ?? f?.producers?.[0] ?? null;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const reading = $derived(data?.reading);
  // The partition the group is the most behind on: where the link of the strip leads when no line was picked.
  const worst = $derived([...(data?.positions ?? [])].filter((p) => p.commit !== undefined).sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0))[0]);
  const h = $derived(reading?.health ?? 'none');
  const positions = $derived(data?.positions ?? []);
  // The partitions of one member (the way out of its node in the flow): the table keeps its partitions, and says so.
  const memberOnly = $derived(router.query.get('member') ?? undefined);
  const rows = $derived(memberOnly ? positions.filter((p) => p.member === memberOnly) : positions);
  // Ten messages at least, as on the page of the group.
  const scale = $derived(roundUp(Math.max(10, ...positions.map((p) => p.lag ?? 0))));
  const clientOf = $derived(new Map((data?.holders ?? []).map((m) => [m.id, m.client_id])));
  // What the two rates are computed over: the window of the flow live (what is produced and what the group reads of the
  // topic), the slices of 5 minutes at a date. The column by partition stays on the last two readings.
  const over: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
  // When the group catches up on this topic: the one formula, its base said under it.
  const catchup = $derived(catchView(reading?.catchup, over));
  // The slope of the lag of this topic, from the same formula: it rises, stays or falls. Up to date, nothing to say.
  const slope = $derived(data && reading?.catchup ? trendView(reading.catchup, data.at) : undefined);
  // The hour the lag is empty at: the date of the reading plus the time of the catch-up, as in the list.
  const drain = $derived(data ? drainView(reading?.catchup, data.at) : undefined);
  const held = $derived((data?.holders ?? []).reduce((n, m) => n + m.partitions.length, 0));

  // The table of the partitions, or the flow; the one shown in the address.
  // The tabs, the one shown in the address (view=): the flow opens the page.
  const VIEWS = ['flow', 'partitions', 'members', 'history', 'rebalances', 'timeline', 'retention', 'access'] as const;
  type View = (typeof VIEWS)[number];
  // A block shows a view of the page, or the tiles of the partitions apart from their table (`partitions` is then the table alone).
  type Part = View | 'tiles' | 'curves' | 'heatmap';
  // The flow opens the page, unless a blocked verdict is there at the opening: the partitions carry it, and so they open, when the address asks
  // for none. Chosen once, at the first reading: a verdict that changes later moves nobody, and a click on the flow stays on the flow.
  let opened = $state<View | null>(null);
  $effect(() => {
    if (data && opened === null) opened = data.verdict?.kind === 'blocked' ? 'partitions' : 'flow';
  });
  const view = $derived<View>(bloc ? (bloc.part === 'tiles' ? 'partitions' : bloc.part === 'curves' || bloc.part === 'heatmap' ? 'history' : bloc.part) : (VIEWS.find((v) => v === router.query.get('view')) ?? opened ?? 'flow'));
  const marks = pageMarks(() => ({ cluster, kind: 'group', name: group, at, win, on: view === 'history' }));
  // The address of a tab: the flow is the absence of view, unless the page opened on another tab (then the flow is asked for).
  const viewParam = (v: View) => (v === 'flow' && (opened ?? 'flow') === 'flow' ? null : v);
  // The rebalances of the group, as spans over its curve and its heatmap, and the one in progress.
  const rebalanceHref = (rb?: number) => keep(`${base}/g/${enc(group)}/t/${enc(topic)}`, { ...crossingParams('rebalances', !!bloc), rb: rb === undefined ? undefined : String(rb) });
  const openRebalance = $derived.by(() => {
    if (at !== undefined || !isRebalancing(data?.state ?? '')) return undefined;
    const start = changes.filter((e) => e.type !== 'group_rebalanced' || !e.details.baseline).reduce((m, e) => Math.max(m, e.ts_lo), 0);
    const last = changes.find((e) => e.ts_lo === start);
    return { since: start || undefined, cause: last ? rebalanceCause(last) : t('group.cause.moved') };
  });
  const bands = $derived(rebalanceBands(rebalanceEvents, openRebalance, (e) => rebalanceHref(e.id), rebalanceHref()));

  // --- actions ---------------------------------------------------------------------------
  const shut = $derived(closed(cluster, at));
  let acting = $state<OffsetsKind | null>(null);
  // The jump over the blocking message, opened on one partition.
  let skipping = $state<number | null>(null);
  // The jump of several partitions at once (the partitions that stand still), one gesture.
  let skippingMany = $state<number[] | null>(null);
  const skipRow = $derived(skipping === null ? undefined : positions.find((p) => p.partition === skipping && p.commit !== undefined));
  const hostOf = $derived(new Map((data?.holders ?? []).flatMap((m) => m.partitions.map((p) => [p, m.client_host.replace(/^\//, '')] as const))));
  let resetting = $state<number | null>(null);
  // A plan that the assistant prepared (?plan=): a jump opens on its partition, a reset on its form, both filled with it.
  let seed = $state<ActionBody | undefined>(undefined);
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (body.group !== group) return false;
      const skipOne = kind === 'offsets.skip' && body.parts?.length === 1 && body.parts[0].topic === topic && body.parts[0].partitions.length === 1;
      // The jump of several partitions of this topic (shift:+n on each): its panel, filled.
      const skipMany = kind === 'offsets.skip' && body.parts?.length === 1 && body.parts[0].topic === topic && body.parts[0].partitions.length > 1 && !!body.to?.startsWith('shift:+');
      const reset = kind === 'offsets.reset' && (!body.topics?.length || (body.topics.length === 1 && body.topics[0] === topic));
      // A plan that does not aim at this crossing stays where it is.
      if (!skipOne && !skipMany && !reset) return false;
      // Shut gestures (past date, reader, closed cluster): the plan leaves the address and nothing opens.
      if (shut !== null) return true;
      seed = body;
      if (skipOne) skipping = body.parts![0].partitions[0];
      else if (skipMany) skippingMany = body.parts![0].partitions;
      else acting = 'reset';
      return true;
    },
    // The list of the clusters says whether actions are open here: until it is read, `shut` is not the answer.
    () => clusters.loaded,
  );
  // ?skip=<partition> (the link of the alert of the page of the group): the jump opens on that partition, once the positions are read.
  // The parameter then leaves the address; it only opens the preview.
  $effect(() => {
    const want = router.query.get('skip');
    // The list of the clusters says whether actions are open here: until it is read, `shut` is not the answer.
    if (want === null || !data || !clusters.loaded) return;
    // One partition, or several (?skip=41,133): the partitions that have a position; two or more open the jump of several at once.
    const asked = want.split(',').map(Number).filter((n) => Number.isInteger(n) && n >= 0);
    const known = [...new Set(asked)].filter((n) => positions.some((p) => p.partition === n && p.commit !== undefined));
    if (shut === null && known.length === 1) skipping = known[0];
    else if (shut === null && known.length > 1) skippingMany = known.sort((a, b) => a - b);
    router.set({ skip: null });
  });
  const openSkip = (p: number) => ((acting = null), (resetting = null), (skippingMany = null), (skipping = p));
  const openSkipMany = (ps: number[]) => ((acting = null), (resetting = null), (skipping = null), (skippingMany = ps));
  const openReset = (p: number) => ((acting = null), (skipping = null), (skippingMany = null), (resetting = p));
  const machineOf = (p?: number) => {
    const h = (data?.holders ?? []).find((m) => p !== undefined && m.partitions.includes(p));
    return h?.client_host.replace(/^\//, '');
  };
  const kinds: { kind: OffsetsKind; testid: string; icon: string; label: Key; danger?: boolean }[] = [
    { kind: 'transfer', testid: 'crossing-action-transfer', icon: 'send', label: 'action.transfer' },
    { kind: 'reset', testid: 'crossing-action-reset', icon: 'move', label: 'action.reset' },
    { kind: 'align', testid: 'crossing-action-align', icon: 'path', label: 'action.align' },
    { kind: 'delete', testid: 'crossing-action-delete', icon: 'trash', label: 'action.offsetsDelete', danger: true },
    { kind: 'clean', testid: 'crossing-action-clean', icon: 'trash', label: 'action.clean', danger: true },
  ];
  const items = $derived<ActionItem[]>(
    shut === null
      ? [
          ...kinds.map((a) => ({ id: a.kind, libelle: t(a.label), danger: a.danger, presse: acting === a.kind, onclick: () => ((skipping = null), (resetting = null), (acting = acting === a.kind ? null : a.kind)), testid: a.testid, icone: a.icon })),
          { id: 'purge', libelle: t('crossing.purgeToHere'), danger: true, href: keep(`${base}/t/${enc(topic)}`, { purge_group: group }), testid: 'crossing-action-purge', icone: 'list' },
        ]
      : [],
  );
  // The bar goes up once the topic is read and known to the group; it goes away with the block.
  $effect(() => {
    if (bloc) barre = { items: data && poll.status !== 'notfound' ? items : [], past: shut === 'past' };
  });
  $effect(() => () => {
    barre = undefined;
  });
  // The switch of the block of the topic: the tiles of its partitions, or its flow.
  const subs = $derived([
    { id: 'tiles', titre: t('crossing.sub.tiles'), picto: 'overview' as const, testid: 'crossing-sub-tiles' },
    { id: 'flow', titre: t('crossing.sub.flow'), picto: 'flow' as const, testid: 'crossing-sub-flow' },
  ]);
</script>

{#snippet body()}
{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="crossing-unknown">{t('crossing.unknown', { group, topic })}</div>
{:else if poll.status === 'nodata' && !data}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if !data}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  <div class="row head">
    {#if bloc}<h2 class="topic" data-testid="crossing-title" title={topic}><Icon name="topic" size={16} /> {topic}</h2>{/if}
    <span class="pill {h}" data-testid="crossing-health" data-health={h}><i></i>{gravity(reading, isStopped(data))}</span>
    <span class="spacer"></span>
    <a data-go class="act" href={keep(`${base}/g/${enc(group)}`, { plan: router.query.get('plan') ?? undefined })} data-testid="crossing-group"><Icon name="group" size={14} /> {t('crossing.groupPage')}</a>
    <a data-go class="act" href={keep(`${base}/t/${enc(topic)}`)} data-testid="crossing-topic"><Icon name="topic" size={14} /> {t('group.topicPage')}</a>
  </div>

  <div class={bloc ? 'strip facts' : 'panel strip'} data-testid={bloc ? 'crossing-facts' : undefined}>
    {#if data.produced !== undefined}<div class="figure" data-testid="crossing-produced"><b>{rateWords(data.produced)}</b><span><Rate gesture="produced" text={t('crossing.produced')} over={over} /></span></div>{/if}
    {#if reading}<div class="figure" data-testid="crossing-read"><b>{rateWords(reading.rate)}</b><span><Rate gesture="read" text={t('crossing.read')} over={over} /></span></div>{/if}
    <div class="figure {h}"><b data-testid="crossing-lag">{num(reading?.lag ?? 0)}</b><span>{t('crossing.lag')}</span></div>
    <div class="figure {h}"><b data-testid="crossing-delay">{delayText(reading)}</b><span>{t(reading?.behind ? 'group.behindLabel' : 'consumers.delay')}</span></div>
    {#if catchup}
      <div class="figure {catchup.state === 'unknown' || catchup.state === 'stopped' ? '' : h}" data-testid="crossing-catchup-figure" data-state={catchup.state}>
        <b data-testid="crossing-catchup">{catchup.word}{#if catchup.state === 'eta' && drain?.clock}{' '}<span class="dr" data-testid="crossing-drain" use:tip={t('lagtrend.drain.help')}>· {drain.clock}</span>{/if}</b><span>{t('group.delay')}</span>
        {#if catchup.base}<small data-testid="crossing-catchup-base" use:tip={windowHelp(over)}>{catchup.base}</small>{:else if catchup.noteShort}<small>{catchup.noteShort}</small>{/if}
      </div>
    {/if}
    {#if slope && slope.kind !== 'up_to_date'}
      <div class="figure {slope.kind === 'rising' && h === 'bad' ? 'bad' : slope.kind === 'rising' && h === 'warn' ? 'warn' : ''}" data-testid="crossing-slope" data-trend={slope.kind} use:tip={slope.tip || undefined}>
        <b>{#if slope.arrow}<span aria-hidden="true">{slope.arrow}</span> {/if}{slope.main}</b><span>{t('lagtrend.col')}</span>
        {#if slope.sub}<small data-testid="crossing-slope-base">{slope.sub}</small>{/if}
      </div>
    {/if}
    <div class="figure"><b>{num(held)} / {num(positions.length)}</b><span>{t('crossing.held')}</span></div>
  </div>

  {#if reading?.lost}<div class="banner warn" data-testid="crossing-lost">{t('group.lost')}</div>{/if}

  {#if acting}
    {#key acting}
      <OffsetsAction {cluster} {group} kind={acting} topics={[topic]} {topic} initial={seed} onclose={() => ((acting = null), (seed = undefined))} />
    {/key}
  {/if}

  {#if resetting !== null}
    {#key resetting}
      <OffsetsAction {cluster} {group} kind="reset" topics={[topic]} {topic} only={[resetting]} onclose={() => (resetting = null)} />
    {/key}
  {/if}

  {#if skipRow && skipRow.commit !== undefined}
    {#key skipRow.partition}
      <SkipAction {cluster} {group} {topic} partition={skipRow.partition} position={skipRow.commit} {positions} machine={machineOf(skipRow.partition)} initial={seed} readHref={(q) => keep(`${base}/messages`, { topic, partition: String(skipRow.partition), around: String(q.around), before: String(q.before), after: String(q.after), group })} onclose={() => ((skipping = null), (seed = undefined))} />
    {/key}
  {/if}

  {#if skippingMany}
    {#key skippingMany.join(',')}
      <SkipManyAction {cluster} {group} {topic} partitions={skippingMany} {positions} initial={seed} onclose={() => ((skippingMany = null), (seed = undefined))} />
    {/key}
  {/if}

  <!-- The bar of the view: the table of the partitions or the flow on the
       left, the flow taking all the width; the actions on the right. -->
  {#snippet holders()}
  <aside class="panel zone" aria-label={t('crossing.holders')} data-testid="crossing-holders">
      <header><h2>{t('crossing.holders')}</h2></header>
      <MemberCards holders={data?.holders ?? []} />
    </aside>
{/snippet}

  <!-- Tiles and flow of the topic: their switch opens the content, at the place where the content of every other view starts, so that it does not move when it is clicked. -->
  {#if bloc && (bloc.part === 'tiles' || bloc.part === 'flow')}<div class="row subs"><ViewSwitch items={subs} valeur={bloc.part === 'flow' ? 'flow' : 'tiles'} onchange={(id) => onsub?.(id === 'flow' ? 'flow' : null)} /></div>{/if}

  {#if view === 'flow'}
    <section class="panel zone" aria-label={t('miniflow.crossingTitle')} data-testid="crossing-flow-view" data-anchor="flow">
      <header>
        <h2>{t('miniflow.crossingTitle')}</h2>
        <span class="spacer"></span>
        <a data-go class="act" href={keep(`${base}/flow`, { group, topic, members: '1' })} data-testid="crossing-open-flow"><Icon name="flows" size={14} /> {t('group.openFlow')}</a>
      </header>
      {#if positions.length}
        <ScopedFlow {cluster} {base} {keep} scope={{ group, topic }} {at} {win} testid="crossing-flowchart" />
      {:else}
        <p class="muted small" data-testid="crossing-no-position">{t('crossing.noPosition')}</p>
      {/if}
    </section>
  {:else if view === 'members'}
    <div class="members" data-testid="crossing-members">{@render holders()}</div>
  {:else if view === 'history'}
    {#if bloc?.part !== 'heatmap'}
    <MarksPick scope={marks.scope} read={marks.read} onchange={marks.set} />
    <section class="panel zone curves" aria-label={t('crossing.view.history')} data-testid="crossing-history">
      <Curve {cluster} kind="group_lag" key={`${group}|${topic}`} title={t('crossing.history.lag')} {at} {win} {bands} format={num} icon="people" />
    </section>
    {/if}
    {#if bloc?.part !== 'curves'}
    <GroupHeat {cluster} {base} name={group} {at} topics={[topic]} {usual} reads={groupReads.length ? groupReads : reading ? [{ topic, rate: reading.rate }] : []} {bands} />
    {/if}
  {:else if view === 'rebalances'}
    <GroupRebalanceList
      {cluster}
      name={group}
      events={rebalanceEvents}
      cut={rebalanceEvents.length >= REBALANCES}
      now={at ?? Date.now()}
      topics={[topic]}
      {topic}
      open={openRebalance}
      selected={router.num('rb')}
      historyHref={keep(`${base}/g/${enc(group)}/t/${enc(topic)}`, crossingParams('history', !!bloc))}
      flowHref={(when) => keep(`${base}/flow`, { group, topic, at: String(when) })} />
  {:else if view === 'timeline'}
    <Timeline {base} {keep} {group} {topic} {at} {data} {reading} {positions} {worst} {timeline} {tlPoll} {picked} onpick={(ms, partition) => (picked = { ms, partition })} />
  {:else if view === 'retention'}
    <GroupRetention data={corridor} all={allParts} onall={(v) => (allParts = v)} />
  {:else if view === 'access'}
    <Access {cluster} {base} type="group" name={group} act={shut === null && clusters.changesSecurity(cluster)} />
  {:else}
    <Partitions {cluster} {base} {keep} {group} {topic} {at} {data} {positions} {rows} {reading} {memberOnly} {clientOf} {hostOf} {scale} health={h} {rates} {period} {shut} {exportJob} {openSkip} {openSkipMany} {openReset} show={bloc ? (bloc.part === 'tiles' ? 'tiles' : 'table') : 'both'} bloc={!!bloc} onview={(v) => router.set(bloc ? { ...crossingSet(v as CrossingName, true), rb: null } : { view: viewParam(v as View), rb: null })} {holders} />
  {/if}
{/if}
{/snippet}

{@render body()}

<style>
  .head {
    margin-bottom: var(--s1);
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
  .facts {
    padding: 0 0 var(--s2);
    margin-bottom: var(--s2);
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
    max-width: 16rem;
  }
  .figure .dr {
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  .figure.bad b {
    color: var(--bad-ink);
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
  .small {
    font-size: var(--t1);
  }
  .spk {
    white-space: nowrap;
    text-align: right;
  }
  /* The table fits its panel from 1280 px; below that (or with greater figures) it scrolls in its own box, not the panel. */
  .scroll {
    overflow-x: auto;
  }
  .dense :global(th),
  .dense :global(td) {
    padding: 0 var(--s1);
    font-size: var(--t1);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  /* The headers may take two lines (« Position validée », « Fin du log », « Retard en messages (échelle : 10) »), never three: the figures
     under them keep their line. */
  .dense :global(th) {
    white-space: normal;
    vertical-align: bottom;
  }
  .dense :global(th.num) {
    min-width: 3.4rem;
  }
  .who {
    max-width: 14rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .lagcol {
    width: 40%;
  }
  .bar {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 4rem;
    gap: var(--s1);
    align-items: center;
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
  .v {
    text-align: right;
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s1) 0 0;
  }
</style>
