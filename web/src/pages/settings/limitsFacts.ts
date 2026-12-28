// The thresholds of the alerts as `GET /rules/limits` gives them, and what the drawing reads of them. Pure.
export interface LimitCluster {
  id: string;
  state: 'past' | 'calm' | 'unknown';
  objects?: number;
  /** Topics with no verdict (splits): with them a count is a floor, and no count is not none. */
  unjudged?: number;
  at?: number;
  /** The threshold of a cluster that has its own. */
  value?: number;
}

export type LimitKey = 'disk_full' | 'disk_saturation' | 'cert_expiring' | 'producer_silent' | 'future_timestamp' | 'split_under' | 'split_over' | 'abandoned';

export interface Limit {
  key: LimitKey;
  value: number;
  severe?: number;
  unit: 'ratio' | 's' | 'bytes_per_second';
  default: number;
  past_unit: 'broker' | 'certificate' | 'topic' | 'group';
  rings: boolean;
  apply: 'hot' | 'restart';
  extra?: Record<string, number>;
  clusters: LimitCluster[];
}

export interface Limits {
  limits: Limit[];
  partial?: boolean;
}

/** The group of the form that holds what a box of the drawing opens. */
export const GROUP = {
  disk_full: 'target',
  disk_saturation: 'delays',
  cert_expiring: 'certs',
  producer_silent: 'silent',
  future_timestamp: 'future',
  split_under: 'split',
  split_over: 'split',
  abandoned: 'delays',
  waiting: 'delays',
  excluded: 'delays',
  channels: 'channels',
  procedures: 'procedures',
} as const;

/** How what a cluster has past a threshold is to be said. */
export function said(c: LimitCluster): { kind: 'past' | 'atLeast' | 'unjudged' | 'unknown' | 'calm'; n: number } {
  if (c.state === 'past') return { kind: c.unjudged ? 'atLeast' : 'past', n: c.objects ?? 0 };
  if (c.unjudged) return { kind: 'unjudged', n: c.unjudged };
  return { kind: c.state, n: 0 };
}

export function parts(l: Limit) {
  return {
    past: l.clusters.filter((c) => c.state === 'past').sort((a, b) => (b.objects ?? 0) - (a.objects ?? 0)),
    calm: l.clusters.filter((c) => c.state === 'calm'),
    unknown: l.clusters.filter((c) => c.state === 'unknown'),
  };
}

/** The disk threshold, each cluster against its own: `shared` (in percent) when all of them have the same, `apart` when those past it do not. */
export function diskFacts(l: Limit) {
  const of = (c: LimitCluster) => Math.round((c.value ?? l.value) * 100);
  const all = [...new Set(l.clusters.map(of))];
  const past = parts(l).past;
  return {
    shared: all.length > 1 ? undefined : (all[0] ?? Math.round(l.value * 100)),
    over: past.reduce((n, c) => n + (c.objects ?? 0), 0),
    own: l.clusters.flatMap((c) => (c.value === undefined ? [] : [{ id: c.id, pct: of(c), objects: c.objects ?? 0, unread: c.state === 'unknown' }])),
    apart: new Set(past.map(of)).size > 1,
  };
}

export function span(s: number): { n: number; unit: 'd' | 'h' | 'min' | 's' } {
  if (s % 86400 === 0) return { n: s / 86400, unit: 'd' };
  if (s % 3600 === 0) return { n: s / 3600, unit: 'h' };
  if (s % 60 === 0) return { n: s / 60, unit: 'min' };
  return { n: s, unit: 's' };
}

export const isDefault = (l: Limit) => l.value === l.default && l.clusters.every((c) => c.value === undefined);
export const changed = (limits: Limit[]) => limits.filter((l) => !isDefault(l)).length;
