// What the History tab of a topic draws and says: what is written and read, the size, what changed (settings, partitions, leaders),
// the holes of the collection and what happened around. Pure: no Svelte, no DOM, no clock. Times are in seconds.
import type { ChronicleAnswer, ChronicleItem } from '../../../lib/api/chronicle.ts';
import type { CurvePoint, Flow } from '../../../lib/api/flow.ts';
import type { PartitionState, PartitionStates, TopicDetail } from '../../../lib/api/topics.ts';
import { copies, underReplicated } from '../../../lib/copies.ts';
import { isGap, marksOf, type Mark } from '../../../lib/marks.ts';

export type Cells = (number | null)[];

/** `at` is when it was seen, `since` the oldest date it may have happened. */
interface Dated {
  key: string;
  at: number;
  since: number;
}
export interface ConfigChanged extends Dated { kind: 'config'; setting: string; from: string; to: string; by?: string }
export interface PartitionsAdded extends Dated { kind: 'partitions'; from: number; to: number; by?: string }
export interface ReplicasMoved extends Dated { kind: 'replicas'; until: number; count: number }
export interface Born extends Dated { kind: 'born'; partitions: number; by?: string }
/** Leaders that left, or copies that fell out of the ISR, one after the other. */
export interface LeadersMoved extends Dated {
  kind: 'leaders';
  /** Null while something of it is not back. */
  until: number | null;
  /** The broker that all of it left, null when more than one is concerned. */
  broker: number | null;
  moved: { id: number; from: number; to: number }[];
  /** The partitions that lost a copy. */
  shrunk: number[];
  /** The fewest copies in sync of a partition that lost one, and how many it should have. */
  fewest?: { isr: number; of: number };
  /** Partition by partition, since brokers that restart in turn touch them all, but never at once. */
  spans: Away[];
}
/** A partition without the leader it had (`left`), or short of a copy; `to` null while it is so. */
export interface Away { id: number; left: boolean; from: number; to: number | null }
export type Change = ConfigChanged | PartitionsAdded | ReplicasMoved | Born | LeadersMoved;

export interface Neighbour {
  kind: string;
  name: string;
  type: string;
  from: number;
  /** Null while it goes on. */
  to: number | null;
  /** An alert that rang, not an event. */
  alert?: true;
  /** A gesture (a point, with its author `by`) or an operation or job (a span) of the topic or of a group that reads it. */
  deed?: 'gesture' | 'operation' | 'job';
  by?: string;
  details?: Record<string, unknown>;
}

/** What a person announced or wrote down. */
export interface Note { key: string; declared: boolean; from: number; to: number | null; by?: string; text?: string; /** The annotation, to read and change it. */ ref?: number }

export interface PastFacts {
  from: number;
  to: number;
  step: number;
  /** The period asked, in seconds. */
  period: number;
  /** Messages a second, by column; empty when the series are not read. */
  made: Cells;
  reads: { group: string; cells: Cells }[];
  read: Cells | null;
  /** Bytes, replicas included, by column. */
  size: Cells;
  /** Messages of the period, null when not measured. */
  sum: number | null;
  rate: number | null;
  most: { v: number; at: number } | null;
  sizeNow: number | null;
  sizeWas: number | null;
  /** Oldest first. */
  changes: Change[];
  /** `open`: the collection has not resumed. */
  holes: { from: number; to: number; open?: boolean }[];
  near: Neighbour[];
  notes: Note[];
  born: number | null;
  /** Nothing written since then, while the period has messages. */
  stopped: number | null;
  /** A setting changed within the hour before `stopped`: a neighbourhood, never a cause. */
  stoppedAfter: ConfigChanged | null;
  partitions: number;
  /** Partitions whose leader, ISR or replicas changed over the period; null while the placement is not read. */
  changed: number | null;
  /** The placement was cut to its latest states. */
  cut: boolean;
  /** Bytes of a message, when the flow gives it. */
  meanSize?: number;
  /** Something of the chronicle or of the placement is missing from what was answered. */
  partial: boolean;
  pending: boolean;
  /** The collection is late now: nothing current is known. */
  late?: boolean;
  /** The history begins here, after the start of the period. */
  tracked?: number;
  /** The placement, the chronicle: not read. */
  unplaced?: boolean;
  unwritten?: boolean;
}

/** Two moves closer than this belong to the same change. */
const TOGETHER_S = 300;
/** Silent for this long is stopped. */
const STOPPED_S = 1800;
const NEAR_S = 3600;

const known = (l: Cells) => l.filter((v): v is number => v !== null);
export const lastOf = (l: Cells): number | null => known(l).at(-1) ?? null;

/** A read that failed keeps the value of an earlier one, when there is one: the screen is then of that earlier reading. */
export const reuses = (results: { status: string }[], kept: unknown[]): boolean => results.some((r, i) => r.status === 'rejected' && !!kept[i]);

