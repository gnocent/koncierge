<script lang="ts">
  // A rebalance chosen in the History tab: the last departure and return drawn large, what the event says, and what only two readings can
  // say (who holds what before and after, the lag and the read rate around). Those are read for this rebalance alone, and again as long as
  // the 30 minutes after it are not over.
  import Ways from '../../../components/frame/Ways.svelte';
  import { untrack } from 'svelte';
  import Spark from '../../../components/Spark.svelte';
  import { api, type GroupDetail } from '../../../lib/api';
  import { eagerPhrase } from '../../../lib/groupSuite';
  import { count, DASH, list, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { timeOfDay } from '../../../lib/format';
  import { rebalanceCause, rebalanceLeaderOf } from '../../../lib/rebalances';
  import { enc } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { assignSlow } from '../../../lib/topology';
  import { assignWords } from '../../../lib/topologyText';
  import type { GroupModel } from '../../../lib/groupModel';
  import type { TabProps } from '../tabs';
  import { afterUnreadOf, AROUND_COLS, AROUND_S, laterOf, movedOf, movedTopics, nextDeparture, SETTLE_MS, sameAsBefore, swing, takenAfter, until, zoomOf, type Cycle } from './detail';
  import type { HistoryFacts } from './facts';
  import type { Told } from './pick';
  import Zoom from './Zoom.svelte';

  let {
    told,
    cycle,
    facts,
    model,
    cluster,
    name,
    base,
    keep,
    at,
    group,
  }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at' | 'group'> & { told: Told; cycle: Cycle | null; facts: HistoryFacts; model: GroupModel } = $props();

  // A capture sees a rebalance within this many seconds; the group has this long to settle before its members are read.
  const MARGIN_S = 15;
  const SETTLE_S = SETTLE_MS / 1000;
  const EVERY_MS = 60_000;

  const move = $derived(told.move);
  const d = $derived(told.event?.details ?? {});
  const lead = $derived(told.event && move.exact ? rebalanceLeaderOf(told.event) : {});
  const inCycle = $derived(cycle && (told.id === cycle.out.id || told.id === cycle.back.id) ? cycle : null);
  const zoom = $derived(
    inCycle
      ? zoomOf(
          inCycle,
          model.members.map((m) => {
            const own = group.group.members?.find((v) => v.id === m.id);
            return { key: own?.instance_id || m.client, name: m.label };
          }),
        )
      : null,
  );

  // « 6 s sur 411 » when one comes and goes regularly and it weighs; else when the next departure is due.
  const often = $derived(facts.often);
  const every = $derived(inCycle ? facts.story.mover?.every : undefined);

  const members = $derived.by(() => {
    const after = typeof d.members === 'number' ? d.members : typeof d.to === 'number' ? d.to : null;
    const before = typeof d.from === 'number' ? d.from : after === null ? null : after - move.joined.length + move.left.length;
    return `${count(before)} → ${count(after)}`;
  });

  const rows = $derived.by(() => {
    const out: { label: string; value: string; tone?: 'bad' | 'warn'; tip?: string; testid?: string; slow?: boolean }[] = [];
    const add = (label: Parameters<typeof t>[0], value: string, more: { tone?: 'bad' | 'warn'; tip?: string; testid?: string; slow?: boolean } = {}) => out.push({ label: t(label), value, ...more });
    if (!inCycle) add('ghistoryTab.d.took', move.exact && move.durationMs ? span(move.durationMs / 1000) : t('group.rebalanceList.unknownLength'));
    if (inCycle && every && often) add('ghistoryTab.d.often', t('ghistoryTab.d.oftenValue', { s: Math.round(inCycle.out.move.at - inCycle.out.move.from + inCycle.back.move.at - inCycle.back.move.from), every: Math.round(every) }), { tone: 'bad' });
    const [first, last] = inCycle ? [inCycle.out.event?.details, inCycle.back.event?.details] : [d, d];
    const [a, b] = [first?.previous_generation, last?.generation];
    if (typeof b === 'number') add('ghistoryTab.d.generation', typeof a === 'number' ? `${a} → ${b}` : String(b));
    if (typeof d.protocol === 'string' && d.protocol) add('ghistoryTab.d.assignor', d.protocol);
    if (move.exact) {
      add('ghistoryTab.d.by', lead.who ? short(lead.who) : DASH, { tip: lead.host ? `${lead.who} (${lead.host})` : undefined });
      const slow = lead.assignMs !== undefined && assignSlow(lead.assignMs);
      add('ghistoryTab.d.computed', lead.assignMs === undefined ? DASH : assignWords(lead.assignMs), { testid: 'group-rebalance-assign', slow, ...(slow ? { tone: 'warn' as const, tip: t('group.roles.assignSlow.tip') } : {}) });
    }
    add('ghistoryTab.d.members', members);
    if (told.event) add('ghistoryTab.d.cause', rebalanceCause(told.event));
    const next = inCycle && every && !often && at === undefined ? nextDeparture(inCycle.out.move.from, every, model.now) : null;
    if (next !== null) add('ghistoryTab.d.next', t('ghistoryTab.d.nextValue', { time: timeOfDay(next * 1000) }));
    return out;
  });
  const slowNote = $derived(lead.assignMs !== undefined && assignSlow(lead.assignMs));

  // ── what is read for this rebalance alone
  interface Read {
    key: string;
    lag: (number | null)[] | null;
    read: (number | null)[] | null;
    before: GroupDetail | null;
    after: GroupDetail | null;
    /** When no reading after the end is there: the last reading seen before it, and how often the cluster is read. */
    lastRead: { at: number; every?: number } | null;
    failed: { lag: boolean; read: boolean; members: boolean };
  }
  let last = $state.raw<Read | null>(null);
  const key = $derived(`${cluster}|${name}|${told.id}|${at}`);
  const read = $derived(last?.key === key ? last : null);
  const [from, to] = $derived([Math.floor(move.from), Math.ceil(move.at)]);

  // The group at the end of the rebalance and 30 s later; the reading it stands on may precede the end, and the next one is then asked
  // one rhythm later.
  async function afterOf(c: string, n: string, endMs: number, b: number, limit: number, event: Told['event']): Promise<{ group: GroupDetail | null; lastRead: Read['lastRead'] }> {
    const first = await api.group(c, n, Math.min((b + MARGIN_S * 2) * 1000, limit));
    const got = takenAfter(first, endMs, event);
    if (got) return { group: got, lastRead: null };
    const of = (g: GroupDetail) => (g.read_at === undefined ? null : { at: g.read_at, every: g.every_ms });
    // Bounded by the limit, the second date can be the first: the same answer is not asked twice.
    const secondAt = Math.min((b + MARGIN_S * 2) * 1000 + (first.every_ms ?? SETTLE_S * 1000), limit);
    if (secondAt <= Math.min((b + MARGIN_S * 2) * 1000, limit)) return { group: null, lastRead: of(first) };
    const second = await api.group(c, n, secondAt);
    const again = takenAfter(second, endMs, event);
    return { group: again, lastRead: again ? null : (of(second) ?? of(first)) };
  }

  async function load(c: string, n: string, k: string, a: number, b: number, date: number | undefined, topics: string[], signal: AbortSignal): Promise<boolean> {
    const limit = date ?? Date.now();
    if (limit < (b + SETTLE_S) * 1000) return false;
    const range = [(b - AROUND_S) * 1000, (b + AROUND_S) * 1000] as const;
    const pairs = topics.map((x) => `${n}|${x}`);
    const chunks = Array.from({ length: Math.ceil(pairs.length / 200) }, (_, i) => pairs.slice(i * 200, (i + 1) * 200));
    const [lag, rates, before, after] = await Promise.allSettled([
      api.grid(c, 'group_total', { keys: [n] }, ...range, AROUND_COLS).then((g) => g.rows[0]?.cells ?? null),
      Promise.all(chunks.map((keys) => api.grid(c, 'group_commit', { keys }, ...range, AROUND_COLS))).then((grids) => {
        const all = grids.flatMap((g) => g.rows);
        return all.length ? Array.from({ length: AROUND_COLS }, (_, i) => (all.some((r) => r.cells[i] !== null) ? all.reduce((s, r) => s + (r.cells[i] ?? 0), 0) : null)) : null;
      }),
      api.group(c, n, Math.min((a - MARGIN_S * 2) * 1000, limit)),
      afterOf(c, n, Math.round(move.at * 1000), b, limit, told.event),
    ] as const);
    if (signal.aborted) return false;
    const kept = last?.key === k ? last : null;
    const failed = { lag: lag.status === 'rejected', read: rates.status === 'rejected', members: before.status === 'rejected' || after.status === 'rejected' };
    last = {
      key: k,
      lag: lag.status === 'fulfilled' ? until(lag.value, b, limit / 1000) : (kept?.lag ?? null),
      read: rates.status === 'fulfilled' ? until(rates.value, b, limit / 1000) : (kept?.read ?? null),
      before: before.status === 'fulfilled' ? before.value : (kept?.before ?? null),
      after: after.status === 'fulfilled' ? after.value.group : (kept?.after ?? null),
      lastRead: after.status === 'fulfilled' ? after.value.lastRead : (kept?.lastRead ?? null),
      failed,
    };
    // Nothing more will come: the 30 minutes after the end are over, or the view is at a date.
    return !failed.lag && !failed.read && !failed.members && (date !== undefined || limit >= (b + AROUND_S) * 1000);
  }

  $effect(() => {
    const [c, n, k, a, b, date] = [cluster, name, key, from, to, at];
    const topics = untrack(() => model.topics.map((x) => x.name));
    const stop = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const again = async () => {
      const done = await load(c, n, k, a, b, date, topics, stop.signal);
      if (!done && !stop.signal.aborted && date === undefined) timer = setTimeout(again, EVERY_MS);
    };
    untrack(() => void again());
    return () => {
      stop.abort();
      clearTimeout(timer);
    };
  });

  /** The short name of the drawing, when the member is one of those there now. */
  const short = (client: string) => model.members.find((m) => m.client === client)?.label ?? client;
  const moved = $derived(movedOf(read?.before ?? null, read?.after ?? null));
  const memberName = (id: string) => short([read?.after, read?.before].flatMap((g) => g?.group.members ?? []).find((m) => m.id === id)?.client_id ?? id);
  const many = $derived(model.topics.length > 1);
  const parts = (l: { topic: string; partition: number }[]) => list(l.map((p) => (many ? `${p.topic} p${p.partition}` : `p${p.partition}`)));
  const spark = $derived([
    { id: 'lag', title: 'ghistoryTab.d.lag', failed: 'ghistoryTab.d.lagFailed', cells: read?.lag ?? null, down: read?.failed.lag, around: swing(read?.lag ?? null, from, to, 'max'), say: (v: number) => count(v), unit: 'ghistoryTab.d.swing' },
    { id: 'read', title: 'ghistoryTab.d.rate', failed: 'ghistoryTab.d.readFailed', cells: read?.read ?? null, down: read?.failed.read, around: swing(read?.read ?? null, from, to, 'min'), say: (v: number) => per(v), unit: 'ghistoryTab.d.swingRate' },
  ] as const);
  const sides = $derived([
    { id: 'before', title: 'group.rebalanceList.before', members: read?.before?.group.members },
    { id: 'after', title: 'group.rebalanceList.after', members: read?.after?.group.members },
  ] as const);
  const toMs = $derived(Math.round(move.at * 1000));
  // No reading of the cluster after the end yet: when the next is due, or that none came right after (a past view, or 30 minutes gone).
  // While the requests are not answered nothing is claimed: the dash of before.
  const afterUnread = $derived.by(() => {
    const [lastAt, every] = read?.lastRead ? [read.lastRead.at, read.lastRead.every] : [group.at, group.every_ms];
    const u = afterUnreadOf({ hasAfter: !!read?.after, failed: !!read?.failed.members, loaded: !!read, dated: at !== undefined, now: Date.now(), endMs: toMs, lastAt, every });
    if (!u) return null;
    return { missed: u.kind === 'missed', text: u.kind === 'missed' ? t('ghistoryTab.d.afterMissed') : u.kind === 'soon' ? t('ghistoryTab.d.afterSoon') : t('ghistoryTab.d.afterNext', { time: timeOfDay(u.at) }) };
  });
</script>

<div data-testid="group-rebalance-body">
  <h4>
    {#if zoom}{t('ghistoryTab.d.zoom')}{:else}{t(move.vague ? 'ghistoryTab.d.rebalanceAround' : 'ghistoryTab.d.rebalanceAt', { time: timeOfDay(toMs, !move.vague) })}{/if}
  </h4>
  {#if zoom}<Zoom {zoom} />{/if}
  <dl>
    {#each rows as r (r.label)}
      <dt>{r.label}</dt>
      <dd class={r.tone} data-testid={r.testid} data-slow={r.slow} use:tip={r.tip ?? ''}>{r.value}</dd>
    {/each}
  </dl>
  {#if !move.exact}<p class="muted" data-testid="group-rebalance-unseen" use:tip={t('ghistoryTab.moves.unseenTip')}>{t('ghistoryTab.moves.unseen')}</p>{/if}
  {#if slowNote}<p class="warn">{t('group.roles.assignSlow.tip')}</p>{/if}
  {#if group.eager}<p class="warn" data-testid="group-eager">{eagerPhrase(name, group.eager)}</p>{/if}

  {#if moved}
    {@const same = sameAsBefore(moved.count, move.left.length > 0 || !!inCycle)}
    <h5 data-testid="group-rebalance-moved-count">{same ? t('ghistoryTab.d.samePartitions') : tn('group.rebalanceList.moved', moved.count)}</h5>
    {#if many && moved.count}<p class="muted" data-testid="group-rebalance-moved-topics">{list(movedTopics(moved.members).map((x) => `${x.topic} : ${count(x.n)}`))}</p>{/if}
    {#each moved.members as m (m.id)}
      <p class="who"><b>{memberName(m.id)}</b>
        {#if m.lost.length}<span>{t('ghistoryTab.d.loses', { parts: parts(m.lost) })}</span>{/if}
        {#if m.gained.length}<span>{t('ghistoryTab.d.gains', { parts: parts(m.gained) })}</span>{/if}
      </p>
    {:else}
      <p class="muted">{t(same ? 'ghistoryTab.d.samePartitionsNote' : 'ghistoryTab.d.noChange')}</p>
    {/each}
  {:else if !afterUnread?.missed || read?.failed.members}
    <p class="muted" data-testid="group-rebalance-moved-count">{read?.failed.members ? t('ghistoryTab.d.membersFailed') : t('ghistoryTab.d.notYet')}</p>
  {/if}

  {#each sides as s (s.id)}
    <div data-testid="group-rebalance-{s.id}">
      <h5>{t(s.title)}</h5>
      {#if s.id === 'after' && afterUnread}
        <p class="muted" data-testid="group-rebalance-after-unread">{afterUnread.text}</p>
      {:else}
        {#each s.members ?? [] as m (m.id)}
          <p class="member" data-testid="group-rebalance-member" use:tip={[short(m.client_id) === m.client_id ? '' : m.client_id, m.client_host.replace(/^\//, ''), m.rack ? t('group.rebalanceList.rack', { rack: m.rack }) : '', m.instance_id ? t('group.rebalanceList.static', { id: m.instance_id }) : ''].filter(Boolean).join(' · ')}>{short(m.client_id)}</p>
        {:else}
          <p class="muted">{s.members === undefined && !read ? DASH : t('group.rebalanceList.noMembers')}</p>
        {/each}
      {/if}
    </div>
  {/each}

  {#each spark as s (s.id)}
    <h5>{t(s.title)}</h5>
    {#if s.down}<p class="warn">{t(s.failed)}</p>{/if}
    <p class="swing">{s.around ? t(s.unit, { a: s.say(s.around.before), b: s.say(s.around.worst) }) : DASH}{#if s.around && laterOf(s.cells) !== null}<span data-testid="group-rebalance-later">{' · '}{t('group.rebalanceList.later', { v: s.say(laterOf(s.cells)!) })}</span>{/if}</p>
    {#if s.cells}<Spark cells={s.cells} from={to - AROUND_S} step={(2 * AROUND_S) / AROUND_COLS} w={220} h={28} testid="group-rebalance-spark" name={t(s.title)} fmt={s.say} />{/if}
  {/each}

  <Ways ways={[
    { href: keep(`${base}/g/${enc(name)}`, { view: 'activity', at: String(toMs), rb: undefined }), more: t('ghistoryTab.d.thatTime'), testid: 'group-rebalance-history' },
    { href: keep(`${base}/flow`, { group: name, at: String(toMs) }), more: t('ghistoryTab.d.thatTime'), testid: 'group-rebalance-flow' },
  ]} />
</div>

<style>
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  h5 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
  }
  p {
    margin: 0 0 var(--s1);
    overflow-wrap: anywhere;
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
    overflow-wrap: anywhere;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  dd.bad {
    color: var(--bad-ink);
  }
  dd.warn,
  .warn {
    color: var(--warn-ink);
  }
  .who b,
  .who span {
    display: block;
  }
  .who span {
    padding-left: var(--s2);
  }
  .muted {
    color: var(--muted);
  }
  .swing {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
</style>
