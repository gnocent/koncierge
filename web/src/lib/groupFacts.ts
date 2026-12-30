// What the six tabs of a consumer group have in common, calculated once: who is late, the last stretch of lag, whether it is unsettled and what to do.
// Pure: no Svelte, no DOM. No sentence is written here: an advice is a code, whose sentence is `gfacts.do.<code>` in the catalogue, and raw values.
import type { GroupDetail, GroupMember, Position } from './api/groups.ts';
import { countedTurns } from './countedTurns.ts';

/** The age from which a position is late, and the one from which it is at fault, ms. */
export const LATE_MS = 60_000;
export const BAD_MS = 300_000;

export type LateLevel = 'ok' | 'warn' | 'bad';

/** null: the age is not known, which is never "ok". */
export function lateLevel(ms: number | null | undefined): LateLevel | null {
  if (ms === null || ms === undefined) return null;
  return ms >= BAD_MS ? 'bad' : ms >= LATE_MS ? 'warn' : 'ok';
}

/** Read against produced: under this share an object does not keep up, as the server says it of the whole (`catchLoss`). */
export const KEEPS = 0.95;
export const keepsUp = (read: number | null, produced: number | null): boolean | null => (read === null || produced === null ? null : read >= KEEPS * produced);

/** Read faster than produced by more than what the server calls keeping pace: the lag goes down. */
const drains = (read: number, produced: number): boolean => read > (2 - KEEPS) * produced;

/** What is read and produced a second by these partitions, where both rates are known: the others compare nothing. null when none has both. */
export function paceOf(late: { read: number | null; produced: number | null }[]): { read: number; produced: number } | null {
  const both = late.filter((r): r is { read: number; produced: number } => r.read !== null && r.produced !== null);
  return both.length ? { read: both.reduce((a, r) => a + r.read, 0), produced: both.reduce((a, r) => a + r.produced, 0) } : null;
}

/** Messages an hour the lag gains at the rates of the moment, as the figures and the detail of a partition say it; 0: stable, which is also a
 *  lag the server says keeps pace while what is read stays within 5 % of what is produced, as the server judges it. null: a rate is not measured. */
export function hourlyGain(read: number | null, produced: number | null, keeping: boolean): number | null {
  if (read === null || produced === null) return null;
  return keeping && Math.abs(read - produced) <= (1 - KEEPS) * produced + 1e-9 ? 0 : Math.round((produced - read) * 3600);
}

/** The verdict of the server when it says something is wrong: the screen then says that word, never a good one of its own. */
export function serverWord<V extends string>(name: V | undefined): Exclude<V, 'healthy' | 'idle' | 'unknown'> | null {
  return name && name !== 'healthy' && name !== 'idle' && name !== 'unknown' ? (name as Exclude<V, 'healthy' | 'idle' | 'unknown'>) : null;
}

/** The key of that word: « caught by the retention » is said once messages are lost; before, when it is known that none is, « soon ». */
export function wordKey<V extends string>(name: V, g: { lost?: number; retention_left?: { lost?: boolean } }): `verdict.${V}` | 'verdict.retentionNear' {
  return name === 'retention' && g.retention_left && !g.retention_left.lost && !g.lost ? 'verdict.retentionNear' : `verdict.${name}`;
}

/** The kind of alert that colours a group whose verdict is good (a rule of the operators, a delay, a point of attention): « healthy » never
 *  stands in amber. null when the verdict says it all. */
export function colouredBy(name: string, level: { state: string; cause?: string } | undefined): string | null {
  if (name !== 'healthy' || !level?.cause || (level.state !== 'warn' && level.state !== 'bad')) return null;
  return level.cause === 'flow' ? 'group_late' : level.cause;
}

/** The key of a verdict that counts or filters groups, lost messages or not: of the retention, « threatened » is true of all of them. */
export const kindKey = <V extends string>(name: V): `verdict.${V}` | 'verdict.retentionAny' => (name === 'retention' ? 'verdict.retentionAny' : `verdict.${name}`);