/** Column by column; null where nothing is measured. */
export function total(lists: Cells[], n: number): Cells {
  return Array.from({ length: n }, (_, i) => lists.reduce<number | null>((a, l) => (l[i] === null || l[i] === undefined ? a : (a ?? 0) + l[i]!), null));
}

const by = (m: Mark) => (m.author || m.actor ? { by: m.author || m.actor } : {});
const num = (v: unknown) => (typeof v === 'number' ? v : Number(v ?? 0));

/** The changes that the chronicle of the topic tells: its settings, its partitions, its replicas, its birth. */
function told(items: ChronicleItem[]): Change[] {
  const out: Change[] = [];
  let replicas: ReplicasMoved | null = null;
  for (const m of marksOf({ items }, 'self')) {
    if (m.source !== 'event') continue;
    const at = m.at / 1000;
    const since = (m.from || m.at) / 1000;
    const d = m.details ?? {};
    const base = { key: m.key, at, since };
    if (m.type === 'topic_config_changed') {
      const list = (d.changes ?? []) as { key: string; from?: string; to?: string }[];
      for (const c of list) out.push({ ...base, key: `${m.key}:${c.key}`, kind: 'config', setting: c.key, from: c.from ?? '', to: c.to ?? '', ...by(m) });
    } else if (m.type === 'partitions_added') out.push({ ...base, kind: 'partitions', from: num(d.from), to: num(d.to), ...by(m) });
    else if (m.type === 'topic_created') out.push({ ...base, kind: 'born', partitions: num(d.partitions), ...by(m) });
    else if (m.type === 'replicas_changed') {
      if (replicas && since - replicas.until < TOGETHER_S) {
        replicas.until = at;
        replicas.at = at;
        replicas.count += m.count;
      } else out.push((replicas = { ...base, kind: 'replicas', until: at, count: m.count }));
    }
  }
  return out;
}

/** `left`: its leader is gone, to another broker or to none (`to` -1). `since`: when it was first seen so. */
interface Step { id: number; at: number; since: number; left: boolean; from: number; to: number; lost: number[]; isr: number; of: number }

/** What a partition went through between two states: a leader that changed, copies that left the ISR. A reassignment is neither. */
function stepsOf(id: number, states: PartitionState[], since: number): Step[] {
  return states.flatMap((s, i): Step[] => {
    const prev = states[i - 1];
    const seen = s.from / 1000;
    const more = { id, ...copies(s) };
    if (!prev) {
      // Already without leader or short of a copy when first seen: an absence open since the start of the period.
      const lost = s.replicas.filter((b) => !s.isr.includes(b) && !s.adding?.includes(b));
      const offline = s.leader < 0;
      if (!offline && !lost.length) return [];
      const only = s.replicas.length === 1 ? s.replicas[0] : -1;
      return [{ ...more, at: Math.max(seen, since), since: seen, left: offline, from: offline ? only : -1, to: -1, lost }];
    }
    if (seen < since) return [];
    const left = s.leader !== prev.leader && (s.leader < 0 || s.replicas.includes(prev.leader));
    const lost = prev.isr.filter((b) => !s.isr.includes(b) && s.replicas.includes(b));
    if (!left && !lost.length) return [];
    return [{ ...more, at: seen, since: seen, left, from: left ? prev.leader : -1, to: left ? s.leader : -1, lost }];
  });
}

/** Since when, from `at` on, a partition is as `ok` wants it; null while it is not. */
function backAt(states: PartitionState[], at: number, ok: (s: PartitionState) => boolean): number | null {
  const s = states.find((x) => x.from / 1000 >= at && ok(x));
  return s ? s.from / 1000 : null;
}

