// The frieze of the journal (v34, E4a.1 and E4a.2): the lines of the folded rows by author, by object or by cluster, and their marks on
// the axis of time. Pure: the bounds and the instant are given (no clock, no language, no request); a label is a value of the data, the
// text of « N others », « without author » and the like comes from the component. Same inputs, same output. `lib/audit.ts` is imported
// as types only (it pulls the router, whose runes a spec outside the browser cannot load): the page gives its `splitTarget` and `awaitsChange`.
import type { AuditEntry, AuditNature } from './api';
import type { Row } from './audit';

export type FriezeAxis = 'actor' | 'object' | 'cluster';
/** The lines shown at most; the others fold into one count. */
export const MAX_LANES = 10;
/** The floors of a line on which close marks are spread. */
export const TIERS = 3;
/** The default closeness, in share of the axis: two marks nearer than this go on different floors. */
export const NEAR = 0.02;
/** A gesture whose change is not seen yet says « not seen yet » for this long (the window of the table of the page). */
export const PENDING_MS = 600_000;
export const NATURES: AuditNature[] = ['gesture', 'read', 'denied', 'change'];

export interface FriezeParams {
  axis: FriezeAxis;
  /** The bounds of the axis and the instant, in milliseconds; `from < to`, else nothing is drawn. */
  from: number;
  to: number;
  now: number;
  /** Closeness under which marks go to another floor, in share of the axis (default `NEAR`). */
  near?: number;
  /** Pages remain beyond the oldest entry read: the zone before it is « not read yet ». */
  more?: boolean;
  /** The clusters whose changes could not be read: their line is marked (cluster axis only; a cluster without entry still gets its line). */
  noFindings?: string[];
  /** `splitTarget` of `lib/audit.ts` (the page knows the real clusters). */
  split: (target: string | undefined) => { cluster: string; object: string };
  /** `awaitsChange` of `lib/audit.ts`: the gesture is followed by a change of the collection. */
  awaits: (e: AuditEntry) => boolean;
}

export type FriezeCounts = Record<AuditNature, number>;

export interface FriezeMark {
  /** The change id, else `g<id>` of the gesture. */
  key: string;
  /** Position on the axis, 0 (from) to 1 (to), both included. */
  x: number;
  /** Floor, 0 to `TIERS - 1`. */
  tier: number;
  nature: AuditNature;
  /** Entries it stands for: 1, or the length of a folded series (×N). */
  n: number;
  /** The entry says nobody (an empty author). */
  noAuthor: boolean;
  /** `seen`: a change of the collection is folded under the gesture; `pending`: a gesture whose change is awaited, not seen yet; else `none`. */
  state: 'seen' | 'pending' | 'none';
  ts: number;
}

export interface FriezeLane {
  /** Author, `cluster/object` target, or cluster; empty for « no value » (`none`). */
  key: string;
  /** What the line says: the author, the object, the cluster (empty when `none`). */
  label: string;
  /** Object axis: the cluster of the object, when it has one. */
  cluster: string;
  /** The entry has no author / no object / no cluster. */
  none: boolean;
  /** Cluster axis: its changes could not be read. */
  hatched: boolean;
  /** Entries read by nature, and their sum. */
  counts: FriezeCounts;
  total: number;
  marks: FriezeMark[];
}

export interface Frieze {
  lanes: FriezeLane[];
  /** Beyond `MAX_LANES`: the lines folded (their count and the entries they hold); null when none. */
  others: { lanes: number; total: number; counts: FriezeCounts } | null;
  /** The zone before the oldest entry read, in share of the axis (0 to `to`); null when no page remains. */
  unread: { from: number; to: number } | null;
  /** Rows outside the bounds, left out. */
  outside: number;
}

const zero = (): FriezeCounts => ({ gesture: 0, read: 0, denied: 0, change: 0 });
const natureOf = (e: AuditEntry): AuditNature => e.nature ?? (e.change_id ? 'change' : 'gesture');