/** « Nothing to do » is said of a group the server judged healthy or idle: not of one at fault, nor of one it could not judge. */
export const nothingToDo = (name: string | undefined): boolean => !name || name === 'healthy' || name === 'idle';

/** A position past the end of the log is never late; one whose age is not known is neither late nor up to date. */
export function isLate(p: Pick<Position, 'behind' | 'beyond_end'>): boolean {
  return !p.beyond_end && (p.behind ?? 0) >= LATE_MS;
}

/** Messages wait and nothing dates the oldest: neither late nor up to date. It is said apart, in grey, never counted with what keeps up. */
export function isUndated(p: Pick<Position, 'lag' | 'behind' | 'beyond_end'>): boolean {
  return !p.beyond_end && (p.lag ?? 0) > 0 && (p.behind === null || p.behind === undefined);
}

/** `since` and `until` in seconds. `open`: it began before what is read, so there is no `since`. No `until`: it lasts. */
export interface LagSpell {
  since?: number;
  until?: number;
  open: boolean;
}

/**
 * The last stretch of lag, from the worst age of each column, in seconds. `from`: the start of the first column, `step` its width, `now` the end of
 * what is read, all in seconds. A column not measured neither cuts a stretch nor begins one. null: no column was late.
 */
export function lagSpell(behind: (number | null)[], from: number, step: number, now: number): LagSpell | null {
  let first = -1; // the first late column of the last stretch
  let last = -1; // its last one
  let ended = true;
  let onTime = false; // a column up to date was measured before the stretch
  let seenOnTime = false;
  behind.forEach((v, i) => {
    if (v === null || from + i * step >= now) return;
    if (v < LATE_MS / 1000) {
      ended = true;
      seenOnTime = true;
      return;
    }
    if (ended) [first, onTime, ended] = [i, seenOnTime, false];
    last = i;
  });
  if (first < 0) return null;
  return {
    ...(onTime ? { since: from + first * step } : {}),
    ...(ended ? { until: Math.min(from + (last + 1) * step, now) } : {}),
    open: !onTime,
  };
}

const membersOf = (d: GroupDetail): GroupMember[] => d.group.members ?? [];
const givenUp = (m: GroupMember): number[] => Object.values(m.to_give_up ?? {}).flat();

/** "Unsettled": it rebalances without end, or a member holds back partitions. A late group keeps its own state, and so does one without member. */
export function isRestless(d: GroupDetail): boolean {
  const members = membersOf(d);
  if (!members.length || (d.positions ?? []).some(isLate)) return false;
  return !!d.summary.rebalances?.over || members.some((m) => givenUp(m).length > 0);
}

/** The part of a stored event that tells a rebalance. */
export interface RebalanceEvent {
  type: string;
  ts_hi: number;
  details: Record<string, unknown>;
}

/**
 * One thing to do. In `values`: `n` chooses the `.one`/`.other` form, `since` and `at` are dates in ms, `partitions` and `others` in a list are
 * partition numbers. `action` 'skip': the jump over the blocking message of `topic` and `partition` (and `others`).
 */
export interface Advice {
  code: string;
  values: Record<string, string | number | number[]>;
  action?: 'skip';
}

