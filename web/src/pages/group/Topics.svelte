<script lang="ts">
  // The Topics view of a group: the topics it reads (tree, by topic, in time), and for a share group the partitions as the broker counts
  // them. Nothing is read here: the page gives the reading of the group and the figures derived from it.
  import type { Snippet } from 'svelte';
  import ViewSwitch from '../../components/frame/ViewSwitch.svelte';
  import GroupRadiography from '../../components/group/GroupRadiography.svelte';
  import GroupAxisMap from '../../components/group/GroupAxisMap.svelte';
  import GroupTrajectory from '../../components/group/GroupTrajectory.svelte';
  import Blocks from '../../components/Blocks.svelte';
  import { AXES, axisCtxOf, pickAxis, type AxisCtx } from '../../lib/groupAxes';
  import GroupTreemap from '../../components/GroupTreemap.svelte';
  import LagTable from '../../components/group/LagTable.svelte';
  import PartitionMap from '../../components/group/PartitionMap.svelte';
  import Icon from '../../components/Icon.svelte';
  import type { GroupDetail, GroupTopic, Position, Stall } from '../../lib/api';
  import { dateTime, duration, num, timeOfDay } from '../../lib/format';
  import { behindWords } from '../../lib/flow';
  import { delayScale } from '../../lib/heat';
  import { DELAY_BAD, DELAY_WARN } from '../../lib/lag';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { ReadRef } from '../../lib/lagtime';
  import { slopeLine } from '../../lib/lagtrendText';
  import { crossing, enc, router } from '../../lib/router.svelte';
  import { windowMs } from '../../components/TimeBand.svelte';
  import { tip } from '../../lib/tip';
  import { splitTopics, weightsOf, type MapTopic } from '../../lib/partmap';
  import { MAX_ROWS, type Sub } from './shared';

  /** A topic of the group, with how serious its reading is. */
  interface Topic {
    topic: string;
    lag: number;
    reading: GroupTopic | undefined;
  }
  interface TopicStat {
    rate: number;
    share: number | undefined;
    period: number | undefined;
    ref: ReadRef | null;
    secs: number | null;
  }
  // The topics a card is drawn for, when the lag in messages is by topic: the most wrong first, as the list of topics has them.
  const TOPIC_CARDS = 30;
  // The views of the lag, the table last (the retention, the curves and the heatmap before it); the lag by topic in messages is the table.
  let { by, retentionView, momentsView, curvesView, heatmapView, cluster, base, name, at, keep, group, share, topic, flow, part, sub, form, subChoices, setSub, partial, partialNote, sharePartitions, shareRows, shareTopicsOnly, causeOf, keptLagOf, assignedCount, members, shownTopics, topics, timed, topicStats, sumOf, rowsOf, partsOf, partSeconds, clientOf, scale, span, at01, openTime, toggleTime, ago, dot, saidOf, lagWords, partPicked, pickPart }: {
    /** The axis asked by by= (null: the one the server proposes). */
    by?: string | null;
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    group: GroupDetail;
    share: boolean;
    /** The topic open under the group: the grids and the other tabs are the block's; the map stays, the topic ringed. */
    topic?: string;
    /** With a topic: sub=flow, shown by the block alone. */
    flow?: boolean;
    /** With a topic: the page of the group draws this component twice around the block of the topic, `bar` (the switch) above it and `tree` (the treemap) under it. */
    part?: 'bar' | 'tree';
    retentionView: Snippet;
    momentsView: Snippet;
    curvesView: Snippet;
    heatmapView: Snippet;
    sub: Sub;
    form?: 'map' | 'table';
    subChoices: { value: Sub; text: string }[];
    setSub: (v: Sub) => void;
    partial: boolean;
    partialNote: string;
    sharePartitions: number | undefined;
    shareRows: { rows: Position[]; cut: number };
    shareTopicsOnly: string[];
    causeOf: (topic: string) => string;
    keptLagOf: (topic: string) => number | undefined;
    assignedCount: (a: Record<string, number[]> | undefined) => number;
    members: NonNullable<GroupDetail['group']['members']>;
    shownTopics: Topic[];
    topics: Topic[];
    timed: (Topic & { stat: TopicStat | undefined })[];
    topicStats: Map<string, TopicStat>;
    sumOf: Map<string, NonNullable<GroupDetail['topics']>[number]>;
    rowsOf: Map<string, Position[]>;
    partsOf: (topic: string) => Position[];
    partSeconds: (topic: string, lag: number | undefined) => number | null;
    clientOf: Map<string, string>;
    scale: number;
    span: number;
    at01: (s: number) => number;
    openTime: string[];
    toggleTime: (topic: string) => void;
    ago: (ms: number) => string;
    dot: Snippet<[string]>;
    saidOf: (topic: string, r: GroupTopic | undefined) => string;
    lagWords: (lag: number, rows: Position[]) => string;
    partPicked: { topic: string; partition: number } | null;
    pickPart: (topic: string, partition: number) => void;
  } = $props();
  const lagTwo = $derived(!share && topic === undefined);
  // The consumer group with no topic open reads two pages: the map (the drawing, or the table) and the trajectory.
  const views = $derived(lagTwo ? [
    { id: 'map', titre: t('group.topics.view.map'), picto: 'overview' as const, testid: 'group-sub-map' },
    { id: 'trajectory', titre: t('group.topics.view.trajectory'), picto: 'chart-line' as const, testid: 'group-sub-trajectory' },
  ] : [
    { id: 'treemap', titre: t('group.topics.view.treemap'), picto: 'overview' as const, testid: 'group-sub-treemap' },
    { id: 'time', titre: t('group.topics.view.time'), picto: 'hourglass' as const, testid: 'group-sub-time' },
    { id: 'retention', titre: t('group.topics.view.retention'), picto: 'disk' as const, testid: 'group-sub-retention' },
    { id: 'curves', titre: t('group.topics.view.curves'), picto: 'chart-line' as const, testid: 'group-sub-curves' },
    { id: 'heatmap', titre: t('group.topics.view.heatmap'), picto: 'gauge' as const, testid: 'group-sub-heatmap' },
    { id: 'messages', titre: t('group.topics.view.messages'), picto: 'configuration' as const, testid: 'group-sub-messages' },
  ]);
  // Until the real views come: the map reads as the treemap (or the table), the trajectory as the curves then the heatmap.
  // What the axes read a position by: the members by id, the racks of the brokers by id.
  const axisCtx = $derived<AxisCtx>(axisCtxOf(members, group.brokers));
  const axisBy = $derived(pickAxis(by, group.axes));
  const allPositions = $derived(group.positions ?? []);
  // The same « Regrouper par » serves the map and the trajectory (GroupRadiography draws it for the map alone); it is kept in the address.
  const axisChoices = AXES.map((a) => ({ value: a.axis, text: t(a.key as Key), testid: `group-by-${a.axis}` }));
  const formChoices = $derived([
    { value: 'map' as const, text: t('group.form.map'), testid: 'group-form-map' },
    { value: 'table' as const, text: t('group.form.table'), testid: 'group-form-table' },
  ]);
  const cur = $derived<Sub>(sub === 'map' ? (form === 'table' ? 'messages' : 'treemap') : sub);


  // The class of colour of a partition: its lag in time, on the scale of the map (the rate of the topic shared among its partitions); null without a rate.
  const levelOf = (topic: string) => {
    const ref = topicStats.get(topic)?.ref;
    const parts = sumOf.get(topic)?.partitions ?? rowsOf.get(topic)?.length ?? 0;
    const sc = ref && parts > 0 ? delayScale(ref.rate / parts) : null;
    return (p: Position): string | null => (p.lag === undefined ? null : p.lag === 0 ? 'a0' : sc ? sc.cls(p.lag) : null);
  };
  // A group that reads one topic has no map to choose in: the grid of its partitions is shown alone.
  const oneTopic = $derived(topic === undefined && topics.length === 1 && shownTopics.length === 1 ? shownTopics[0].topic : undefined);
  const manual = $derived(group?.summary.coordination === 'manual');
  // What the map draws: every topic read, each partition weighed by what it reads (what arrives on it when it is blocked); a topic without position weighs its rate.
  const mapTopics = $derived<MapTopic[]>(
    shownTopics.map((x) => {
      const rows = rowsOf.get(x.topic) ?? [];
      const w = weightsOf(rows);
      const parts = rows.map((p, i) => ({ partition: p.partition, weight: w[i] }));
      return { topic: x.topic, weight: rows.length ? parts.reduce((n, p) => n + p.weight, 0) : (topicStats.get(x.topic)?.rate ?? 0), parts };
    }),
  );
  // The table of the positions: the most behind topics first, as many as the cards, and per topic the most behind partitions only past MAX_ROWS.
  const tableTopics = $derived([...shownTopics].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, TOPIC_CARDS));
  const tableRows = $derived(
    tableTopics.flatMap((tp) => {
      const r = rowsOf.get(tp.topic) ?? [];
      return r.length > MAX_ROWS ? [...r].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0)).slice(0, MAX_ROWS) : r;
    }),
  );
  // The frames drawn by the map (the others are gathered in one): the notes above it count these.
  const drawn = $derived(splitTopics(mapTopics).shown);
  const beyondCount = $derived(drawn.reduce((n, x) => n + (rowsOf.get(x.topic) ?? []).filter((p) => p.beyond_end).length, 0));
  const mapParts = $derived(shownTopics.reduce((n, x) => n + (sumOf.get(x.topic)?.partitions ?? rowsOf.get(x.topic)?.length ?? 0), 0));
  // Rule 17: the slope of a topic as an arrow, when its slope is already read for the map (never a new request); the first sign of the line says it.
  const arrowOf = (x: Topic): string => {
    const c = slopeLine(x.reading?.catchup, group?.at ?? Date.now()).charAt(0);
    return c === '↗' ? 'rising' : c === '↘' ? 'falling' : c === '→' ? 'stable' : '';
  };
  // The bars of the share table share one scale: the biggest lag of the table.
  const shareMost = $derived(Math.max(0, ...shareRows.rows.map((p) => p.lag ?? 0), ...shareTopicsOnly.map((x) => keptLagOf(x) ?? 0)));
  // The height of the map follows the number of topics read: small for one or two, the full one from ten.
  const mapFill = $derived(Math.min(1, Math.max(0.25, 0.25 + (0.75 * (shownTopics.length - 2)) / 8)));
  const noPositionCount = $derived(drawn.filter((x) => !(rowsOf.get(x.topic) ?? []).length).length);
