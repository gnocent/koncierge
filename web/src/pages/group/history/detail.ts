// What the right column of the History tab says of what is chosen, as values: no sentence is written here. Pure: no Svelte, no DOM.
// Times are in seconds. A figure that is not measured is null, never 0.
import type { GroupCommits, GroupDetail } from '../../../lib/api/groups.ts';
import type { LagSpell } from '../../../lib/groupFacts.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';
import type { Around } from '../../../lib/groupStory.ts';
import type { Moment } from './facts.ts';
import type { StoredEvent } from '../../../lib/api/alerts.ts';
import type { Told } from './pick.ts';

/** The last departure and the return of who left; `pad`: the stable time drawn before the departure. */
export interface Cycle { out: Told; back: Told; pad: number }

export function cycleOf(moves: Told[]): Cycle | null {
  const spans = moves.filter((m) => m.move.exact);
  const back = [...spans].reverse().find((m) => m.move.joined.length);
  if (!back) return null;
  const out = [...spans].reverse().find((m) => m.move.left.length && m.move.at < back.move.at);
  if (!out || !out.move.left.some((k) => back.move.joined.includes(k))) return null;
  const before = [...spans].reverse().find((m) => m.move.at <= out.move.from);
  const pad = before ? Math.max(0, Math.min(out.move.from - before.move.at, (back.move.at - out.move.from) * 0.4)) : 0;
  return { out, back, pad };
}

/** A member of the zoom; `key`: its name in the story. */
export interface Actor { key: string; name: string }
export interface ZoomRow {
  name: string;
  gone: boolean;
  /** Set on the line that counts the members not drawn one by one. */
  others?: number;
  reading: [number, number][];
  stopped: [number, number][];
  absent: [number, number][];
}
export interface Zoom { from: number; to: number; rows: ZoomRow[]; phases: [{ from: number; to: number; s: number }, { from: number; to: number; s: number }] }

/** Past this many members, the one who left is drawn and the others are one line. */
export const ZOOM_MEMBERS = 10;

/** Who reads, who is stopped and who is away, second by second, from the departure to the end of the return. */
export function zoomOf({ out, back, pad }: Cycle, members: Actor[]): Zoom {
  const [p, q] = [out.move, back.move];
  const from = p.from - pad;
  const gap: [number, number][] = q.from - p.at > 0.5 ? [[p.at, q.from]] : [];
  const lead: [number, number][] = pad > 0 ? [[from, p.from]] : [];
  const row = (name: string, gone: boolean): ZoomRow => ({
    name,
    gone,
    reading: gone ? lead : [...lead, ...gap],
    stopped: gone ? [[q.from, q.at]] : [[p.from, p.at], [q.from, q.at]],
    absent: gone ? [[p.from, q.from]] : [],
  });
  // One who left and is not there any more still has its line.
  const actors = [...members, ...p.left.filter((k) => !members.some((m) => m.key === k)).map((k) => ({ key: k, name: k }))];
  let rows = actors.map((m) => row(m.name, p.left.includes(m.key)));
  if (rows.length > ZOOM_MEMBERS) {
    const gone = rows.filter((r) => r.gone);
    const others = rows.length - gone.length;
    rows = [...gone, { ...row('', false), others }];
  }
  const phase = (m: typeof p) => ({ from: m.from, to: m.at, s: m.at - m.from });
  return { from, to: q.at, rows, phases: [phase(p), phase(q)] };
}

export interface Changed { id: string; lost: { topic: string; partition: number }[]; gained: { topic: string; partition: number }[] }

/** The partitions that changed hands between two readings, by member. Null: one of the two readings is missing. */
export function movedOf(before: GroupDetail | null, after: GroupDetail | null): { count: number; members: Changed[] } | null {
  if (!before || !after) return null;
  const owners = (g: GroupDetail) => {
    const out = new Map<string, { id: string; topic: string; partition: number }>();
    for (const m of g.group.members ?? []) for (const [topic, ps] of Object.entries(m.assigned ?? {})) for (const partition of ps) out.set(`${topic}/${partition}`, { id: m.id, topic, partition });
    return out;
  };
  const [b, a] = [owners(before), owners(after)];
  const by = new Map<string, Changed>();
  const of = (id: string) => {
    let c = by.get(id);
    if (!c) by.set(id, (c = { id, lost: [], gained: [] }));
    return c;
  };
  let count = 0;
  for (const k of new Set([...b.keys(), ...a.keys()])) {
    const [x, y] = [b.get(k), a.get(k)];
    if (x?.id === y?.id) continue;
    count++;
    if (x) of(x.id).lost.push({ topic: x.topic, partition: x.partition });
    if (y) of(y.id).gained.push({ topic: y.topic, partition: y.partition });
  }
  const order = (p: Changed['lost']) => p.sort((s, t) => s.topic.localeCompare(t.topic) || s.partition - t.partition);
  for (const c of by.values()) order(c.lost), order(c.gained);
  return { count, members: [...by.values()] };
}

