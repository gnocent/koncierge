// The one topic to cut again, told at length: its partitions against the limit that one of them passes, the four criteria, what is
// proposed. Pure: figures only, the words are the drawing's. A figure not measured is null, never 0.
import type { Distribution, DistAxisKey, PartitioningView, SplitReason, SplitRow } from '../../lib/api/topics';

export interface SplitCheck {
  id: 'size' | 'rate' | 'members' | 'racks';
  /** Null: not measured, or nothing to judge (no group reads). */
  ok: boolean | null;
  value: number | null;
  limit: number;
}

export interface SplitAloneModel {
  topic: string;
  partitions: number;
  /** What the bars count: the share of a disk (%), bytes written a second, or bytes kept. */
  measure: 'share' | 'rate' | 'bytes';
  values: number[];
  limit: number | null;
  /** The partitions at or over the limit. */
  hot: number[];
  /** The worst of them over an ordinary partition. */
  times: number | null;
  /** What these few hold of the topic. */
  shares: { size: number | null; produced: number | null } | null;
  checks: SplitCheck[];
  brokers: number;
  proposed: number | null;
  /** A proposal that takes a new topic, not more partitions. */
  fresh: boolean;
  none: SplitRow['no_proposal'] | null;
}

/** The topics under or over partitioned. */
export const faultyCount = (s: { under?: number; over?: number } | undefined) => (s?.under ?? 0) + (s?.over ?? 0);

/** The last two of a list are joined by a word. */
export const listed = (l: string[], join: (a: string, b: string) => string) => (l.length < 2 ? (l[0] ?? '') : join(l.slice(0, -1).join(', '), l[l.length - 1]));

/** The widest run of the `n` partitions without a hot one, `to` excluded: what is said of the hot ones is written there. */
export function widestGap(hot: number[], n: number): { from: number; to: number } {
  const ends = [-1, ...hot, n];
  let best = { from: 0, to: 0 };
  for (let i = 1; i < ends.length; i++) if (ends[i] - ends[i - 1] - 1 > best.to - best.from) best = { from: ends[i - 1] + 1, to: ends[i] };
  return best;
}

const sum = (l: number[]) => l.reduce((a, v) => a + v, 0);

export function splitAlone({ view, dist, members }: { view: PartitioningView; dist: Distribution | null; members: number | undefined }, topic?: string): SplitAloneModel | null {
  const row = [...(view.under ?? []), ...(view.over ?? [])].find((r) => topic === undefined || r.topic === topic);
  if (!row || !dist || dist.topic !== row.topic) return null;
  const of = (key: DistAxisKey) => dist.axes.find((a) => a.key === key)?.values.map((v) => v.value) ?? [];
  const th = view.header.thresholds;
  const size = of('size'), written = of('produced_bytes'), produced = of('produced');
  const reasons = row.reasons ?? [];
  const disk = reasons.find((r) => r.kind === 'size');
  const fast = reasons.find((r) => r.kind === 'rate');
  // The server says the share of one partition only: it gives the bytes of a percent of its disk.
  const percent = disk && disk.value && size[disk.partition ?? 0] ? size[disk.partition ?? 0] / disk.value : null;
  const measure = percent ? 'share' : fast && written.length ? 'rate' : 'bytes';
  const values = measure === 'share' ? size.map((v) => v / percent!) : measure === 'rate' ? written : size;
  const limit = measure === 'share' ? th.under_disk_share : measure === 'rate' ? th.under_rate : null;
  const hot = limit === null ? [] : values.flatMap((v, i) => (v >= limit ? [i] : []));
  const median = [...values].sort((a, b) => a - b)[values.length >> 1];
  const part = (l: number[]) => (l.length && sum(l) ? sum(hot.map((i) => l[i] ?? 0)) / sum(l) : null);
  const rate = written.length ? Math.max(...written) : null;
  const all = reasons.find((r) => r.kind === 'consumers');
  const reading = all ? all.value : members;
  // The limit is a share of a disk, so is the figure against it: without the share, the criterion is not judged.
  const share = disk?.value ?? row.largest_disk_share;
  const checks: SplitCheck[] = [
    { id: 'size', ok: share === undefined ? null : !disk, value: share ?? null, limit: th.under_disk_share },
    { id: 'rate', ok: rate === null ? null : rate < th.under_rate, value: rate, limit: th.under_rate },
    { id: 'members', ok: !reading ? null : !all && reading <= row.partitions, value: reading ?? null, limit: row.partitions },
    { id: 'racks', ok: !dist.concentrated && !dist.rule_broken?.length, value: null, limit: 0 },
  ];
  return {
    topic: row.topic,
    partitions: row.partitions,
    measure,
    values,
    limit,
    hot,
    times: hot.length && median ? values[hot[0]] / median : null,
    shares: hot.length && row.no_proposal === 'enough' ? { size: part(size), produced: part(produced) } : null,
    checks,
    brokers: of('replicas_by_broker').filter((v) => v > 0).length,
    proposed: row.proposal?.partitions ?? null,
    fresh: row.proposal?.kind === 'new_topic',
    none: row.no_proposal ?? null,
  };
}