</script>

{#if share && topic === undefined}
  <p class="muted small" data-testid="group-pg-note-share">{t('group.pg.note.share')}</p>
  <div class="columns" data-testid="group-share-view">
    <div class="main" data-testid="group-positions">
      {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
      <section class="panel zone" aria-label={t('group.share.partitions')} data-testid="group-share-partitions">
        <header>
          <h2>{t('group.share.partitions')}</h2>
          <span class="spacer"></span>
          {#if sharePartitions}<span class="muted small">{tn('unit.partitions', sharePartitions)}</span>{/if}
        </header>
        {#if shareRows.rows.length || shareTopicsOnly.length}
          <table class="data" data-testid="group-share-table">
            <thead>
              <tr>
                <th>{t('miniflow.topic')}</th>
                <th class="num">{t('group.commits.partition')}</th>
                <th class="num" use:tip={t('group.share.startHelp')} data-testid="group-share-start-head">{t('group.share.start')}</th>
                <th class="num">{t('group.share.end')}</th>
                <th class="num">{t('group.lag')}</th>
                <th class="num">{t('group.share.holders')}</th>
              </tr>
            </thead>
            <tbody>
              {#each shareRows.rows as p (`${p.topic}/${p.partition}`)}
                <tr data-testid="group-share-row" data-unreadable={p.lag === undefined}>
                  <td><a href={keep(crossing(cluster, name, p.topic))}>{p.topic}</a></td>
                  <td class="num">{p.partition}</td>
                  <td class="num" class:dash={p.start_offset === undefined}>{num(p.start_offset)}</td>
                  <td class="num" class:dash={p.end === undefined}>{num(p.end)}</td>
                  <td class="num" class:dash={p.lag === undefined} use:tip={p.lag === undefined ? t('group.lagUnreadable.tip', { cause: causeOf(p.topic) }) : undefined}>{#if p.lag && shareMost}<span class="barre" aria-hidden="true" data-testid="group-lag-bar"><i style:width={`${Math.max((p.lag / shareMost) * 100, 2)}%`}></i></span>{/if}{num(p.lag)}</td>
                  <td class="num" class:dash={p.members === undefined}>{p.members === undefined ? '—' : tn('group.share.holders', p.members)}</td>
                </tr>
              {/each}
              <!-- No partition was read: the topics are known, nothing else of them. -->
              {#each shareTopicsOnly as topic (topic)}
                {@const kept = keptLagOf(topic)}
                {@const notKept = at !== undefined ? t('group.share.notKept') : undefined}
                <tr data-testid="group-share-row" data-unreadable={kept === undefined}>
                  <td><a href={keep(crossing(cluster, name, topic))}>{topic}</a></td>
                  <td class="num dash" use:tip={notKept}>—</td>
                  <td class="num dash" use:tip={notKept}>—</td>
                  <td class="num dash" use:tip={notKept}>—</td>
                  {#if kept === undefined}
                    <td class="num dash" use:tip={t('group.lagUnreadable.tip', { cause: causeOf(topic) })}>—</td>
                  {:else}
                    <td class="num" data-testid="group-share-topic-lag">{#if kept && shareMost}<span class="barre" aria-hidden="true" data-testid="group-lag-bar"><i style:width={`${Math.max((kept / shareMost) * 100, 2)}%`}></i></span>{/if}{num(kept)}</td>
                  {/if}
                  <td class="num dash" use:tip={notKept}>—</td>
                </tr>
              {/each}
            </tbody>
          </table>
          {#if shareRows.cut > 0}<p class="muted small">{t('group.more', { n: num(shareRows.cut) })}</p>{/if}
          {#if at !== undefined && shareTopicsOnly.length}<p class="muted small" data-testid="group-share-notkept">{t('group.share.notKept')}</p>{/if}
        {:else}
          <p class="muted none">{t('group.noPosition')}</p>
        {/if}
      </section>
    </div>
    <aside class="panel zone" aria-label={t('group.members')} data-testid="group-share-members">
      <header><h2>{t('group.members')}</h2></header>
      <table class="data">
        <thead>
          <tr><th>{t('group.share.member')}</th><th class="num">{t('col.partitions')}</th></tr>
        </thead>
        <tbody>
          {#each members as m (m.id)}
            <tr data-testid="group-share-member">
              <td class="mono" title={`${m.id} · ${m.client_host.replace(/^\//, '')}`}>{m.client_id}</td>
              <td class="num">{num(assignedCount(m.assigned))}</td>
            </tr>
          {:else}
            <tr><td colspan="2" class="muted none" data-testid="group-share-no-member">{t('group.share.noMember')}</td></tr>
          {/each}
        </tbody>
      </table>
    </aside>
  </div>
{:else if !share}
  {#if part !== 'tree'}<div class="row subbar">
    <ViewSwitch items={views} valeur={sub} onchange={(id) => setSub(id as Sub)} />
    {#if cur === 'treemap' && !flow && topic === undefined}<span class="muted small" data-testid="group-map-count">{t('group.map.count', { topics: tn('unit.topics', shownTopics.length), parts: tn('unit.partitions', mapParts) })}</span>{/if}
  </div>{/if}
  {#if sub === 'map' && topic === undefined && group.axes}<GroupRadiography axes={group.axes} {by} />{/if}
  {#if sub === 'trajectory' && topic === undefined && group.axes}<Blocks label={t('group.axes.by')} choices={axisChoices} value={axisBy} onchange={(v) => router.set({ by: v })} name="group-by" />{/if}
  {#if sub === 'map' && topic === undefined}<Blocks label={t('group.form.label')} choices={formChoices} value={form === 'table' ? 'table' : 'map'} onchange={(v) => router.set({ form: v })} name="group-form" />{/if}
  {#if part === 'bar' || (cur === 'treemap' && flow)}
    <!-- The flow of the topic is the block's alone. -->
  {:else if sub === 'map' && form !== 'table' && topic === undefined && group.axes}
    {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
    {#if beyondCount > 0}<p class="muted small" data-testid="group-pg-note-beyond">{tn('group.pg.note.beyond', beyondCount)}</p>{/if}
    {#if manual}<p class="muted small" data-testid="group-pg-note-manual">{t('group.pg.note.manual')}</p>{/if}
    {#if noPositionCount > 0}<p class="muted small" data-testid="group-pg-note-nopos">{tn('group.pg.note.noPosition', noPositionCount)}</p>{/if}
    <GroupAxisMap positions={allPositions} by={axisBy} ctx={axisCtx} axes={group.axes} usualRate={group.summary.usual?.read_p95?.value ?? null} retentionMs={group.summary.retention_left?.retention_ms ?? null} now={group.at ?? Date.now()} onPick={pickPart} {manual} picked={partPicked} />
  {:else if cur === 'treemap' && topic === undefined}
    <!-- The map by partition, grouped by topic: a frame per topic, a cell per partition; a cell opens its sheet on the right. -->
    <div class="pgrids" data-testid="group-pgrids">
      <h3 class="maptitle" data-testid="group-map-title-block">{t('group.map.title')}</h3>
      {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
      {#if beyondCount > 0}<p class="muted small" data-testid="group-pg-note-beyond">{tn('group.pg.note.beyond', beyondCount)}</p>{/if}
      {#if manual}<p class="muted small" data-testid="group-pg-note-manual">{t('group.pg.note.manual')}</p>{/if}
      {#if noPositionCount > 0}<p class="muted small" data-testid="group-pg-note-nopos">{tn('group.pg.note.noPosition', noPositionCount)}</p>{/if}
      <PartitionMap
        topics={mapTopics}
        rowsOf={(x) => rowsOf.get(x) ?? []}
        level={levelOf}
        seconds={partSeconds}
        rateOf={(x) => topicStats.get(x)?.rate ?? 0}
        slopeOf={(x) => slopeLine(shownTopics.find((y) => y.topic === x)?.reading?.catchup, group?.at ?? Date.now())}
        holderOf={(p) => (p.member ? (clientOf.get(p.member) ?? p.member) : undefined)}
        {manual}
        picked={partPicked}
        onpick={pickPart}
        refOf={(x) => topicStats.get(x)?.ref ?? null}
        height={oneTopic ? 380 : mapTopics.length > 12 ? 520 : 440} />
    </div>
  {:else if cur === 'treemap'}
    <GroupTreemap
      current={topic}
      fill={mapFill}
      title={t('group.topics.treemapTitle')}
      help={t('group.tree.help')}
      items={shownTopics.map((x) => ({ key: x.topic, name: x.topic, lag: x.lag, rate: topicStats.get(x.topic)?.rate ?? 0, share: topicStats.get(x.topic)?.share, period: topicStats.get(x.topic)?.period, slope: slopeLine(x.reading?.catchup, group?.at ?? Date.now()) }))}
      usual={at === undefined ? group.summary.usual : undefined}
      links={(tp) => [
        { href: keep(`${base}/t/${enc(tp)}`), text: t('group.go.topic'), icon: 'topic', testid: 'group-tree-topic' },
        { href: keep(crossing(cluster, name, tp)), text: t('group.go.crossing'), icon: 'flows', testid: 'group-tree-crossing' },
      ]} />
  {:else if topic !== undefined}
    <!-- The time, the retention and the table of the topic are the block's alone. -->
  {:else if cur === 'retention'}
    {@render retentionView()}
  {:else if sub === 'trajectory'}
    <GroupTrajectory {cluster} {name} {at} win={router.query.get('win') ?? ''} summary={group.summary} by={axisBy} positions={allPositions} ctx={axisCtx} axes={group.axes ?? null} topicsTotal={(group.topics ?? []).length} />
    {@render momentsView()}
    {@render retentionView()}
  {:else if cur === 'curves'}
    {@render curvesView()}
  {:else if cur === 'heatmap'}
    {@render heatmapView()}
  {:else if cur === 'messages'}
    {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
      <LagTable positions={tableRows} members={members} {cluster} {name} {at} now={group.at ?? Date.now()} {keep} trendTopics={tableTopics.map((x) => x.topic)} by={sub === 'map' && group.axes ? axisBy : null} ctx={axisCtx} stuck={new Set((group.summary.stalled ?? []).filter((s) => s.partition !== undefined).map((s) => `${s.topic}/${s.partition}`))} />
    {#if shownTopics.length > TOPIC_CARDS}<p class="muted small" data-testid="group-topics-more">{t('group.topicsMore', { n: num(shownTopics.length - TOPIC_CARDS) })}</p>{/if}
  {:else if cur === 'time'}
  <section class="panel zone" aria-label={t('group.view.time')} data-testid="group-time">
    <header><h2>{t('group.time.title')}</h2></header>
    <p class="muted small why">{t('group.time.help')}</p>
    <p class="muted small" data-testid="group-time-window" data-ms={windowMs(router.query.get('win'))} data-at={at ?? 'now'}>
      {t('group.time.window', { d: duration(windowMs(router.query.get('win'))), to: at === undefined ? t('group.time.untilNow') : t('group.time.until', { at: dateTime(at) }) })}
    </p>
    <div class="trow scale" data-testid="group-time-scale" data-max={span}>
      <span></span>
      <span class="axis" aria-hidden="true">
        <i style:left="0">0</i>
        <i class="mark warn" style:left={`${at01(DELAY_WARN) * 100}%`}>{duration(DELAY_WARN * 1000)}</i>
        <i class="mark bad" style:left={`${at01(DELAY_BAD) * 100}%`}>{duration(DELAY_BAD * 1000)}</i>
        {#if span > DELAY_BAD}<i style:left="100%">{duration(span * 1000)}</i>{/if}
      </span>
      <span></span>
    </div>
    {#each timed.slice(0, MAX_ROWS) as x (x.topic)}
      {@const h = x.reading?.health ?? 'none'}
      {@const open = openTime.includes(x.topic)}
      <div class="trow {h}" data-testid="group-time-row" data-topic={x.topic} data-health={h} data-open={open}>
        <span class="who">
          <button class="fold" aria-expanded={open} aria-label={t('group.fold', { topic: x.topic })} onclick={() => toggleTime(x.topic)} data-testid="group-time-fold"><Icon name="chevron" size={13} /></button>
          <a class="name" href={keep(crossing(cluster, name, x.topic))}>{@render dot(h)}{x.topic}</a>
        </span>
        <span class="track time">
          {#if x.stat?.secs !== null && x.stat?.secs !== undefined}
            <i class="lo {h}" style:--w={at01(x.stat.secs)}></i>
          {/if}
          <b class="tick warn" style:left={`${at01(DELAY_WARN) * 100}%`}></b>
          <b class="tick bad" style:left={`${at01(DELAY_BAD) * 100}%`}></b>
        </span>
        <span class="v">
          <span class="delay" data-testid="group-time-delay" use:tip={x.stat?.ref ? t(x.stat.ref.source === 'usual' ? 'group.tree.refUsual' : 'group.tree.refMean', { r: `${num(Math.round(x.stat.ref.rate * 10) / 10)} msg/s` }) : x.lag > 0 ? t('group.tree.noRate') : undefined}>
            {x.stat?.secs === null || x.stat?.secs === undefined ? '—' : x.stat.secs < 1 ? t('group.tree.under1s') : `≈ ${duration(x.stat.secs * 1000)}`}<span class="muted small conv">{t('group.time.converted')}</span>
          </span>
          <span class="muted small">{saidOf(x.topic, x.reading)} · {lagWords(x.lag, rowsOf.get(x.topic) ?? [])}</span>
          {#if x.reading?.behind}<span class="muted small" data-testid="group-time-age">{t('group.behindLabel')} : {behindWords(x.reading.behind)}</span>{/if}
          <span class="gos">
            <a href={keep(`${base}/t/${enc(x.topic)}`)} data-testid="group-time-page"><Icon name="topic" size={13} /> {t('group.go.topic')}</a>
            <a href={keep(crossing(cluster, name, x.topic))} data-testid="group-time-crossing"><Icon name="flows" size={13} /> {t('group.go.crossing')}</a>
          </span>
        </span>
      </div>
      {#if open}
        {@const rows = partsOf(x.topic)}
        <ol class="bars cols tparts" class:adv={false} data-testid="group-time-parts">
          <li class="titles"><span class="p">{t('group.commits.partition')}</span><span>{t('group.col.lag')}</span><span class="v">{t('group.col.time')}</span><span>{t('group.col.member')}</span></li>
          {#each rows as p (p.partition)}
            {@const secs = partSeconds(x.topic, p.lag)}
            <li data-testid="group-time-partition">
              <span class="p">{p.partition}</span>
              <span class="track"><i class={h} style:--w={(p.lag ?? 0) / scale}></i></span>
              <span class="v" use:tip={tn('flow.lag', p.lag ?? 0)}>{secs === null ? '—' : `≈ ${duration(secs * 1000)}`}</span>
              <span class="mem">{p.member ? (clientOf.get(p.member) ?? p.member) : t('miniflow.noMember')}</span>
            </li>
          {:else}
            <li class="muted small">{t('group.noPosition')}</li>
          {/each}
        </ol>
      {/if}
    {:else}
      <p class="muted none">{topics.length ? t('group.nothing') : t('group.noPosition')}</p>
    {/each}
    {#if timed.length > MAX_ROWS}<p class="muted small">{t('group.topicsMore', { n: num(timed.length - MAX_ROWS) })}</p>{/if}
  </section>
  {/if}
{/if}

<style>
  .subbar {
    margin-bottom: var(--s2);
  }
  .pgrids {
    display: grid;
    gap: var(--s2);
    margin-top: var(--s3);
  }
  .maptitle {
    margin: 0;
    font-size: var(--t2);
  }
  .topiccards {
    display: grid;
    gap: var(--s2);
  }
  .gos {
    display: inline-flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    font-size: var(--t1);
  }
  .gos a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .mem {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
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
  .bars.cols li {
    grid-template-columns: 4.2rem minmax(0, 1fr) 5.5rem 11rem;
  }
  .bars.cols.adv li {
    grid-template-columns: 4.2rem minmax(0, 1fr) 5.5rem 11rem 11rem;
  }
  .bars li.titles {
    font-size: var(--t1);
    color: var(--muted);
    border-bottom: 1px solid var(--tile-border);
  }
  .bars li .adv {
    white-space: nowrap;
  }
  .tparts {
    margin: 0 0 var(--s1) var(--s5);
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .fold {
    all: unset;
    display: inline-flex;
    padding: var(--s1);
    cursor: pointer;
    border-radius: var(--r1);
    transition: transform 160ms var(--ease);
  }
  .fold:hover {
    background: var(--layer);
  }
  .fold[aria-expanded='true'] {
    transform: rotate(90deg);
  }
  .trow .gos {
    margin-top: 0;
  }
  .when {
    font-variant-numeric: tabular-nums;
  }
  .go {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--text);
    background: var(--panel);
  }
  .go:hover {
    text-decoration: none;
    border-color: var(--accent);
  }
  td.dash {
    color: var(--muted);
  }
  .columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 320px;
    gap: var(--s2);
    align-items: start;
  }
  @media (max-width: 1000px) {
    .columns {
      grid-template-columns: minmax(0, 1fr);
    }}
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
  .axis .mark {
    transform: translateX(-50%) !important;
  }
  .axis .mark.warn {
    color: var(--warn-ink);
  }
  .axis .mark.bad {
    color: var(--bad-ink);
  }
  .key {
    display: inline-flex;
    align-items: center;
  }
  .partial {
    margin: calc(-1 * var(--s1)) 0 0;
    padding: 0 var(--s3);
  }
  .total {
    font-size: var(--t1);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
  }
  .total.late {
    color: var(--warn-ink);
  }
  .why {
    margin: 0 0 var(--s1);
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
  .small {
    font-size: var(--t1);
  }
  .p {
    color: var(--muted);
    text-align: right;
    white-space: nowrap;
  }
  .barre {
    display: inline-block;
    width: 2rem;
    height: var(--s2);
    margin-right: var(--s2);
    vertical-align: middle;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .barre i {
    display: block;
    height: 100%;
    background: var(--warn);
  }
  .fleche {
    display: inline-block;
    flex: none;
    width: 0.6rem;
    height: 0.6rem;
    background: var(--muted);
  }
  .fleche.rising {
    clip-path: polygon(50% 0, 100% 100%, 0 100%);
    background: var(--bad);
  }
  .fleche.falling {
    clip-path: polygon(0 0, 100% 0, 50% 100%);
    background: var(--ok);
  }
  .fleche.stable {
    clip-path: polygon(0 35%, 100% 35%, 100% 65%, 0 65%);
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
  .track i.warn {
    background: var(--warn);
  }
  .track i.bad {
    background: var(--bad);
  }
  .v {
    text-align: right;
  }
  /* In time: a row per topic, the bounds of its delay against the thresholds. */
  .trow {
    display: grid;
    grid-template-columns: minmax(10rem, 22rem) minmax(0, 1fr) 18rem;
    gap: var(--s2);
    align-items: center;
    padding: var(--s1) 0;
    font-size: var(--t1);
    border-bottom: 1px solid var(--tile-border);
  }
  .trow.scale {
    position: static;
    padding: var(--s1) 0;
    border-bottom: none;
    background: none;
  }
  .trow .name {
    display: inline-flex;
    align-items: center;
    min-width: 0;
    color: var(--text);
    font-weight: 500;
    word-break: break-all;
  }
  .trow .v {
    display: grid;
    line-height: 1.2;
  }
  .conv {
    margin-left: var(--s1);
    font-weight: 400;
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
  .tick {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 1px;
  }
  .tick.warn {
    background: var(--warn);
  }
  .tick.bad {
    background: var(--bad);
  }
  .none {
    margin: 0;
  }
</style>
