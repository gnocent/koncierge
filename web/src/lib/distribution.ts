// The distribution of a topic (GET /clusters/{id}/topics/{name}/distribution): which axis to show first, how an axis is said, and the band
// that stands for a long row of bars. Pure functions: what is drawn is in TopicDistribution.svelte and DistributionBars.svelte.
import type { DistAxis, DistAxisKey, Distribution } from './api';

/** Beyond this many bars, a band (minimum, quartiles, median, maximum) and the heaviest named. */
export const MAX_BARS = 48;
/** The heaviest named under a band. */
export const NAMED = 5;

export const AXES: readonly DistAxisKey[] = ['size', 'produced', 'produced_bytes', 'read', 'lag', 'leaders_by_broker', 'replicas_by_broker', 'replicas_by_rack'];
/** The axes that weigh a partition (the others weigh a broker or a rack). */
export const PARTITION_AXES = new Set<DistAxisKey>(['size', 'produced', 'produced_bytes', 'read', 'lag']);

export const byPartition = (a: DistAxis) => PARTITION_AXES.has(a.key);

const RANK = { red: 3, orange: 2, ok: 1, none: 0 } as const;

/** The axes in their order, those that the answer has. */
export function ordered(d: Distribution): DistAxis[] {
  return AXES.flatMap((k) => d.axes.filter((a) => a.key === k));
}

/** The axis to open on: the most uneven one, the first when none is. */
export function worst(d: Distribution): DistAxisKey {
  const all = ordered(d);
  let best = all[0];
  for (const a of all) if (RANK[a.level] > RANK[best.level] || (RANK[a.level] === RANK[best.level] && RANK[a.level] >= 2 && (a.skew ?? 0) > (best.skew ?? 0))) best = a;
  return best?.key ?? 'size';
}

/** Whether an axis says something is uneven. */
export const uneven = (a: DistAxis) => a.level === 'orange' || a.level === 'red';

/** An axis that could not be measured (a past date, a reading that lacks). */
export const unmeasured = (a: DistAxis) => a.note === 'unmeasured' || (a.level === 'none' && a.note === undefined);

/** Numeric order of ids; a rack by its name. */
export const sortedValues = (a: DistAxis) =>
  [...a.values].sort((x, y) => (Number.isFinite(Number(x.id)) && Number.isFinite(Number(y.id)) ? Number(x.id) - Number(y.id) : x.id.localeCompare(y.id)));

/** The five numbers of a band, and the heaviest. */
export function band(a: DistAxis) {
  const v = a.values.map((x) => x.value).sort((x, y) => x - y);
  const at = (q: number) => v[Math.min(v.length - 1, Math.round(q * (v.length - 1)))];
  const heaviest = [...a.values].sort((x, y) => y.value - x.value || Number(x.id) - Number(y.id)).slice(0, NAMED);
  return { min: at(0), q1: at(0.25), med: at(0.5), q3: at(0.75), max: at(1), heaviest };
}

/** Leaders held by each broker that are not on their preferred replica. */
export function awayBy(d: Distribution): Map<string, number> {
  const m = new Map<string, number>();
  for (const x of d.preferred?.away ?? []) m.set(String(x.leader), (m.get(String(x.leader)) ?? 0) + 1);
  return m;
}

/** The share of the leaders that the busiest broker holds, in percent. */
export function leaderShare(a: DistAxis): number {
  const total = a.values.reduce((n, x) => n + x.value, 0);
  const top = a.values.find((x) => x.id === a.top)?.value ?? 0;
  return total ? Math.round((top / total) * 100) : 0;
}

/** The partitions that break the rule of the racks, as numbers. */
export const brokenIds = (d: Distribution) => (d.rule_broken ?? []).map((b) => b.partition);

/** Every partition axis says there is nothing to spread (no message): `none`; one partition: `single`. */
export function emptiness(d: Distribution): 'single' | 'none' | null {
  if (d.partitions <= 1) return 'single';
  const p = d.axes.filter((a) => a.key === 'produced' || a.key === 'size');
  return p.length > 0 && p.every((a) => a.note === 'nothing_to_spread') ? 'none' : null;
}