function leadersOf(history: PartitionStates[], since: number): LeadersMoved[] {
  const states = new Map(history.map((p) => [p.partition, p.states]));
  const steps = history.flatMap((p) => stepsOf(p.partition, p.states, since)).sort((a, b) => a.at - b.at || a.id - b.id);
  // A partition left without leader is over it as soon as one leads again, whichever it is.
  const led = new Map<Step, PartitionState>();
  for (const s of steps) {
    if (!s.left || s.to >= 0) continue;
    const next = states.get(s.id)!.find((x) => x.from / 1000 > s.at && x.leader >= 0);
    if (!next) continue;
    led.set(s, next);
    if (next.leader !== s.from) s.to = next.leader;
  }
  // Its leader is back: the one it had before it first left, or its preferred one; after none at all, any.
  const home = new Map<number, number>();
  for (const s of steps) if (s.left && s.from >= 0 && !led.has(s) && !home.has(s.id)) home.set(s.id, s.from);
  const ledAgain = (s: Step) => {
    const own = s.left && !led.has(s) ? home.get(s.id) : undefined;
    return (x: PartitionState) => x.leader >= 0 && (own === undefined || x.leader === own || x.leader === x.replicas[0]);
  };
  const out: { at: number; end: number; steps: Step[] }[] = [];
  for (const s of steps) {
    // A leader that returns to its partition closes what took it away.
    // A step that ended an absence of leader is never a return: it is the time the partition was down.
    const returns = !led.has(s) && s.left && s.to >= 0 && !s.lost.length && out.some((g) => g.steps.some((x) => x.id === s.id && x.from === s.to));
    if (returns) continue;
    const open = out.at(-1);
    if (open && s.at - open.end <= TOGETHER_S) {
      open.end = s.at;
      open.steps.push(s);
    } else out.push({ at: s.at, end: s.at, steps: [s] });
  }
  return out.map((g) => {
    const moved = g.steps.filter((s) => s.left).map((s) => ({ id: s.id, from: s.from, to: s.to }));
    const gone = new Set(moved.length ? moved.map((m) => m.from) : g.steps.flatMap((s) => s.lost));
    // A partition that moved twice is one partition without its leader.
    const once = moved.filter((m, i) => moved.findIndex((o) => o.id === m.id) === i);
    const backs = g.steps.map((s) => {
      const next = led.get(s);
      if (next && !s.lost.length) return next.from / 1000;
      const back = ledAgain(s);
      return backAt(states.get(s.id)!, s.at, (x) => back(x) && !underReplicated(x));
    });
    const spans = g.steps.flatMap((s): Away[] => {
      const [list, next] = [states.get(s.id)!, led.get(s)];
      return [
        ...(s.left ? [{ id: s.id, left: true, from: s.at, to: next ? next.from / 1000 : backAt(list, s.at, ledAgain(s)) }] : []),
        ...(s.lost.length ? [{ id: s.id, left: false, from: s.at, to: backAt(list, s.at, (x) => !underReplicated(x)) }] : []),
      ].filter((a) => a.to !== a.from);
    });
    const one = gone.size === 1 ? [...gone][0] : -1;
    return {
      kind: 'leaders',
      key: `leaders:${g.at}`,
      at: g.at,
      since: Math.min(...g.steps.map((s) => s.since)),
      until: backs.every((b) => b !== null) ? Math.max(...(backs as number[])) : null,
      broker: one >= 0 ? one : null,
      moved: once,
      fewest: g.steps.filter((s) => s.lost.length).sort((a, b) => a.isr - b.isr).map((s) => ({ isr: s.isr, of: s.of }))[0],
      shrunk: [...new Set(g.steps.filter((s) => s.lost.length).map((s) => s.id))].sort((a, b) => a - b),
      spans,
    };
  });
}

