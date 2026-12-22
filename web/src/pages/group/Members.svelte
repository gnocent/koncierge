<script lang="ts">
  // The Members view of a group: its sub-views (tree, machines, time) and the bars of the positions by member, beside the topics it
  // reads. Nothing is read here: the page gives the reading of the group and the figures derived from it, and keeps the gestures
  // (the callback opens the removal of a static member).
  import type { ComponentProps, Snippet } from 'svelte';
  import ViewSwitch from '../../components/frame/ViewSwitch.svelte';
  import GroupBrokers from '../../components/group/GroupBrokers.svelte';
  import MemberBalance from '../../components/group/MemberBalance.svelte';
  import GroupMachines from '../../components/GroupMachines.svelte';
  import GroupTreemap from '../../components/GroupTreemap.svelte';
  import Icon from '../../components/Icon.svelte';
  import MemberFacts from '../../components/group/MemberFacts.svelte';
  import MemberHolders from '../../components/group/MemberHolders.svelte';
  import EpochRail from '../../components/group/EpochRail.svelte';
  import TargetLegend from '../../components/group/TargetLegend.svelte';
  import type { GroupDetail, GroupHolders, GroupTopic, LagGrid, Position, Stall } from '../../lib/api';
  import GroupChain from '../../components/group/GroupChain.svelte';
  import { axisCtxOf } from '../../lib/groupAxes';
  import { brokerHref } from '../../lib/topology';
  import { dateTime, duration, num, timeOfDay } from '../../lib/format';
  import { clientName, holdersByMember } from '../../lib/groupClients';
  import { groupTarget } from '../../lib/groupTarget';
  import { t, tn } from '../../lib/i18n';
  import { crossing, enc, router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { MAX_ROWS, type Sub } from './shared';
  let { lagGrids = null, rebalances = [], pickPart, lag, cluster, base, name, at, keep, group, manual, share, streams, sub, setSub, partial, partialNote, memberStats, committed, matching, staleCount, stalledTopics, showStamps, ago, lagOf, advCol, scale, legendLine, bars, dot, shownMembers, ofMember, holders, holdersBy, stuckIn, sum, lagWords, assigned, needle, members, positions, orphans, shownTopics, topics, dotOf, saidOf, beyondSaid, rowsOf, stopped, memberPicked, pickMember }: {
    /** The hourly lag grids of the most behind topics, over 24 h (balance only), and the instants of the rebalances, in seconds. */
    lagGrids?: LagGrid[] | null;
    rebalances?: number[];
    pickPart?: (topic: string, partition: number) => void;
    lag: number;
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    group: GroupDetail;
    manual: boolean;
    share: boolean;
    streams: boolean;
    sub: Sub;
    setSub: (v: Sub) => void;
    partial: boolean;
    partialNote: string;
    memberStats: (ComponentProps<typeof GroupMachines>['members'][number] & { share?: number; period?: number })[];
    committed: { rows: { p: Position; at?: number; stall?: Stall }[]; cut: number };
    matching: number;
    staleCount: number;
    stalledTopics: Stall[];
    showStamps: boolean;
    ago: (ms: number) => string;
    lagOf: Snippet<[Position]>;
    advCol: boolean;
    scale: number;
    legendLine: Snippet;
    bars: Snippet<[Position[]]>;
    dot: Snippet<[string]>;
    shownMembers: NonNullable<GroupDetail['group']['members']>;
    ofMember: { by: Map<string, Position[]>; rest: Position[] };
    holders: GroupHolders | null | undefined;
    holdersBy: ReturnType<typeof holdersByMember>;
    stuckIn: (rows: Position[]) => number;
    sum: (rows: Position[]) => number;
    lagWords: (lag: number, rows: Position[]) => string;
    assigned: (a: Record<string, number[]> | undefined) => [string, number[]][];
    needle: string;
    members: NonNullable<GroupDetail['group']['members']>;
    positions: Position[];
    orphans: Position[];
    shownTopics: { topic: string; lag: number; reading?: GroupTopic }[];
    topics: { topic: string; lag: number; reading?: GroupTopic }[];
    dotOf: (topic: string, r: GroupTopic | undefined, h: string) => string;
    saidOf: (topic: string, r: GroupTopic | undefined) => string;
    beyondSaid: (topic: string, r: GroupTopic | undefined) => boolean;
    rowsOf: Map<string, Position[]>;
    stopped: boolean;
    /** The member whose sheet is open in the column on the right (its id), and the choice of one. */
    memberPicked: string | null;
    pickMember: (id: string) => void;
  } = $props();

  // Consumer protocol (Kafka 4.x) only: what each member holds against its target. Null for a classic or a share group, whose cards stay as they are.
  // A past date has neither epoch nor target (the group tells them only live): the cards are those of today and a line says why.
  const target = $derived(at === undefined ? groupTarget(group.group) : null);
  const consumer = $derived(group.group.type === 'consumer');
  // The first reading that saw a member behind: the start of what the rail tells. The cause is not known to the server.
  const behindSince = $derived(Math.min(Infinity, ...Object.values(group.lagging ?? {})));
  const nameOfMember = (id: string) => members.find((x) => x.id === id)?.client_id ?? id;
  // The bars of the table of the members (rule 17): the lag and the partitions of a member against the largest of the group, never a figure alone.
  const mostLag = $derived(Math.max(0, ...memberStats.map((m) => m.lag), sum(orphans)));
  // Consumer protocol: a partition that a member must still give up, or that another awaits, is not in any assignment the broker
  // tells; it is changing hands, and the member that gives it up may still read it. The zone says so when all of them are.
  const moving = $derived(new Set((target?.members ?? []).flatMap((x) => x.cells.filter((c) => c.kind !== 'kept').map((c) => `${c.topic}\u0000${c.partition}`))));
  const handover = $derived(orphans.length > 0 && orphans.every((p) => moving.has(`${p.topic}\u0000${p.partition}`)));
  const mostParts = $derived(Math.max(0, ...memberStats.map((m) => m.partitions)));
  const axisCtx = $derived(axisCtxOf(members, group.brokers));
  // The views of the members, the table last. A consumer group not manual reads two: the chain, then the balance.
  const views = $derived(!manual && !share ? [
    { id: 'chain', titre: t('group.members.view.chain'), picto: 'chain' as const, testid: 'group-sub-chain' },
    { id: 'balance', titre: t('group.members.view.balance'), picto: 'people' as const, testid: 'group-sub-balance' },
  ] : [
    { id: 'treemap', titre: t('group.members.view.treemap'), picto: 'overview' as const, testid: 'group-sub-treemap' },
    { id: 'machines', titre: t('group.members.view.machines'), picto: 'machine' as const, testid: 'group-sub-machines' },
    { id: 'time', titre: t('group.members.view.time'), picto: 'hourglass' as const, testid: 'group-sub-time' },
    { id: 'messages', titre: t('group.members.view.messages'), picto: 'configuration' as const, testid: 'group-sub-messages' },
  ]);
</script>

{#snippet orph()}
  {#if orphans.length}
    <section class="panel zone orphans" data-testid="group-orphans" data-handover={handover ? '' : undefined} aria-label={t(handover ? 'group.handover' : 'group.orphans')}>
      <header>
        <h2>{t(handover ? 'group.handover' : 'group.orphans')}</h2>
        <span class="spacer"></span>
        <span class="muted small">{tn('unit.partitions', orphans.length)}</span>
        <span class="total" class:late={sum(orphans) > 0}>{#if sum(orphans) > 0 && mostLag}<span class="barre" aria-hidden="true" data-testid="group-orphans-lag-bar"><i style:width={`${Math.max((sum(orphans) / mostLag) * 100, 2)}%`}></i></span>{/if}{lagWords(sum(orphans), orphans)}</span>
      </header>
      <p class="muted small why">{t(handover ? 'group.handoverHelp' : 'group.orphansHelp')}</p>
      {@render bars(orphans)}
    </section>
  {/if}
{/snippet}
{#snippet topicsAside()}
<aside class="panel zone" aria-label={t('group.topics')} data-testid="group-topics">
  <header><h2>{t('group.topics')}</h2></header>
  {#each shownTopics.slice(0, MAX_ROWS) as tp (tp.topic)}
    {@const h = tp.reading?.health ?? 'none'}
    <div class="topic {h}" data-testid={`group-topic-${tp.topic}`} data-health={h}>
      <a class="name" href={keep(crossing(cluster, name, tp.topic))} data-testid={`group-crossing-${tp.topic}`}>{@render dot(dotOf(tp.topic, tp.reading, h))}{tp.topic}</a>
      <span class="said small" class:beyond-end={beyondSaid(tp.topic, tp.reading)} data-testid="group-topic-said">{saidOf(tp.topic, tp.reading)} · {lagWords(tp.lag, rowsOf.get(tp.topic) ?? [])}</span>
      <span class="links">
        <a class="stop" href={keep(`${base}/t/${enc(tp.topic)}`, { tab: 'messages', group: name })} data-testid={`group-stop-${tp.topic}`}>
          <Icon name="list" size={13} /> {stopped ? t('group.stopped') : t('group.position')}
        </a>
        {#if at === undefined}<a class="stop" href={keep(`${base}/messages`, { topic: tp.topic, group: name })} use:tip={t('group.aroundHelp')} data-testid={`group-around-${tp.topic}`}><Icon name="search" size={13} /> {t('group.around')}</a>{/if}
        <a class="stop" href={keep(`${base}/t/${enc(tp.topic)}`)} data-testid={`group-topic-page-${tp.topic}`}><Icon name="topic" size={13} /> {t('group.topicPage')}</a>
      </span>
    </div>
  {:else}
    <p class="muted none">{topics.length ? t('group.nothing') : t('group.noPosition')}</p>
  {/each}
  {#if shownTopics.length > MAX_ROWS}<p class="muted small" data-testid="group-topics-more">{t('group.topicsMore', { n: num(shownTopics.length - MAX_ROWS) })}</p>{/if}
</aside>
{/snippet}

{#if !manual}
  <div class="row subbar">
    <ViewSwitch items={views} valeur={sub} onchange={(id) => setSub(id as Sub)} />
  </div>
{/if}
<!-- Without a balance to show (manual, share or empty group), the brokers are told here, at the head of the default view; with one, under it. -->
{#if (manual || sub === 'treemap') && group.brokers?.length}<GroupBrokers brokers={group.brokers} {base} {keep} />{/if}
{#if !manual && sub === 'chain'}
  <GroupChain {positions} ctx={axisCtx} usual={group.summary.usual?.read_p95?.value ?? null} {partial} filtered={needle !== ''} {partialNote} {lag} brokerHref={(id) => brokerHref(keep, base, id)} onPick={pickPart} onMember={pickMember} onMachine={() => router.set({ view: 'topics', sub: 'map', by: 'host' })} mapHref={keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'map' })} />
{:else if !manual && sub === 'balance'}
<div class="columns">
  <div class="main" data-testid="group-positions">
    <MemberBalance balance={group.balance} {members} topics={(group.topics ?? []).map((x) => x.topic)} live={group.live} {base} {keep} {positions} ctx={axisCtx} grids={lagGrids} {rebalances} onMember={pickMember} />
    {#if group.brokers?.length}<GroupBrokers brokers={group.brokers} {base} {keep} />{/if}
    {#if stalledTopics.length}
      <ul class="stalled" data-testid="group-stalled-topics">
        {#each stalledTopics as s (s.topic)}
          <li data-testid="group-stalled-topic">
            <a href={keep(crossing(cluster, name, s.topic))}>{s.topic}</a> · {t(s.no_commit ? 'group.staleTopicNever' : 'group.staleTopic', { since: timeOfDay(s.since) })}
          </li>
        {/each}
      </ul>
    {/if}
    {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
    {#if target}<EpochRail model={target} nameOf={nameOfMember} since={Number.isFinite(behindSince) ? behindSince : undefined} />
    {:else if consumer && at !== undefined}<p class="muted small" data-testid="group-target-note" data-why="dated">{t('group.target.dated')}</p>
    {:else if consumer && !members.length}<p class="muted small" data-testid="group-target-note" data-why="empty">{t('group.target.empty')}</p>
    {:else if !consumer && !share && !streams && members.length}<p class="muted small" data-testid="group-target-note" data-why="classic">{t('group.target.classic')}</p>
    {:else if share && members.some((x) => x.member_epoch !== undefined)}<p class="muted small" data-testid="group-target-note" data-why="share">{t('group.target.share')}</p>{/if}
    {#if target && target.members.some((x) => !x.bar && x.cells.length)}<TargetLegend />{/if}
    {#if orphans.length}{@render legendLine()}{/if}
    {@render orph()}
  </div>
  {@render topicsAside()}
</div>
{:else if !manual && sub === 'treemap'}
  {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
  <GroupTreemap
    member
    title={t('group.tree.titleMembers')}
    help={t('group.tree.helpMembers')}
    items={memberStats.map((m) => ({ key: m.id, name: m.name, lag: m.lag, rate: m.rate, share: m.share, period: m.period, note: `${tn('unit.partitions', m.partitions)} · ${m.host}` }))}
    usual={at === undefined ? group.summary.usual : undefined} />
{:else if !manual && sub === 'machines'}
  {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
  <GroupMachines members={memberStats} />
{:else if !manual && sub === 'time'}
  <section class="panel zone" aria-label={t('group.sub.time')} data-testid="group-members-time">
    <header><h2>{t('group.members.timeTitle')}</h2><span class="muted small">{t('group.tree.helpMembers')}</span></header>
    {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
    {#each [...memberStats].sort((a, b) => (b.secs ?? -1) - (a.secs ?? -1) || b.lag - a.lag) as m (m.id)}
      <div class="trow {m.cls ? '' : 'none'}" data-testid="group-member-time-row" data-member={m.id} data-level={m.cls ?? 'none'}>
        <span class="name">{m.name}<span class="muted small mono host">{m.host}</span>
          <button type="button" class="act small" onclick={() => pickMember(m.id)} aria-pressed={memberPicked === m.id} aria-label={t('group.md.pick', { id: m.name })} data-testid="group-member-pick">{t('group.md.open')}</button></span>
        <span class="track time"><i class="lo" style:--w={m.cls ? (Number(m.cls.slice(1)) + 1) / 40 : 0} style:background={m.cls ? `var(--hm-${m.cls})` : 'transparent'}></i></span>
        <span class="v">
          <span class="delay">{m.secs === null ? '—' : duration(m.secs * 1000)}</span>
          <span class="muted small">{tn('unit.partitions', m.partitions)} · {tn('flow.lag', m.lag)}</span>
        </span>
      </div>
    {:else}
      <p class="muted none">{t('group.noPosition')}</p>
    {/each}
  </section>
{:else}
<div class="columns">
  {#if manual}
    <div class="main" data-testid="group-positions">
      {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
      <section class="panel zone" data-testid="group-committed" aria-label={t('group.committed')}>
        <header>
          <h2>{t('group.committed')}</h2>
          <span class="spacer"></span>
          <span class="muted small">{tn('unit.partitions', matching)}</span>
          {#if staleCount}<span class="badge warn" data-testid="group-stale-count">{tn('group.stale', staleCount)}</span>{/if}
        </header>
        {#if stalledTopics.length}
          <ul class="stalled" data-testid="group-stalled-topics">
            {#each stalledTopics as s (s.topic)}
              <li data-testid="group-stalled-topic">
                <a href={keep(crossing(cluster, name, s.topic))}>{s.topic}</a> · {t(s.no_commit ? 'group.staleTopicNever' : 'group.staleTopic', { since: timeOfDay(s.since) })}
              </li>
            {/each}
          </ul>
        {/if}
        {#if committed.rows.length}
          <table class="data" data-testid="group-committed-table">
            <thead>
              <tr>
                <th>{t('miniflow.topic')}</th><th class="num">{t('group.commits.partition')}</th><th class="num">{t('group.col.position')}</th><th class="num">{t('group.lag')}</th>
                {#if showStamps}<th>{t('group.col.lastCommit')}</th>{/if}
              </tr>
            </thead>
            <tbody>
              {#each committed.rows as r (`${r.p.topic}/${r.p.partition}`)}
                <tr class:stale={!!r.stall} data-testid="group-committed-row" data-stale={!!r.stall}>
                  <td><a href={keep(crossing(cluster, name, r.p.topic))}>{r.p.topic}</a></td>
                  <td class="num">{r.p.partition}</td>
                  <td class="num">{r.p.commit === undefined ? '—' : num(r.p.commit)}</td>
                  <td class="num">{@render lagOf(r.p)}</td>
                  {#if showStamps}
                    <td class:ago={!!r.stall}>
                      {#if r.stall?.no_commit}{t('group.staleNever', { since: timeOfDay(r.stall.since) })}{:else}{r.at === undefined ? '—' : ago(r.at)}{#if r.stall}{' · '}{t('group.staleRow')}{/if}{/if}
                    </td>
                  {/if}
                </tr>
              {/each}
            </tbody>
          </table>
          {#if committed.cut > 0}<p class="muted small">{t('group.more', { n: num(committed.cut) })}</p>{/if}
        {:else}
          <p class="muted none">{t('group.noPosition')}</p>
        {/if}
      </section>
    </div>
  {:else}
    <div class="main" class:adv={advCol} data-testid="group-positions">
      {#if stalledTopics.length}
        <ul class="stalled" data-testid="group-stalled-topics">
          {#each stalledTopics as s (s.topic)}
            <li data-testid="group-stalled-topic">
              <a href={keep(crossing(cluster, name, s.topic))}>{s.topic}</a> · {t(s.no_commit ? 'group.staleTopicNever' : 'group.staleTopic', { since: timeOfDay(s.since) })}
            </li>
          {/each}
        </ul>
      {/if}
      <div class="scale" data-testid="group-scale" data-max={scale}>
        <span></span>
        <span class="axis" aria-hidden="true">
          <i style:left="0">0</i>
          <i style:left="50%">{num(scale / 2)}</i>
          <i style:left="100%">{num(scale)}</i>
        </span>
        <span class="v">{t('group.scale.unit')}</span>
        {#if advCol}<span class="adv">{t('group.lastAdvance')}</span>{/if}
      </div>
      {@render legendLine()}
      {#if partial}<p class="muted small partial" data-testid="group-positions-partial">{partialNote}</p>{/if}
      {#if share && members.some((x) => x.member_epoch !== undefined)}<p class="muted small" data-testid="group-target-note" data-why="share">{t('group.target.share')}</p>{/if}
      {#each shownMembers as m (m.id)}
        {@const rows = ofMember.by.get(m.id) ?? []}
        <section class="panel zone" data-testid="group-member" aria-label={m.client_id}>
          <header>
            <h2>{m.client_id}</h2>
            <button type="button" class="act small" onclick={() => pickMember(m.id)} aria-pressed={memberPicked === m.id} aria-label={t('group.md.pick', { id: m.client_id })} data-testid="group-member-pick">{t('group.md.open')}</button>
            <span class="muted mono host">{m.client_host.replace(/^\//, '')}</span>
            {#if m.instance_id}<span class="badge" data-testid="group-member-static" data-instance={m.instance_id}>{t('action.memberRemove.static.badge', { instance: m.instance_id })}</span>{/if}
            {#if !group.clients?.unread && !group.clients?.churning && group.clients?.new?.includes(clientName(m.client_id))}<span class="badge" data-testid="group-member-new" use:tip={t('group.clients.newMember.tip', { since: dateTime(group.clients.since_ms) })}>{t('group.clients.newMember')}</span>{/if}
            {#if share && m.member_epoch !== undefined}<span class="badge" data-testid="group-member-epoch">{t('group.target.epoch', { epoch: m.member_epoch })}</span>{/if}
            <MemberFacts member={m} leader={group.roles?.leader?.member === m.id} timeouts={group.timeouts?.[m.id]} />
            <span class="spacer"></span>
            <span class="muted small">{#if mostParts}<span class="barre neutre" aria-hidden="true" data-testid="group-member-parts-bar"><i style:width={`${Math.max((rows.length / mostParts) * 100, 2)}%`}></i></span>{/if}{tn('unit.partitions', rows.length)}</span>
            {#if stuckIn(rows)}<span class="badge warn" data-testid="group-member-stuck">{tn('group.noAdvance', stuckIn(rows))}</span>{/if}
            <span class="total" class:late={sum(rows) > 0}>{#if sum(rows) > 0 && mostLag}<span class="barre" aria-hidden="true" data-testid="group-member-lag-bar"><i style:width={`${Math.max((sum(rows) / mostLag) * 100, 2)}%`}></i></span>{/if}{lagWords(sum(rows), rows)}</span>
          </header>
          <MemberHolders {holders} by={holdersBy} id={m.id} instance={m.instance_id} />
          {#if rows.length}
            {@render bars(rows)}
          {:else if !needle}
            {#each assigned(m.assigned) as [topic, parts] (topic)}
              <p class="muted small">{t('group.assigned', { topic, partitions: parts.join(', ') })}</p>
            {:else}
              <p class="muted small">{t('group.noPartition')}</p>
            {/each}
          {/if}
        </section>
      {/each}
      {#if members.length > shownMembers.length}<p class="muted small" data-testid="group-members-more">{tn('group.membersMore', members.length - shownMembers.length)}</p>{/if}
      {@render orph()}
      {#if !positions.length && !members.length}
        <section class="panel zone"><p class="muted none">{t('group.noPosition')}</p></section>
      {/if}
    </div>
  {/if}

  {@render topicsAside()}
</div>
{/if}

<style>
  .subbar {
    margin-bottom: var(--s2);
  }
  .badge.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  ul.stalled {
    list-style: none;
    margin: 0;
    padding: var(--s1) var(--s3);
  }
  ul.stalled li {
    color: var(--warn-ink);
    font-weight: 600;
  }
  tr.stale td {
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
  tr.stale td.ago {
    color: var(--warn-ink);
    font-weight: 600;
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
  .token {
    display: inline-grid;
    place-items: center;
    min-width: 1.6em;
    height: 1.6em;
    border-radius: 50%;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
    background: linear-gradient(135deg, var(--accent-soft), color-mix(in srgb, var(--accent) 22%, var(--surface)));
    border: 1px solid var(--accent-ring);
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
  .barre.neutre i {
    background: var(--muted);
  }
  .total.late {
    color: var(--warn-ink);
  }
  .orphans {
    border-style: dashed;
    border-color: var(--warn);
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
  .stop {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .p {
    color: var(--muted);
    text-align: right;
    white-space: nowrap;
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
  .delay {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .track.time {
    height: 12px;
  }
  .none {
    margin: 0;
  }
</style>