/** One of several topics to take up again: the criterion it passes the most, and what is proposed. */
export interface SplitLine {
  topic: string;
  partitions: number;
  way: 'under' | 'over';
  reason: SplitReason | null;
  proposed: number | null;
  fresh: boolean;
  none: SplitRow['no_proposal'] | null;
  /** What an over partitioned topic holds of the replicas of the cluster and of its writes (0 to 1); null: not said. */
  shares: { replicas: number; writes: number } | null;
}

/** What all the over partitioned topics hold together; null when the server does not say. */
export const overShares = (view: PartitioningView): { replicas: number; writes: number } | null => view.lists?.over?.shares ?? null;

/** A part (0 to 1) as a percent: one decimal under 10 %, none above; `less` under 0.1 %, which is not said as 0. */
export function sharePercent(part: number): { less: boolean; v: number } {
  const v = part * 100;
  return v < 0.1 ? { less: true, v: 0.1 } : { less: false, v: v < 10 ? Math.round(v * 10) / 10 : Math.round(v) };
}

const excess = (r: SplitReason | null) => (r && r.threshold ? r.value / r.threshold : 0);

/** The greatest excess first, then the most written. */
export function splitLines(view: PartitioningView, rate: (topic: string) => number | undefined): SplitLine[] {
  const of = (rows: SplitRow[] | null, way: SplitLine['way']) =>
    (rows ?? []).map((r): SplitLine => ({
      topic: r.topic,
      partitions: r.partitions,
      way,
      reason: [...(r.reasons ?? [])].sort((a, b) => excess(b) - excess(a))[0] ?? null,
      proposed: r.proposal?.partitions ?? null,
      fresh: r.proposal?.kind === 'new_topic',
      none: r.no_proposal ?? null,
      shares: r.shares ?? null,
    }));
  return [...of(view.under, 'under'), ...of(view.over, 'over')].sort((a, b) => excess(b.reason) - excess(a.reason) || (rate(b.topic) ?? 0) - (rate(a.topic) ?? 0));
}

/** The group that holds every topic of the list at its ceiling; null when the reasons differ. */
export function splitCause(view: PartitioningView): string | null {
  const c = view.lists?.under?.cause;
  return !view.header.over && c?.kind === 'consumers' && c.group && c.topics === view.header.under ? c.group : null;
}

/** The topics without a line, counted by family: the whole lists less those named. */
export function splitRest(view: PartitioningView, named: { family: string | undefined }[]): { total: number; families: { family: string; topics: number }[] } {
  const held = new Map<string, number>();
  for (const l of [view.lists?.under, view.lists?.over]) for (const f of l?.families ?? []) held.set(f.family, (held.get(f.family) ?? 0) + f.topics);
  for (const n of named) if (n.family !== undefined && held.has(n.family)) held.set(n.family, held.get(n.family)! - 1);
  const all = [...held].filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  // A first word that all the families share is said by none.
  const first = new Set([...held.keys()].map((f) => f.split('.')[0]));
  const cut = first.size === 1 && held.size > 1 ? `${[...first][0]}.` : '';
  return { total: faultyCount(view.header) - named.length, families: all.map(([family, topics]) => ({ family: cut && family.startsWith(cut) ? family.slice(cut.length) : family, topics })) };
}

export interface HeavyRow {
  key: string;
  topic: string;
  partition: number;
  leader: number;
  size?: number;
  produced?: number;
  read?: number;
}

/** The three lists of the heaviest partitions as one, the biggest first; a figure of a list that does not name it is not known. */
export function heaviestRows(h: PartitioningView['heaviest']): HeavyRow[] {
  const rows = new Map<string, HeavyRow>();
  for (const k of ['size', 'produced', 'read'] as const)
    for (const p of h[k] ?? []) {
      const key = `${p.topic}|${p.partition}`;
      const r = rows.get(key) ?? { key, topic: p.topic, partition: p.partition, leader: p.leader };
      r[k] = p.value;
      rows.set(key, r);
    }
  return [...rows.values()].sort((a, b) => (b.size ?? 0) - (a.size ?? 0) || (b.produced ?? 0) - (a.produced ?? 0));
}

/** Under this width the drawing is one box under another. */
export const SPLIT_NARROW = 700;
/** The heights of the narrow drawing: one topic told at length, and one line of the list. */
export const SPLIT_ALONE_H = 820;
export const SPLIT_LINE_H = 66;