export function pastFacts({ topic, flow, size, chronicle, history, from, to, live = true, historyFrom }: {
  topic: TopicDetail;
  /** `/flow` of the topic with its series; null while it is not read. */
  flow: Flow | null;
  /** `topic_bytes` of the period. */
  size: CurvePoint[];
  chronicle: ChronicleAnswer | null;
  history: { items: PartitionStates[]; truncated: boolean } | null;
  from: number;
  to: number;
  /** False at a past date: nothing is said to be stopped. */
  live?: boolean;
  /** `history_from` of the cluster (ms), 0 without any capture. */
  historyFrom?: number;
}): PastFacts {
  const start = flow?.series_from ?? from;
  const step = flow?.series_step ?? 0;
  const produced = Object.entries(flow?.produced_series ?? {});
  const reads = Object.entries(flow?.read_series ?? {})
    .flatMap(([k, v]) => (k.startsWith('g:') && v.cells ? [{ group: k.slice(2), cells: v.cells }] : []))
    .sort((a, b) => (lastOf(b.cells) ?? 0) - (lastOf(a.cells) ?? 0));
  const n = Math.max(0, ...[...produced, ...Object.entries(flow?.read_series ?? {})].map(([, v]) => v.cells?.length ?? 0));
  // The series of the topic when the flow gives it, else the sum of its partitions.
  const whole = produced.find(([k]) => k.startsWith('t:'))?.[1].cells;
  const partCells = produced.flatMap(([k, v]) => (k.startsWith('pa:') && v.cells ? [v.cells] : []));
  const made = n ? (whole ?? total(partCells, n)) : [];
  const sizes = Array.from({ length: n }, (_, i) => {
    const l = size.filter((p) => p.t >= start + i * step && p.t < start + (i + 1) * step);
    return l.length ? l.reduce((a, p) => a + p.v, 0) / l.length : null;
  });
  const measured = known(made);
  const most = measured.length ? Math.max(...measured) : null;
  // A column counts for the part of it that was read: the first may begin before the first reading, the last is not over.
  const read = historyFrom ? Math.max(from, historyFrom / 1000) : from;
  const lasts = (i: number) => Math.max(0, Math.min(start + (i + 1) * step, to) - Math.max(start + i * step, read));
  const sum = measured.length ? made.reduce<number>((a, v, i) => a + (v ?? 0) * lasts(i), 0) : null;

  const items = chronicle?.items ?? [];
  const changes = [...told(items), ...leadersOf(history?.items ?? [], from)].filter((c) => c.at >= from && c.at <= to).sort((a, b) => a.at - b.at || (a.key < b.key ? -1 : 1));
  // A silent Connect cluster hides nothing of a topic. A collection that is late has not written its hole yet.
  const gaps: PastFacts['holes'] = items.filter((i) => isGap(i) && i.type !== 'connect.gap').map((i) => ({ from: (i.ts_lo || i.ts) / 1000, to: i.ts / 1000 }));
  const seen = chronicle?.collection?.state === 'late' ? chronicle.collection.last_seen : undefined;
  const late = seen !== undefined && seen / 1000 < to;
  if (late) gaps.push({ from: Math.max(from, seen / 1000), to, open: true });
  // Each missed capture writes its own hole: those that touch are one.
  const holes: PastFacts['holes'] = [];
  for (const g of gaps.sort((a, b) => a.from - b.from)) {
    const prev = holes.at(-1);
    if (prev && g.from <= prev.to) {
      prev.to = Math.max(prev.to, g.to);
      if (g.open) prev.open = true;
    } else holes.push({ ...g });
  }
  const near = items
    .filter((i) => !isGap(i) && (i.source === 'episode' || i.source === 'gesture' || i.source === 'operation' || i.source === 'job' || (i.source === 'event' && (i.object.kind === 'broker' || i.object.kind === 'group'))))
    .map((i): Neighbour => ({
      kind: i.object.kind,
      name: i.object.name,
      type: i.type ?? '',
      from: (i.ts_lo || i.ts) / 1000,
      to: i.ongoing ? null : i.ts / 1000,
      ...(i.source === 'episode' ? { alert: true as const } : {}),
      ...(i.source === 'gesture' || i.source === 'operation' || i.source === 'job' ? { deed: i.source, ...(i.actor || i.author ? { by: i.actor || i.author } : {}), ...(i.details ? { details: i.details } : {}) } : {}),
    }))
    .sort((a, b) => a.from - b.from);

  const notes = items
    .filter((i) => i.source === 'annotation')
    .map((i, k) => ({ key: i.key ?? `note:${k}`, declared: i.type === 'change', from: (i.ts_lo || i.ts) / 1000, to: i.ts_lo && i.ts_lo < i.ts ? i.ts / 1000 : null, ...(i.author ? { by: i.author } : {}), ...(i.text ? { text: i.text } : {}), ...(i.ref ? { ref: i.ref } : {}) }));

  const writes = (topic.partitions ?? []).flatMap((p) => (p.last_write && !p.last_write_open ? [p.last_write / 1000] : []));
  const last = writes.length ? Math.max(...writes) : null;
  const stopped = live && !late && last !== null && to - last >= STOPPED_S && !!sum ? last : null;
  const stoppedAfter = stopped === null ? null : (changes.filter((c): c is ConfigChanged => c.kind === 'config' && c.at <= stopped && stopped - c.at <= NEAR_S).at(-1) ?? null);

  return {
    from: start,
    to,
    step,
    period: to - from,
    made,
    reads,
    read: reads.length ? total(reads.map((r) => r.cells), n) : null,
    size: sizes,
    sum,
    rate: late ? null : lastOf(made),
    most: most === null ? null : { v: most, at: start + (made.indexOf(most) + 0.5) * step },
    sizeNow: lastOf(sizes),
    sizeWas: known(sizes)[0] ?? null,
    changes,
    holes,
    near,
    notes,
    born: changes.find((c) => c.kind === 'born')?.at ?? null,
    stopped,
    stoppedAfter,
    partitions: (topic.partitions ?? []).length,
    changed: history ? history.items.filter((p) => p.states.some((s, i) => i > 0 && s.from / 1000 >= from && s.from / 1000 <= to)).length : null,
    cut: !!history?.truncated,
    meanSize: flow?.topics?.find((n) => n.id === `t:${topic.summary.name}`)?.mean_size,
    partial: !!chronicle?.partial || !!history?.truncated,
    // A live window ends now, past the last reading: the server always calls it pending.
    pending: !chronicle || !history || (!live && !!chronicle.pending),
    ...(late ? { late } : {}),
    ...(historyFrom !== undefined && (historyFrom === 0 || historyFrom / 1000 > from + 300) ? { tracked: historyFrom ? historyFrom / 1000 : to } : {}),
    ...(history ? {} : { unplaced: true }),
    ...(chronicle ? {} : { unwritten: true }),
  };
}