const sum = (l: Position[], of: (p: Position) => number | undefined) => l.reduce((a, p) => a + (of(p) ?? 0), 0);
const HEX_ID = /-([0-9a-f]{32}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$/;

/** What to do about a consumer group, the gravest first: the first is the one to show. `events`: the chronicle of the group. */
export function advice(d: GroupDetail, events: RebalanceEvent[] = []): Advice[] {
  const out: Advice[] = [];
  const add = (code: string, values: Advice['values'] = {}) => out.push({ code, values });
  const s = d.summary;
  const members = membersOf(d);
  const positions = d.positions ?? [];
  const manual = s.coordination === 'manual';

  for (const b of s.blocked ?? []) {
    const values: Advice['values'] = { topic: b.topic, partition: b.partition };
    if (b.lag !== undefined) values.lag = b.lag;
    if (b.since !== undefined) values.since = b.since;
    if (b.others?.length) values.others = b.others;
    out.push({ code: 'stuck', values, action: 'skip' });
  }
  // What the retention deletes before it is read: where, and when, is on the tab of the lag.
  if (s.verdict?.name === 'retention') add('retention');
  const lost = d.coord_lost;
  if (lost) add(lost.cause === 'aside' ? 'coordAside' : 'coordNoLeader', { since: lost.since, broker: lost.broker ?? '?' });
  // Stopped as lib/lag.ts says it of a manual group.
  if (manual && s.active === 'inactive' && (s.lag ?? 0) > 0) {
    if (s.indiscernible) add('manualIndiscernible', { n: s.lag! });
    else add('manualStopped', { n: s.lag! });
  }
  for (const g of d.static_gone ?? []) add('staticGone', { instance: g.instance, n: g.partitions.length, since: g.last_commit, at: g.not_before });

  // Of a manual group and of one whose coordinator is lost, Kafka tells no member: that is not "no member".
  const share = s.type === 'share';
  if (!members.length && !manual && !lost && !share) add(s.lost ? 'noMemberLost' : 'noMember');

  const past = positions.filter((p) => p.beyond_end);
  if (past.length) add('past', { n: past.length, topic: past[0].topic, messages: Math.max(...past.map((p) => p.beyond_end!)) });

  // One member that leaves again and again stops them all each time: what a machine reads at this moment is not its own doing.
  const name = (id: string) => members.find((m) => m.id === id)?.client_id ?? id.replace(HEX_ID, '');
  const turns = countedTurns(events);
  const gone = turns.flatMap((e) => (e.details.left ?? []) as string[]).map(name);
  const flaps = gone.length > 1 && new Set(gone).size === 1;

  // A share group: several members read one partition, and nothing is repositioned. One more, or one back, is all there is to do.
  if (share) {
    const late = s.verdict?.name === 'slow' || positions.some((p) => (p.behind ?? 0) >= LATE_MS);
    if (members.length && late) add('shareAdd', { n: s.partitions || positions.length });
    else if (!members.length && !lost && (s.lag ?? 0) > 0) {
      const gone = Math.max(0, ...events.filter((e) => e.type === 'group_members_changed' && !e.details.baseline && (e.details.left as unknown[] | undefined)?.length).map((e) => e.ts_hi));
      if (gone) add('shareRestart', { since: gone });
      else add('shareRestartUnknown');
    }
  } else if (members.length) {
    unheldAdvice();
    if (!(flaps && s.rebalances?.over)) lagAdvice();
    membershipAdvice();
  }

  // Without « nothing », the column says that no advice is known.
  if (!out.length && nothingToDo(s.verdict?.name)) add('none');
  return out;

  // Partitions with messages that no member holds, in a group that is settled and whose shares are all known: nobody will ever read them.
  function unheldAdvice() {
    if (s.state !== 'Stable' || members.some((m) => !m.assigned)) return;
    const gone = new Set((d.static_gone ?? []).flatMap((g) => g.partitions));
    const rows = positions.filter((p) => !p.member && !p.beyond_end && (p.lag ?? 0) > 0 && !gone.has(`${p.topic}/${p.partition}`));
    if (!rows.length) return;
    const lag = (topic: string) => sum(rows.filter((p) => p.topic === topic), (p) => p.lag);
    const topics = [...new Set(rows.map((p) => p.topic))].sort((a, b) => lag(b) - lag(a) || a.localeCompare(b));
    const values = { topic: topics[0], messages: sum(rows, (p) => p.lag) };
    // The positions may be a page, the worst first: what the members are assigned is whole.
    const whole = !members.some((m) => m.assigned?.[topics[0]]?.length);
    if (positions.length < d.positions_total) Object.assign(values, { atLeast: 1 });
    if (topics.length > 1 || whole) add('unheldTopic', { ...values, n: topics.length });
    else add('unheld', { ...values, partitions: rows.map((p) => p.partition).sort((a, b) => a - b) });
  }

  // Every member behind, each by the same share: no machine is at fault, there are not enough of them. Otherwise the machine.
  function lagAdvice() {
    const held = members.map((m) => ({ host: m.client_host, rows: positions.filter((p) => p.member === m.id) }));
    const late = held.filter((m) => m.rows.some(isLate));
    if (!late.length || topicAdvice(held.map((m) => m.rows))) return;
    const machines = [...new Set(late.map((m) => m.host))].map((host) => {
      const rows = held.filter((m) => m.host === host).flatMap((m) => m.rows);
      return { host, lag: sum(rows, (p) => p.lag), read: sum(rows, (p) => p.rate), produced: sum(rows, (p) => p.produced) };
    });
    machines.sort((a, b) => b.lag - a.lag || a.host.localeCompare(b.host, undefined, { numeric: true }));
    const read = sum(positions, (p) => p.rate);
    const produced = sum(positions, (p) => p.produced);
    const shares = held.filter((m) => sum(m.rows, (p) => p.produced) > 0).map((m) => sum(m.rows, (p) => p.rate) / sum(m.rows, (p) => p.produced));
    const all = held.every((m) => !m.rows.length || m.rows.some(isLate));
    if (all && members.length > 1 && read > 0 && produced > 0 && Math.max(...shares) - Math.min(...shares) < 0.15) {
      // As much as is produced, to a percent: the lag does not move, as the figures at the top say; over 5 % more, it is being absorbed.
      if (read >= 0.99 * produced) return add(drains(read, produced) ? 'catchingUp' : 'keepingPace');
      // The server counts them: rates over one window, and the members that can work (assignor, tasks), not the sum of the partitions.
      const n = d.members_need;
      if (!n) return;
      const values: Advice['values'] = { n: n.members, percent: n.percent, need: n.need };
      if (n.capped) add(n.by === 'tasks' ? 'addMembersCappedTasks' : n.by === 'widest_topic' ? 'addMembersCappedWidest' : 'addMembersCapped', { ...values, partitions: n.cap });
      else add('addMembers', values);
      return;
    }
    const slow = machines[0];
    if (!slow.produced) add('slowMachineQuiet', { host: slow.host });
    else if (slow.read >= slow.produced) add(drains(slow.read, slow.produced) ? 'catchingUp' : 'keepingPace');
    else if (Math.abs(slow.read / slow.produced - 0.5) < 0.05) add('slowMachineHalf', { host: slow.host });
    else add('slowMachine', { host: slow.host, percent: Math.round((100 * slow.read) / slow.produced) });
  }

  // A topic late as a whole, whose readers keep up with the rest of what they hold: neither they nor their machines are at fault.
  function topicAdvice(held: Position[][]) {
    const blocked = new Set((s.blocked ?? []).map((b) => `${b.topic}/${b.partition}`));
    const late = held.flat().filter((p) => isLate(p) && !blocked.has(`${p.topic}/${p.partition}`));
    const fine = held.flat().filter((p) => !isLate(p));
    const topics = [...new Set(late.map((p) => p.topic))];
    if (!late.length || held.some((l) => l.some(isLate) && l.every(isLate)) || fine.some((p) => topics.includes(p.topic))) return false;
    if (sum(fine, (p) => p.rate) < KEEPS * sum(fine, (p) => p.produced)) return false;
    const read = sum(late, (p) => p.rate), produced = sum(late, (p) => p.produced);
    if (read && read >= KEEPS * produced) return false;
    const lag = (topic: string) => sum(late.filter((p) => p.topic === topic), (p) => p.lag);
    const topic = topics.sort((a, b) => lag(b) - lag(a) || a.localeCompare(b))[0];
    if (read) add('slowTopic', { topic, n: topics.length, percent: Math.round((100 * read) / produced) });
    else add('unreadTopic', { topic, n: topics.length, messages: sum(late, (p) => p.lag) });
    return true;
  }

  // The partitions allow no better split, whatever the assignor: what would even it is a number of partitions or of members, both from the server.
  function cutAdvice({ members: held = [], even }: NonNullable<GroupDetail['balance']>) {
    const values = { total: held.reduce((n, m) => n + m.partitions, 0), members: held.length };
    const counts = even?.members ?? [];
    if (!even?.partitions && !counts.length) return add('bestShare', values);
    const topics = d.topics ?? [];
    add('evenShare', { ...values, partitions: even!.partitions, counts, ...(topics.length === 1 ? { topic: topics[0].topic } : {}) });
  }

  function membershipAdvice() {
    const holder = members.find((m) => givenUp(m).length > 0);
    if (holder) {
      const topics = Object.values(holder.to_give_up ?? {}).filter((l) => l.length).length;
      add('holder', { member: holder.client_id, partitions: givenUp(holder), n: givenUp(holder).length, ...(topics > 1 ? { topics } : {}) });
    }

    const r = s.rebalances;
    if (flaps) add('flapping', { member: gone[0], n: gone.length, since: turns[0].ts_hi });
    // Without end, and the events do not point at one member: the one that moved most, else none that Kafka names.
    else if (r?.over && r.top_member) add('churnMost', { member: name(r.top_member), moves: r.top_member_moves ?? 0, n: r.count });
    else if (r?.over) add(r.source === 'epoch' ? 'churnUnnamed' : 'churn', { n: r.count });

    // Range shares each topic out on its own, from the first member: topics smaller than the group never reach the last ones.
    const idle = members.some((m) => !Object.values(m.assigned ?? {}).flat().length);
    if (idle && s.protocol === 'range' && d.positions_total >= members.length) {
      const widest = Math.max(0, ...(d.topics ?? []).map((t) => t.partitions));
      add('range', { n: widest });
    }

    // No assignor shipped with Kafka weighs the messages: what evens a share out is the keys, when a few partitions take most of them.
    if (d.balance?.state === 'unbalanced' && !positions.some(isLate)) {
      const hot = hottest();
      if (hot) add('hotPartitions', { partitions: hot.partitions, times: hot.times, n: hot.partitions.length, ...((d.topics ?? []).length > 1 ? { topic: hot.topic } : {}) });
      else if (d.balance.cause === 'partitions') cutAdvice(d.balance);
      else {
        // Caused by the assignment, with rates: the busiest member's rate and what a better share would give it.
        const { cause, fair_rate: fair, worst_x: w, best_x: b } = d.balance;
        const [worst, best] = cause === 'assignment' && fair !== undefined && w !== undefined && b !== undefined ? [Math.round(w * fair), Math.round(b * fair)] : [0, 0];
        if (worst !== best) add('unbalanced', { worst, best, total: (d.balance.members ?? []).reduce((n, m) => n + m.partitions, 0), members: members.length });
        else add('unbalanced');
      }
    }
  }

  // A partition is hot against the others of its own topic: between two topics, one that receives more is no fault of the keys.
  function hottest(): { topic: string; partitions: number[]; times: number } | null {
    const by = new Map<string, Position[]>();
    for (const p of positions) by.set(p.topic, [...(by.get(p.topic) ?? []), p]);
    let worst: { topic: string; partitions: number[]; times: number } | null = null;
    for (const [topic, rows] of by) {
      const rates = rows.map((p) => p.produced ?? 0).sort((a, b) => a - b);
      const usual = rates[rates.length >> 1];
      const hot = rows.filter((p) => usual && (p.produced ?? 0) > 3 * usual).sort((a, b) => b.produced! - a.produced!);
      const rest = sum(rows.filter((p) => !hot.includes(p)), (p) => p.produced) / (rows.length - hot.length);
      const times = hot.length && rest > 0 ? Math.round(hot[0].produced! / rest) : 0;
      if (times > (worst?.times ?? 0)) worst = { topic, partitions: hot.map((p) => p.partition).sort((a, b) => a - b), times };
    }
    return worst;
  }
}

/** Whether a consumer group is late: by its partitions, else, at a date long past that keeps none, by the age of its topics. One
    rule for Activity and Lag. */
export const groupLate = (total: { late: number; behind: number | null }, rows: number): boolean =>
  rows ? total.late > 0 : total.late > 0 || (total.behind !== null && total.behind >= LATE_MS / 1000);
