<script lang="ts">
  // The right column of the History tab: what is chosen says. A moment, a rebalance, an arrival, an alert, what somebody did, a lag caught up,
  // the commits, a machine or a member; with nothing chosen and nothing that disturbed the consumer group, it says so.
  import Ways from '../../../components/frame/Ways.svelte';
  import JustBefore from '../../../components/JustBefore.svelte';
  import { clusters } from '../../../lib/clusters.svelte';
  import { eventSentence, type Sentence } from '../../../lib/events';
  import { timeOfDay } from '../../../lib/format';
  import { story as dayStory } from '../../../lib/groupDay';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, hour, kilo, per, span, stretch, when } from '../../../lib/groupSay';
  import { t, tk, tn } from '../../../lib/i18n';
  import { clientsMoment } from '../../../lib/rebalances';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { GroupCommits, StoredEvent } from '../../../lib/api';
  import ActivityDetail from '../activity/Detail.svelte';
  import type { TabProps } from '../tabs';
  import { caughtOf, commitRows, cycleOf, momentTicks, type Pair, type Tick } from './detail';
  import { ruleKey } from './frame';
  import type { HistoryFacts } from './facts';
  import Move from './Move.svelte';
  import type { HistoryPick, Told } from './pick';

  let {
    pick,
    facts,
    moves,
    model,
    events,
    commits,
    cluster,
    name,
    base,
    keep,
    at,
    group,
  }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at' | 'group'> & {
    pick: HistoryPick | null;
    facts: HistoryFacts;
    moves: Told[];
    model: GroupModel;
    events: StoredEvent[];
    commits: GroupCommits | null;
  } = $props();

  const page = (extra: Record<string, string | undefined>) => keep(`${base}/g/${enc(name)}`, extra);
  const told = $derived(pick?.kind === 'move' ? moves.find((m) => m.id === pick.id) : undefined);
  const cycle = $derived(cycleOf(moves));
  // Read between two captures, somebody came and nobody left, under the protocol that does not stop the others.
  const arrival = $derived(
    told && !told.move.exact && told.move.joined.length && !told.move.left.length && (group.group.epoch ?? group.group.assignment_epoch) !== undefined ? told : null,
  );

  // ── an arrival
  const arrived = $derived.by(() => {
    if (!arrival) return null;
    const list = group.group.members ?? [];
    const own = list.find((m) => (m.instance_id || m.client_id) === arrival.move.joined[0]);
    const holder = list.find((m) => m !== own && m.to_give_up && Object.values(m.to_give_up).some((ps) => ps.length));
    const mine = model.members.find((m) => m.id === own?.id);
    const d = arrival.event?.details ?? {};
    const of = group.group.epoch ?? group.group.assignment_epoch;
    const waits = holder ? Object.values(holder.to_give_up ?? {}).flat().map((p) => `p${p}`).join(', ') : '';
    const rows: { label: string; value: string; bad?: boolean }[] = [{ label: t('ghistoryTab.d.arrived'), value: t('ghistoryTab.d.nextValue', { time: hour(arrival.move.at) }) }];
    const add = (label: Parameters<typeof t>[0], value: string, bad = false) => rows.push({ label: t(label), value, bad });
    add('ghistoryTab.d.machine', mine?.host ?? own?.client_host.replace(/^\//, '') ?? DASH);
    add('ghistoryTab.d.rack', mine?.rack ?? own?.rack ?? DASH);
    add('ghistoryTab.d.members', `${count(typeof d.from === 'number' ? d.from : null)} → ${count(typeof d.to === 'number' ? d.to : typeof d.members === 'number' ? d.members : null)}`);
    if (own?.member_epoch !== undefined && of !== undefined) add('ghistoryTab.d.epoch', t('ghistoryTab.d.epochValue', { own: own.member_epoch, of }), own.member_epoch < of);
    if (mine) add('ghistoryTab.d.readsNow', mine.partitions ? tn('ghistoryTab.who.partitions', mine.partitions) : t('ghistoryTab.d.readsNothing'), !mine.partitions);
    if (holder && waits) add('ghistoryTab.d.waits', t('ghistoryTab.d.waitsValue', { parts: waits, who: holder.client_id }), true);
    return { title: mine?.label ?? own?.client_id ?? arrival.move.joined[0], rows };
  });

  // ── an alert, or what somebody did
  const rung = $derived(pick?.kind === 'fact' ? [...facts.rung, ...facts.near].find((r) => r.key === pick.key) : undefined);
  // A line of the drawing that stands for one rule: all the times it rang.
  const episodes = $derived(pick?.kind === 'fact' ? (['own', 'near'] as const).flatMap((kind) => (kind === 'own' ? facts.rung : facts.near).filter((r) => ruleKey(kind, r) === pick.key)).sort((p, q) => Number(q.until === null) - Number(p.until === null) || q.since - p.since) : []);
  const done = $derived(pick?.kind === 'fact' && !rung ? facts.done.find((v) => v.mark.key === pick.key) : undefined);
  const doneEvent = $derived(done && done.mark.source === 'event' ? events.find((e) => e.id === done.mark.ref && e.ts_hi === done.mark.at && e.type === done.mark.type) : undefined);
  const said = $derived(doneEvent && doneEvent.type !== 'group_clients_changed' ? eventSentence(doneEvent) : undefined);
  const journal = (entry: number) => href(`${base}/journal`, { entry });
  const nobody = $derived(!group.group.members?.length);
  const unread = $derived(model.total.lag === null ? null : model.total.lag - (model.total.lost ?? 0));

  // ── the moment
  const moment = $derived(pick?.kind === 'moment' ? facts.moment : null);
  const ticks = $derived(moment ? momentTicks(moment) : []);
  const rate = (v: number | null) => per(v);
  const pair = ([a, b]: Pair, form: (v: number | null) => string) => `${form(a)} → ${form(b)}`;
  const tickName = (k: Tick) =>
    k.kind === 'others' ? tn('ghistoryTab.d.others', k.n) : k.kind === 'culprit' ? k.name : t(`ghistoryTab.d.${k.kind === 'commits' ? 'commitsMin' : k.kind}`);
  const tickValue = (k: Tick) =>
    k.kind === 'rebalances' ? count(k.n) : k.kind === 'members' ? `${count(k.n)} → 0` : k.kind === 'culprit' ? '' : pair(k.values, k.kind === 'commits' ? kilo : rate);
  const culprit = $derived(ticks.find((k) => k.kind === 'culprit'));
  const atMoment = $derived(moment ? String(Math.round(moment.at * 1000)) : undefined);

  const caught = $derived(pick?.kind === 'caught' && facts.caught ? caughtOf(model, facts.caught) : null);

  const short = (id: string, client: string) => model.members.find((m) => m.id === id)?.label ?? client;

  // ── the commits
  const list = $derived(commitRows(commits));
  const why = $derived(commits?.untracked || commits?.dropped || commits?.capped || (commits && commits.stream !== 'live') || facts.commits.why);
  const whyKey = $derived(
    commits?.untracked ? 'group.commits.why.untracked' : commits?.dropped ? 'group.commits.why.dropped' : commits?.capped ? 'group.commits.why.capped' : commits && commits.stream !== 'live' ? `group.commits.why.${commits.stream}` : facts.commits.why,
  );

  const object = $derived(pick?.kind === 'object' ? pick.choice : null);
  const before = $derived(router.num('before'));
  const convergence = $derived({ href: page({ view: 'members', axe: 'partitions' }), more: t('ghistoryTab.d.convergence') });
</script>

{#snippet sentence(s: Sentence)}
  {#each s.segs as seg, i (i)}{#if typeof seg === 'string'}{seg}{:else if 'topic' in seg}<span class="mono">{seg.topic}</span>{:else}<span>{seg.label}</span>{/if}{/each}
{/snippet}

{#snippet figures(rows: { label: string; value: string; bad?: boolean; testid?: string }[])}
  <dl>
    {#each rows as r (r.label)}
      <dt>{r.label}</dt>
      <dd class:bad={r.bad} data-testid={r.testid}>{r.value}</dd>
    {/each}
  </dl>
{/snippet}

<div class="column" data-testid="group-history-detail">
  {#if moment}
    <h4>{t('ghistoryTab.d.moment', { time: hour(moment.at) })}</h4>
    {#if moment.change}
      <div class="note">
        <b>{moment.change.text}</b>
        <span>{moment.change.by ? t('ghistoryTab.d.noteBy', { time: hour(moment.change.at), by: moment.change.by }) : hour(moment.change.at)}</span>
      </div>
    {/if}
    <p class="muted">{t('ghistoryTab.d.momentSub')}</p>
    <ul>
      {#each ticks as k (k.kind)}
        <li>
          <i class:good={k.good === true} class:unknown={k.good === null}>{k.good === null ? '–' : k.good ? '✓' : '✗'}</i>
          <span use:tip={k.kind === 'culprit' ? k.name : ''}>{tickName(k)}</span>
          <b class:bad={k.good === false}>{k.good === null ? t('ghistoryTab.d.unmeasured') : tickValue(k)}</b>
        </li>
      {/each}
    </ul>
    {#if culprit?.kind === 'culprit'}
      <div class="read">
        <span>{t(culprit.one ? 'ghistoryTab.d.due' : 'ghistoryTab.d.dueAll')}</span>
        <b>{pair(culprit.due, rate)}</b>
        {#each culprit.reads as r (r.id)}
          <span use:tip={r.name}>{culprit.one ? t('ghistoryTab.d.itReads') : t('ghistoryTab.d.reads', { who: short(r.id, r.name) })}</span>
          <b class:bad={r.values[0] !== null && r.values[1] !== null}>{pair(r.values, rate)}</b>
        {/each}
      </div>
    {/if}
    <Ways ways={[
      ...(culprit?.kind === 'culprit' ? [{ href: page({ view: 'members', lu: `host:${culprit.host}`, at: atMoment }), more: t('ghistoryTab.d.machineAt', { time: hour(moment.at) }) }] : []),
      { href: keep(`${base}/flow`, { at: atMoment }), more: t('ghistoryTab.d.clusterAt', { time: hour(moment.at) }) },
    ]} />
  {:else if arrival && arrived}
    <h4 use:tip={arrived.title}>{arrived.title}</h4>
    {@render figures(arrived.rows)}
    <Ways ways={[convergence]} />
  {:else if told}
    {#key told.id}
      <Move {told} {cycle} {facts} {model} {cluster} {name} {base} {keep} {at} {group} />
    {/key}
  {:else if pick?.kind === 'changes' && facts.changes}
    {@const own = facts.rung.filter((r) => r.type === 'group_rebalancing')}
    {@const stay = group.summary.rebalances?.longest_ms ?? 0}
    <h4 data-testid="group-history-changes">{t('ghistoryTab.d.changes')}</h4>
    {@render figures([
      { label: t('ghistoryTab.d.inHour'), value: count(facts.changes.count) },
      { label: t('ghistoryTab.d.lastChange'), value: facts.changes.last === null ? DASH : t('ghistoryTab.d.nextValue', { time: hour(facts.changes.last) }) },
      ...(stay > 0 ? [{ label: t('ghistoryTab.d.staying'), value: span(stay / 1000), bad: true }] : []),
      { label: t('ghistoryTab.d.groupEpoch'), value: String(group.group.assignment_epoch ?? group.group.epoch ?? DASH) },
      ...own.map((r) => ({ label: t('ghistoryTab.d.alert'), value: r.until === null ? t('ghistoryTab.d.ringsSince', { time: when(r.since, model.now) }) : stretch(r.since, r.until, model.now), bad: r.until === null })).slice(-1),
    ])}
    <p class="muted">{t('ghistoryTab.moves.unnamedTip')}</p>
    <Ways ways={[convergence]} />
  {:else if rung}
    <h4>{rung.long ?? rung.name}</h4>
    {@render figures([
      rung.until === null
        ? { label: t('ghistoryTab.d.since'), value: when(rung.since, model.now), bad: true }
        : { label: t('ghistoryTab.d.rang'), value: stretch(rung.since, rung.until, model.now) },
      { label: t('ghistoryTab.d.duration'), value: span((rung.until ?? model.now) - rung.since) },
      { label: t('ghistoryTab.d.about'), value: rung.on ? `${tk(`ghistoryTab.rung.on.${rung.on.kind}`, {}, rung.on.kind)} ${rung.on.name}` : name },
      ...(nobody ? [{ label: t((model.total.lost ?? 0) > 0 ? 'ghistoryTab.d.unreadKept' : 'ghistoryTab.d.unread'), value: count(unread), bad: true }] : []),
    ])}
  {:else if episodes.length}
    <h4>{episodes[0].long ?? episodes[0].name}</h4>
    <p class="muted">{t('ghistoryTab.d.times', { n: count(episodes.length) })}</p>
    <ul data-testid="group-history-episodes">
      {#each episodes as r, i (i)}
        <li>
          <span use:tip={r.on ? `${tk(`ghistoryTab.rung.on.${r.on.kind}`, {}, r.on.kind)} ${r.on.name}` : ''}>
            {r.until === null ? t('ghistoryTab.d.ringsSince', { time: when(r.since, model.now) }) : stretch(r.since, r.until, model.now)}{r.on ? `, ${r.on.name}` : ''}
          </span>
          <b class:bad={r.until === null}>{span((r.until ?? model.now) - r.since)}</b>
        </li>
      {/each}
    </ul>
  {:else if done}
    <div data-testid="group-moment" data-cause={doneEvent?.details.cause}>
      {#if doneEvent?.type === 'group_clients_changed'}
        <p data-testid="group-moment-clients">{clientsMoment(doneEvent)}</p>
      {:else}
        <p data-testid="group-moment-sentence">{#if said}{@render sentence(said)}{:else}{done.text}{/if}</p>
      {/if}
      {#if said && clusters.operates(cluster)}
        <Ways ways={said.segs.flatMap((s) => (typeof s !== 'string' && 'audit' in s ? [{ href: journal(s.audit), more: s.label, testid: 'group-moment-audit' }] : []))} />
      {/if}
      <p class="muted">{done.by ? t('ghistoryTab.d.noteBy', { time: when(done.at, model.now), by: done.by }) : when(done.at, model.now)}</p>
    </div>
  {:else if caught}
    <h4>{t('ghistoryTab.d.caught')}</h4>
    {@render figures([
      { label: t('ghistoryTab.d.from'), value: when(caught.from, model.now) },
      { label: t('ghistoryTab.d.to'), value: when(caught.to, model.now) },
      { label: t('ghistoryTab.d.peak'), value: caught.peak === null ? DASH : t('ghistoryTab.d.peakValue', { d: span(caught.peak) }) },
      { label: t('ghistoryTab.d.most'), value: caught.most === null ? DASH : tn('ghistoryTab.d.mostValue', caught.most, { n: count(caught.most) }) },
    ])}
  {:else if pick?.kind === 'commits'}
    <h4 data-testid="group-commits" data-source={commits?.source} data-stream={commits?.stream}>{t('ghistoryTab.d.commits')}</h4>
    {#if at !== undefined}<p class="muted" data-testid="group-commits-past">{t('group.commits.past')}</p>{/if}
    {#if at === undefined}
      {@render figures([
        { label: t('ghistoryTab.d.lastCommit'), value: facts.commits.last === null ? DASH : timeOfDay(facts.commits.last * 1000, true), testid: 'group-commits-last' },
        { label: t('ghistoryTab.d.perMin'), value: facts.commits.now === null ? DASH : per(facts.commits.now), testid: 'group-commits-rate' },
      ])}
    {/if}
    {#if commits}<p class="muted" data-testid="group-commits-source">{t(commits.source === 'stream' ? 'group.commits.fromStream' : 'group.commits.fromCaptures')}</p>{/if}
    {#if why && whyKey}<p class="muted" data-testid="group-commits-why">{tk(whyKey, { error: commits?.error ?? '' })}</p>{/if}
    {#if list.rows.length}
      <table>
        <tbody>
          {#each list.rows as r, i (`${r.topic}/${r.partition}`)}
            {#if model.topics.length > 1 && r.topic !== list.rows[i - 1]?.topic}
              <tr><th colspan="3" use:tip={r.topic}><span>{r.topic}</span></th></tr>
            {/if}
            <tr data-testid="group-commit-row">
              <td>p{r.partition}</td>
              <td>{count(r.offset)}</td>
              <td>{timeOfDay(r.at, true)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if list.more}<p class="muted">{t('group.commits.more', { n: count(list.more) })}</p>{/if}
    {/if}
  {:else if object}
    <ActivityDetail choice={object} {model} story={dayStory(model, events)} {cluster} {name} {base} {keep} {at} {group} />
  {:else if !pick}
    <p data-testid="group-history-calm">{t(facts.going ? 'ghistoryTab.d.going' : 'ghistoryTab.d.nothing')}</p>
  {/if}
  {#if before}
    <JustBefore {cluster} kind="group" {name} {before} />
  {/if}
</div>

<style>
  .column {
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  p {
    margin: 0 0 var(--s2);
  }
  .muted {
    color: var(--muted);
  }
  .bad {
    color: var(--bad-ink);
  }
  .note {
    display: grid;
    gap: var(--s1);
    margin-bottom: var(--s3);
    padding: var(--s2);
    border: 1.5px solid var(--accent);
    border-radius: var(--r2);
  }
  .note span {
    color: var(--muted);
  }
  ul {
    list-style: none;
    margin: 0 0 var(--s2);
    padding: 0;
  }
  li {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-height: 28px;
  }
  li span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  li b {
    margin-left: auto;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  i {
    flex: none;
    width: 17px;
    height: 17px;
    border-radius: 50%;
    background: var(--bad);
    color: var(--surface);
    font-size: var(--t1);
    font-weight: 600;
    line-height: 17px;
    font-style: normal;
    text-align: center;
  }
  i.good {
    background: var(--muted);
  }
  i.unknown {
    background: var(--border-strong);
  }
  .read {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s3) var(--s5);
  }
  .read span {
    overflow: hidden;
    color: var(--muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .read b {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0;
  }
  dt {
    color: var(--muted);
    white-space: nowrap;
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  table {
    width: 100%;
    margin-bottom: var(--s2);
    border-collapse: collapse;
    font-variant-numeric: tabular-nums;
  }
  th {
    max-width: 0;
    text-align: left;
    font-weight: 600;
  }
  th span {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  td {
    padding: 0;
  }
  td + td {
    text-align: right;
  }
</style>
