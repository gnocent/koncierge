import type { ClusterRule, CurveKind, CurvePoint } from './api';
import { replayOf } from './ruleReplay';

// The thresholds on the curves. The server says which rules a cluster follows (GET .../rules);
// a rule is drawn on a curve when it is about the metric the curve draws and about the object
// the curve is of, which is judged here, on the name as the screen writes it. Nothing here
// but types and pure functions, so that the tests of Playwright can read it as it is.

/** A rule as a curve draws it: a line at `value`, in the unit of the curve. */
export interface RuleLine {
  name: string;
  metric: string;
  unit: string;
  op: ClusterRule['op'];
  /** In the unit of the curve; for a relative rule (`vs`), a variation in %. */
  value: number;
  /** How long it must hold, ms. */
  for: number;
  severity: ClusterRule['severity'];
  /** A relative rule: the curve draws its reference (the same series, shifted by `vs`) and its limit instead of a line. */
  vs?: ClusterRule['vs'];
  /** A relative rule: the reference, in the unit of the curve, under which it says nothing. */
  floor?: number;
  /** How many times it would have rung over how many days of history, once the server has replayed it; absent before, and for a rule that cannot be. */
  replay?: { count: number; days: number };
  /** The conditions added to the main one: the line is that of the main measure, the rule rings only when all hold on the same object. */
  and?: ClusterRule['and'];
  /** The state of the rule as the server serves it with the rules (every object it is about, not this curve's alone): the only time of ringing that a curve may show. */
  state?: ClusterRule['state_now'];
}

/** What a curve is of, to find the rules that are about it. */
export interface CurveSubject {
  kind: CurveKind;
  /** The series of a metric of a broker or of a host, such as `process_cpu`. */
  metric?: string;
  /**
   * The object as the rules name it: the id of the broker, the host or `<host>:<mount point or
   * device>`, the group, the topic.
   */
  object: string;
  /** The brokers that a host runs, for the rules limited to brokers. */
  brokers?: number[];
}

/**
 * The metric of the rules that a curve draws, or null when no rule is about it. The network of a
 * host is null: a rule is about the sum of its interfaces, and the curves are those of each one.
 */
export function ruleMetric(kind: CurveKind, metric?: string): string | null {
  switch (kind) {
    case 'broker_metric':
      return metric ? `broker.${metric}` : null;
    case 'host_metric':
      return metric && !metric.startsWith('net_') ? `host.${metric}` : null;
    case 'group_total':
      return 'group.lag_messages';
    case 'group_behind':
      return 'group.lag_seconds';
    case 'topic_end':
      return 'topic.produced';
    case 'topic_bytes':
      return 'topic.bytes';
    default:
      return null;
  }
}

/** The metrics of a host that have one object for each item (a mount point, a device): a rule names the object `<host>:<item>`. */
const ITEMIZED = ['fs_used_ratio', 'disk_read_bytes', 'disk_written_bytes'];

/**
 * What a rule started from a curve is about: the metric, its scope and the object as a rule names it (the id of a broker; the host, or `<host>:<mount point or device>`; the
 * group; the topic), taken from the key and the name of the curve, which hold them as `<broker>|<metric>` and `<host>|<metric>|<item>` and `<metric>@<item>`. Null when the
 * curve is not one that a rule can be written about, or when its key does not say, so that the screen offers no start rather than a wrong one.
 */
export function alertStart(kind: CurveKind, key: string, name?: string): { metric: string; scope: 'broker' | 'host' | 'group' | 'topic'; object: string } | null {
  const [metricName, at] = (name ?? '').split('@');
  const metric = ruleMetric(kind, metricName);
  if (!metric) return null;
  const parts = key.split('|');
  if (kind === 'broker_metric') {
    const id = Number(parts[0]);
    return parts.length === 2 && parts[1] === metricName && Number.isInteger(id) && id >= 0 ? { metric, scope: 'broker', object: String(id) } : null;
  }
  if (kind === 'host_metric') {
    if (parts.length !== 3 || !parts[0] || parts[1] !== metricName) return null;
    if (!ITEMIZED.includes(metricName)) return { metric, scope: 'host', object: parts[0] };
    return parts[2] && parts[2] === at ? { metric, scope: 'host', object: `${parts[0]}:${parts[2]}` } : null;
  }
  return key ? { metric, scope: metric.split('.')[0] as 'group' | 'topic', object: key } : null;
}

/** Whether a match of the file (a Go regular expression) finds a name; one that JavaScript cannot read finds nothing. */
function found(match: string, name: string): boolean {
  try {
    const insensitive = match.startsWith('(?i)');
    return new RegExp(insensitive ? match.slice(4) : match, insensitive ? 'i' : '').test(name);
  } catch {
    return false;
  }
}

/** The rules that are about a curve, as lines: the same metric, and its object in the scope of the rule. */
export function rulesFor(rules: ClusterRule[], s: CurveSubject): RuleLine[] {
  const metric = ruleMetric(s.kind, s.metric);
  if (!metric) return [];
  const scope = metric.split('.')[0];
  const out: RuleLine[] = [];
  for (const r of rules) {
    // A negative threshold is on no curve, but a variation in % of a relative rule is: a fall of 50 % is -50.
    if (r.metric !== metric || !Number.isFinite(r.value) || (r.value < 0 && !r.vs)) continue;
    if (r.brokers?.length && !(s.brokers ?? []).some((b) => r.brokers?.includes(b))) continue;
    if (r.match && scope !== 'broker' && !found(r.match, s.object)) continue;
    out.push({ name: r.name, metric: r.metric, unit: r.unit, op: r.op, value: r.value, for: r.for, severity: r.severity, vs: r.vs, floor: r.floor, and: r.and, replay: replayOf(r.replay), state: r.state_now });
  }
  return out;
}