export function auditFrieze(rows: Row[], p: FriezeParams): Frieze {
  const span = p.to - p.from;
  const hatchedSet = new Set(p.axis === 'cluster' ? (p.noFindings ?? []) : []);
  const empty = (): Frieze => ({ lanes: [], others: null, unread: null, outside: 0 });
  if (!(span > 0)) return empty();
  const near = p.near ?? NEAR;
  const lanes = new Map<string, FriezeLane>();
  const lane = (key: string, label: string, cluster: string, none: boolean): FriezeLane => {
    let l = lanes.get(key);
    if (!l) lanes.set(key, (l = { key, label, cluster, none, hatched: p.axis === 'cluster' && hatchedSet.has(key), counts: zero(), total: 0, marks: [] }));
    return l;
  };
  // Rule: a row outside the bounds is left out (counted in `outside`), never clamped to 0 or 1: a mark at 0 or 1 is really at the bound.
  let outside = 0;
  let oldest = Infinity;
  for (const r of rows) {
    const e = r.e;
    if (e.ts < p.from || e.ts > p.to) {
      outside++;
      continue;
    }
    for (const x of [e, ...(r.seen ?? []), ...(r.series?.changes ?? [])]) if (x && x.ts >= p.from && x.ts <= p.to && x.ts < oldest) oldest = x.ts;
    const target = p.split(e.target);
    // Rule: the line of a row is its author, its target or the cluster of its target; a series of one topic sits on the line of that topic.
    let key: string;
    let label: string;
    let cluster = '';
    if (p.axis === 'actor') key = label = e.actor;
    else if (p.axis === 'cluster') key = label = target.cluster;
    else {
      const topics = r.series?.topics ?? [];
      const obj = topics.length === 1 ? topics[0] : target.object;
      cluster = target.cluster;
      label = obj;
      key = obj ? (cluster ? `${cluster}/${obj}` : obj) : '';
    }
    const l = lane(key, label, cluster, key === '');
    const n = r.series ? r.series.changes.length : 1;
    const nature = natureOf(e);
    // A change folded under its gesture is the `seen` state of the mark, not a mark nor a count of its own.
    l.marks.push({
      key: e.change_id || `g${e.id}`,
      x: (e.ts - p.from) / span,
      tier: 0,
      nature,
      n,
      noAuthor: !e.actor,
      state: r.seen ? 'seen' : nature === 'gesture' && p.awaits(e) && p.now - e.ts < PENDING_MS ? 'pending' : 'none',
      ts: e.ts,
    });
    l.counts[nature] += n;
    l.total += n;
  }
  // Rule: a cluster of `noFindings` has its line even without entry.
  if (p.axis === 'cluster') for (const c of hatchedSet) if (c) lane(c, c, '', false);
  const all = [...lanes.values()];
  for (const l of all) {
    // Rule: the marks of a line go by position, then by key; each takes the lowest floor whose last mark is at least `near` away;
    // when none is, it goes on the floor whose last mark is the farthest (the lowest floor on a tie), and overlaps.
    l.marks.sort((a, b) => a.x - b.x || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
    const last: number[] = Array(TIERS).fill(-Infinity);
    for (const m of l.marks) {
      let t = last.findIndex((x) => m.x - x >= near);
      if (t < 0) t = last.indexOf(Math.min(...last));
      m.tier = t;
      last[t] = m.x;
    }
  }
  // Rule: the lines go hatched first, then by entries read (most first), then by key; the first `MAX_LANES` are kept.
  all.sort((a, b) => Number(b.hatched) - Number(a.hatched) || b.total - a.total || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
  const kept = all.slice(0, MAX_LANES);
  const rest = all.slice(MAX_LANES);
  let others: Frieze['others'] = null;
  if (rest.length) {
    others = { lanes: rest.length, total: 0, counts: zero() };
    for (const l of rest) {
      others.total += l.total;
      for (const k of NATURES) others.counts[k] += l.counts[k];
    }
  }
  // Rule: with pages remaining, the zone before the oldest entry read (in the bounds) is unread; with none read, the whole axis.
  const unread = p.more ? { from: 0, to: Number.isFinite(oldest) ? (oldest - p.from) / span : 1 } : null;
  return { lanes: kept, others, unread, outside };
}