/** Nothing moved between the before and the after, but someone left: the same partitions as before say little, they may have changed hands in between. */
export const sameAsBefore = (count: number, someoneLeft: boolean): boolean => count === 0 && someoneLeft;

/** The topics of the partitions that changed hands, the most moved first. */
export function movedTopics(members: Changed[]): { topic: string; n: number }[] {
  const by = new Map<string, Set<number>>();
  for (const m of members) for (const p of [...m.lost, ...m.gained]) (by.get(p.topic) ?? by.set(p.topic, new Set()).get(p.topic)!).add(p.partition);
  return [...by].map(([topic, ps]) => ({ topic, n: ps.size })).sort((a, b) => b.n - a.n || a.topic.localeCompare(b.topic));
}

/** The lag and the read rate are read from 30 min before the end of a rebalance to 30 min after. */
export const AROUND_S = 1800;
/** A rebalance is read around 30 s after its end, not before. */
export const SETTLE_MS = 30_000;
export const AROUND_COLS = 12;

/** The value before the start and the worst one from it on. `from` and `to`: the rebalance. Null: one of the two is not measured. */
export function swing(cells: (number | null)[] | null, from: number, to: number, worst: 'max' | 'min'): { before: number; worst: number } | null {
  if (!cells) return null;
  const step = (2 * AROUND_S) / AROUND_COLS;
  const at = (i: number) => to - AROUND_S + (i + 0.5) * step;
  const known = [...cells.keys()].filter((i) => cells[i] !== null);
  const before = known.filter((i) => at(i) < from).pop();
  const after = known.filter((i) => at(i) >= from).map((i) => cells[i] as number);
  if (before === undefined || !after.length) return null;
  return { before: cells[before] as number, worst: worst === 'max' ? Math.max(...after) : Math.min(...after) };
}

/** The lag or the rate 15 minutes after the end of a rebalance, when the readings go so far. */
export const laterOf = (cells: (number | null)[] | null): number | null => cells?.[Math.floor((AROUND_S + 900) / ((2 * AROUND_S) / AROUND_COLS))] ?? null;

/** The cells that end after `limit`, the date of the view, are not told. */
export const until = (cells: (number | null)[] | null, to: number, limit: number): (number | null)[] | null =>
  cells && cells.map((v, i) => (to - AROUND_S + i * ((2 * AROUND_S) / AROUND_COLS) < limit ? v : null));

/** A lag caught up: when, how old at most and how many messages at most, over its columns. */
export function caughtOf(model: Pick<GroupModel, 'win' | 'total'>, spell: LagSpell): { from: number; to: number; peak: number | null; most: number | null } | null {
  const { from: start, step } = model.win;
  if (spell.until === undefined) return null;
  const [from, to] = [spell.since ?? start, spell.until];
  const highest = (cells: (number | null)[]) => {
    const known = cells.filter((v, i): v is number => v !== null && start + (i + 1) * step > from && start + i * step < to);
    return known.length ? Math.max(...known) : null;
  };
  return { from, to, peak: highest(model.total.behindCells), most: highest(model.total.lagCells) };
}

export const COMMIT_ROWS = 10;

/** The last commit of the partitions, the oldest first; `more`: those not listed. */
export function commitRows(commits: GroupCommits | null): { rows: NonNullable<GroupCommits['partitions']>; more: number } {
  const all = [...(commits?.partitions ?? [])].sort((a, b) => a.at - b.at || a.topic.localeCompare(b.topic) || a.partition - b.partition);
  const rows = all.slice(0, COMMIT_ROWS);
  return { rows, more: Math.max(0, (commits?.partitions_total ?? all.length) - rows.length) };
}

export type Pair = [number | null, number | null];
export type Tick =
  | { kind: 'rebalances'; good: false; n: number }
  | { kind: 'members'; good: false; n: number }
  /** `good` null: one of the two values is not measured, neither a tick nor a cross. */
  | { kind: 'commits'; good: boolean | null; values: Pair }
  | { kind: 'others'; good: boolean | null; n: number; values: Pair }
  | { kind: 'written' | 'read'; good: boolean | null; values: Pair }
  /** The machine, or its one member, that reads less: what reaches it and what each reads. */
  | { kind: 'culprit'; good: false; name: string; host: string; one: boolean; due: Pair; reads: { id: string; name: string; values: Pair }[] };

const SLOWED = 0.85;
const mean = (l: (number | null)[]) => {
  const known = l.filter((v): v is number => v !== null);
  return known.length ? known.reduce((a, v) => a + v, 0) / known.length : null;
};

function culpritOf(around: Around): Extract<Tick, { kind: 'culprit' }> | null {
  const { who, host, member } = around.slowed;
  if ((who !== 'machine' && who !== 'member') || host === undefined) return null;
  const machine = around.machines.find((m) => m.host === host);
  if (!machine) return null;
  const there = around.members.filter((m) => m.host === host);
  const broke = there.filter((m) => m.read[0] !== null && m.read[1] !== null && m.read[1] < m.read[0] * SLOWED);
  const one = who === 'member' ? there.find((m) => m.name === member) : undefined;
  const told = one ? [one] : (broke.length ? broke : there);
  return {
    kind: 'culprit',
    good: false,
    name: one ? one.name : host,
    host,
    one: !!one,
    due: (one ?? machine).produced,
    reads: [...told].sort((a, b) => (b.read[0] ?? 0) - (a.read[0] ?? 0)).map((m) => ({ id: m.id, name: m.name, values: m.read })),
  };
}