// --- relative rules ---------------------------------------------------------------------------
// A relative rule (`vs`) compares a measure with itself an hour or a day earlier: the curve draws
// that reference, the same series shifted by `vs`, and the limit, the reference times 1 + value / 100.
// Times are in seconds, as the points of a curve are.

/** How far the reference is, in seconds: an hour or a day. The other brokers of the rack (`peers`) are no earlier time: the curve draws no reference for them. */
export const shiftOf = (vs: '1h' | '1d'): number => (vs === '1h' ? 3600 : 86400);

/** A relative rule whose reference is an earlier time of the same series: the one that the curve draws a reference and a limit for. */
export const isShifted = (r: { vs?: ClusterRule['vs'] }): boolean => r.vs === '1h' || r.vs === '1d';

/** Where the rule is crossed, ignored or has no reference, on the window of a curve. */
export interface Relative {
  /** The reference, shifted onto the dates of the curve, one run per stretch that has no hole. */
  reference: CurvePoint[][];
  /** The limit, reference × (1 + value / 100), in the same runs: none where the reference is absent or under the floor. */
  limit: CurvePoint[][];
  /** The stretches where the value is past the limit: from the slice that begins it to the date of the last point. */
  crossing: [number, number][];
  /** The holes of the reference inside the window: from its first missing slice to its last. */
  absent: [number, number][];
  /** The stretches where the reference is under the floor: the rule is ignored. */
  ignored: [number, number][];
  /** The reference at the last point of the curve, and whether it is under the floor: what the rule says of the curve now. */
  now?: { reference: number; ignored: boolean };
  /** The slice of the series, in seconds. */
  slice: number;
}

/** Whether a value is on the wrong side of the limit of a rule, as the server judges the variation. */
function crosses(op: ClusterRule['op'], v: number, limit: number): boolean {
  switch (op) {
    case '<':
      return v < limit;
    case '<=':
      return v <= limit;
    case '>':
      return v > limit;
    default:
      return v >= limit;
  }
}

/**
 * What a relative rule draws on a curve: its reference and limit, where it is crossed, where its
 * reference is absent (a hole in the series a day earlier: no limit, the rule says nothing) and
 * where it is under the floor. `reference` is the series of the window shifted back by `vs`, as the
 * server gave it; before its first point (a window that goes past the history) it is simply not
 * there, which is no hole. A point is the rate of its slice, which is not over before `until` (the
 * date of the curve, seconds): a rule reads the last slice that is over, and so does the curve.
 */
export function relativeOf(r: RuleLine, points: CurvePoint[], reference: CurvePoint[], until = Infinity): Relative {
  const shift = shiftOf(r.vs === '1h' ? '1h' : '1d');
  const gaps = reference.slice(1).map((p, i) => p.t - reference[i].t);
  const slice = gaps.length ? Math.min(...gaps) : points.length > 1 ? points[1].t - points[0].t : 300;
  const out: Relative = { reference: [], limit: [], crossing: [], absent: [], ignored: [], slice };
  if (!reference.length) return out;
  const floor = r.floor ?? 0;
  // A reference counts when the server can read a variation from it: above zero and not under the floor.
  const counts = (v: number) => v > 0 && v >= floor;
  const dated = reference.map((p) => ({ t: p.t + shift, v: p.v }));
  let ref: CurvePoint[] = [];
  let lim: CurvePoint[] = [];
  let under: number | undefined; // the start of the stretch under the floor
  const endLimit = () => {
    if (lim.length) out.limit.push(lim);
    lim = [];
  };
  dated.forEach((p, i) => {
    const before = dated[i - 1];
    if (before && p.t - before.t > slice * 1.5) {
      // A hole: no limit on it, and the stretch under the floor, if any, stops there.
      if (ref.length) out.reference.push(ref);
      ref = [];
      endLimit();
      if (under !== undefined) out.ignored.push([under, before.t]);
      under = undefined;
      out.absent.push([before.t + slice, p.t - slice]);
    }
    ref.push(p);
    if (counts(p.v)) lim.push({ t: p.t, v: p.v * (1 + r.value / 100) });
    else endLimit();
    if (floor > 0 && p.v < floor) under ??= p.t;
    else if (under !== undefined) {
      out.ignored.push([under, before.t]);
      under = undefined;
    }
  });
  if (ref.length) out.reference.push(ref);
  endLimit();
  if (under !== undefined) out.ignored.push([under, dated[dated.length - 1].t]);
  // Each value point is read against the reference of its date: the nearest point, within half a slice.
  const at = (t: number): CurvePoint | undefined => {
    let [lo, hi] = [0, dated.length];
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (dated[mid].t < t) lo = mid + 1;
      else hi = mid;
    }
    const near = [dated[lo - 1], dated[lo]].filter((p) => p && Math.abs(p.t - t) <= slice / 2);
    return near.sort((a, b) => Math.abs(a.t - t) - Math.abs(b.t - t))[0];
  };
  let start: number | undefined;
  let last: number | undefined;
  for (const p of points) {
    if (p.t + slice > until) break;
    const q = at(p.t);
    if (q && counts(q.v) && crosses(r.op, p.v, q.v * (1 + r.value / 100))) {
      start ??= p.t - slice;
      last = p.t;
    } else if (start !== undefined && last !== undefined) {
      out.crossing.push([start, last]);
      start = last = undefined;
    }
  }
  if (start !== undefined && last !== undefined) out.crossing.push([start, last]);
  const over = points.filter((p) => p.t + slice <= until);
  const end = over.length ? at(over[over.length - 1].t) : undefined;
  if (end) out.now = { reference: end.v, ignored: floor > 0 && end.v < floor };
  return out;
}
