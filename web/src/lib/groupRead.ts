// What the reading of the tabs of a consumer group works out without the network: which grids to read, over which window, what a failed
// read keeps, and whether the group is one the new tabs draw. Pure: no Svelte, no DOM, no clock.
import type { GroupDetail } from './api/groups.ts';
import { partitionKey } from './groupChoice.ts';
import { matching } from './groupFilter.ts';
import { groupModel, type GroupModel } from './groupModel.ts';
import { periodColumns } from './period.ts';

const MAX_TOPICS = 4;
const MAX_PARTITIONS = 48;

/** The counts of the summary stand for the whole group whatever the filter of the page. */
export function tooMany(d: GroupDetail): boolean {
  const partitions = Math.max(d.positions_total, d.summary.partitions ?? 0);
  const topics = Math.max(d.topics?.length ?? 0, d.summary.topics?.length ?? 0);
  return partitions > MAX_PARTITIONS || topics > MAX_TOPICS;
}

/** Drawn from the reading `by=all` alone: a share group, whose series are by topic, or a group too large for grids. */
export const whole = (d: GroupDetail): boolean => d.summary.type === 'share' || tooMany(d);

/**
 * What the server read of the partitions, when it did not read them all: `served` is the reading `by=all` (read, out of how many), and at a past date
 * the detail says its own cut (`positions_read` out of `positions_total`: the series of the most behind only). null: all were read.
 */
export function cutOf(d: GroupDetail | null, served: { complete: boolean; read: number; partitions: number } | null): { read: number; total: number } | null {
  const read = d?.summary.positions_read;
  if (d && read !== undefined) return { read, total: d.positions_total };
  return served && !served.complete ? { read: served.read, total: served.partitions } : null;
}

/** The topics whose lag grid is read, the most behind first; none for a group too large. */
export function gridTopics(d: GroupDetail): string[] {
  if (tooMany(d)) return [];
  const lags = new Map<string, number>((d.topics ?? []).map((t) => [t.topic, t.lag]));
  for (const p of d.positions ?? []) if (!lags.has(p.topic)) lags.set(p.topic, 0);
  return [...lags].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, MAX_TOPICS).map(([topic]) => topic);
}

/** What is read for a set of partitions: the reading `by=all`, or the lag grids of these topics. */
export type Reading = { all: true; q?: string } | { all: false; topics: string[] };

/**
 * What to read for the whole group, and for the part a filter keeps: null when there is nothing of its own to read for it (no filter,
 * a group that is not too large, whose grids of the whole hold the part, or without positions). `model`: that of the whole, null before it.
 */
export function readings(d: GroupDetail, model: GroupModel | null, query: string): { whole: Reading; kept: Reading | null } {
  if (!whole(d)) return { whole: { all: false, topics: gridTopics(d) }, kept: null };
  const all: Reading = { all: true };
  // Of a share group the server alone filters the series, with or without positions.
  if (d.summary.type === 'share') return { whole: all, kept: query.trim() ? { all: true, q: query.trim() } : null };
  const keep = model?.rows.length ? matching(model, query) : null;
  if (!keep) return { whole: all, kept: null };
  const rows = model!.rows.filter((r) => keep.has(partitionKey(r.topic, r.partition)));
  const topics = [...new Set(rows.map((r) => r.topic))].sort();
  // With a page of the positions only, what is kept is not all at hand: the server says it.
  const fits = d.positions_total <= (d.positions?.length ?? 0) && topics.length <= MAX_TOPICS && rows.length <= MAX_PARTITIONS;
  return { whole: all, kept: fits ? { all: false, topics } : { all: true, q: query.trim() } };
}

/** The window read, ending at `to` (ms): the columns of the period of the foot, 24 h without a choice. */
export function readPeriod(win: string | null, to: number): { from: number; to: number; cols: number } {
  const { cols, step } = periodColumns(win);
  return { from: to - cols * step * 1000, to, cols };
}

/** Whether what is read apart from the detail has come: what is not there yet never reads as none. */
export type Came = 'reading' | 'there' | 'failed';

/** `got`: the answers of this reading, none before they come. */
export function came(got: PromiseSettledResult<unknown>[] | undefined, last: Came | undefined): Came {
  if (!got) return last ?? 'reading';
  return last === 'there' || !got.length || got.some((r) => r.status === 'fulfilled') ? 'there' : 'failed';
}

/** What a reading gave, or the last value when it failed. */
export const settled = <T>(r: PromiseSettledResult<T>, last: T): T => (r.status === 'fulfilled' ? r.value : last);

/** The same by key: only the keys asked for, one that failed and was never read being left out. */
export function settledBy<T>(keys: string[], results: PromiseSettledResult<T>[], last: Record<string, T>): Record<string, T> {
  const out: Record<string, T> = {};
  keys.forEach((key, i) => {
    const r = results[i];
    if (r.status === 'fulfilled') out[key] = r.value;
    else if (key in last) out[key] = last[key];
  });
  return out;
}

/** Neither a share group nor a manual one. */
const ordinary = (d: GroupDetail) => d.summary.type !== 'share' && d.summary.coordination !== 'manual';

/** The date of the last reading when it is older than the whole period asked, live only: the period then holds nothing to draw. */
export const staleSince = (d: GroupDetail, at: number | undefined, period: number, now: number): number | undefined => (at === undefined && d.at < now - period ? d.at : undefined);

/** Whether the redrawn tab of this view draws the group, its size aside: a share group has tabs of its own, a manual one no Members. */
export const draws = (d: GroupDetail, view: string) => d.summary.type !== 'share' && (d.summary.coordination !== 'manual' || view !== 'members');

/** Whether a tab that leaves a large group to the screen of before draws this one: an ordinary one, not too large. */
export function drawable(d: GroupDetail, ..._asked: unknown[]): boolean {
  return ordinary(d) && !tooMany(d);
}