/** What held and what changed, an hour before the moment and an hour after. */
export function momentTicks(m: Pick<Moment, 'kind' | 'left' | 'around' | 'near' | 'commits' | 'steady'>): Tick[] {
  const a = m.around;
  if (m.kind === 'gone') {
    const written: Pair = a?.group.produced ?? [null, null];
    return [
      { kind: 'members', good: false, n: m.left ?? 0 },
      { kind: 'commits', good: judged(m.commits, false), values: m.commits },
      { kind: 'read', good: judged(a?.group.read ?? [null, null], false), values: a?.group.read ?? [null, null] },
      { kind: 'written', good: judged(written, steady(written)), values: written },
    ];
  }
  const out: Tick[] = m.near ? [{ kind: 'rebalances', good: false, n: m.near }] : [];
  out.push({ kind: 'commits', good: judged(m.commits, m.steady), values: m.commits });
  if (!a) return out;
  const culprit = culpritOf(a);
  if (culprit) {
    const others = a.machines.filter((x) => x.host !== culprit.host);
    if (others.length) {
      const values: Pair = [mean(others.map((x) => x.read[0])), mean(others.map((x) => x.read[1]))];
      // Each of them holds, not their mean; one not measured leaves the answer open.
      const good = others.some((x) => x.read[0] === null || x.read[1] === null) ? null : others.every((x) => holds(x.read));
      out.push({ kind: 'others', good, n: others.length, values });
    }
    out.push(culprit);
  } else {
    out.push({ kind: 'written', good: judged(a.group.produced, steady(a.group.produced)), values: a.group.produced });
    out.push({ kind: 'read', good: judged(a.group.read, a.slowed.who !== 'group'), values: a.group.read });
  }
  return out;
}

/** Within 15 % of what it was; not known is not steady. */
const steady = ([before, after]: Pair) => before !== null && after !== null && Math.abs(after - before) < before * 0.15;

/** Did not lose more than 15 % of what it read; reading more is holding too. Not known does not hold. */
export const holds = ([before, after]: Pair) => before !== null && after !== null && after >= before * SLOWED;

const judged = ([before, after]: Pair, good: boolean): boolean | null => (before === null || after === null ? null : good);

/** When the member that leaves every `every` seconds should leave next; null when that time is past. */
export const nextDeparture = (from: number, every: number, now: number): number | null => (from + every > now ? from + every : null);

/** The table is asked for by `rbview=table`, or by `as=table` as on the other views. */
export const tableAsked = (query: URLSearchParams): boolean => query.get('rbview') === 'table' || query.get('as') === 'table';

/**
 * The reading a rebalance is read after: the answer when it was taken at or after the end of the rebalance (or does not say) and does not
 * contradict what the event told (a member that left is still there, or one that joined is not), else null. The event names a static
 * member by its instance, any other by its identifier; `Move` says them by band, the name of a client that no member bears.
 */
export const takenAfter = (g: GroupDetail, endMs: number, event?: StoredEvent | null): GroupDetail | null => {
  if (g.read_at !== undefined && g.read_at < endMs) return null;
  const ids = new Set(g.group?.members?.flatMap((m) => [m.id, m.instance_id ?? '']));
  const told = (side: 'joined' | 'left') => (Array.isArray(event?.details[side]) ? (event.details[side] as string[]) : []);
  if (g.group && (told('left').some((id) => ids.has(id)) || told('joined').some((id) => !ids.has(id)))) return null;
  return g;
};

/** When the cluster is read again, given the last reading and the rhythm; null when that time is past. */
export const nextReading = (at: number, every: number, now: number): number | null => (at + every > now ? at + every : null);

/** What is said under « after » while no reading of the cluster after the end is there: a unit of words, not the words. */
export type AfterUnread = { kind: 'missed' } | { kind: 'soon' } | { kind: 'next'; at: number };

/**
 * `loaded` is false while the requests are not answered, and when none is made (a view at a date less than 30 s after the end): nothing is
 * claimed then, but the live view says the next reading in the first 30 s, when nothing could be asked yet.
 */
export const afterUnreadOf = (i: { hasAfter: boolean; failed: boolean; loaded: boolean; dated: boolean; now: number; endMs: number; lastAt: number; every?: number }): AfterUnread | null => {
  if (i.hasAfter || i.failed) return null;
  const live = (): AfterUnread => {
    const next = i.every ? nextReading(i.lastAt, i.every, i.now) : null;
    return next === null ? { kind: 'soon' } : { kind: 'next', at: next };
  };
  if (!i.dated && i.now - i.endMs < SETTLE_MS) return live();
  if (!i.loaded) return null;
  return i.dated || i.now - i.endMs > AROUND_S * 1000 ? { kind: 'missed' } : live();
};
