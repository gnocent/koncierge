// What the right column says of a chosen partition beyond its row: the age in words to write, and what the retention does to it.
// Pure: no Svelte, no DOM, no clock. Words are codes. Times are in seconds.
import type { GroupRetention, GroupRow, Position, RetentionPartition } from '../../../lib/api/groups';
import type { RetentionStatus } from '../../../lib/retention';

/** Why a line of the retention has no figure. */
export type Why = 'reading' | 'failed' | 'compacted' | 'unlimited' | 'shortHistory' | 'noLoss' | 'unprojected' | 'segments' | 'past';

export interface RetentionLines {
  /** The time the topic keeps its messages; null: unread or without limit. */
  keep: number | null;
  /** Messages a second the retention deletes. */
  purge: number | Why;
  /** The seconds left before it catches the position; null: the line is left out, a loss has happened and no date is given. */
  loss: number | Why | null;
}

/** `read`: undefined while it is read, null when the reading failed. `now`: the date of the view. */
export function retentionLines(read: GroupRetention | null | undefined, o: { topic: string; partition: number; now: number; lost: number | null }): RetentionLines {
  if (!read) {
    const why = read === null ? 'failed' : 'reading';
    return { keep: null, purge: why, loss: why };
  }
  const topic = read.topics.find((t) => t.topic === o.topic);
  const item = read.items.find((i) => i.topic === o.topic && i.partition === o.partition);
  const keep = topic?.retention_ms !== undefined && topic.retention_ms >= 0 ? topic.retention_ms / 1000 : null;
  const why: Why = topic?.compacted || item?.no_projection === 'compacted' ? 'compacted' : topic?.retention_ms === -1 ? 'unlimited' : item?.no_projection === 'short_history' ? 'shortHistory' : item?.no_projection === 'segments' || item?.no_projection === 'past' ? item.no_projection : 'unprojected';
  const left = item?.eta === undefined ? null : item.eta / 1000 - o.now;
  return {
    keep,
    purge: item?.purge_rate === undefined ? why : item.purge_rate / 3600,
    // A date that is past says that nothing came: it is not a date of a loss any more.
    loss: left !== null && left > 0 ? left : o.lost ? null : item?.no_overrun ? 'noLoss' : why,
  };
}

/** The sentence of a partition the retention threatens, or has let go since. Dates are in ms. */
export type Said =
  | { say: 'resumed'; at: number; lost: number }
  | { say: 'due' }
  | { say: 'between'; from: number; to: number }
  | { say: 'latest'; to: number };

/** `at`: the date of the answer. A single date of loss needs no sentence: the line of the loss gives it. */
export function retentionSaid(status: RetentionStatus, item: RetentionPartition, at: number): Said | null {
  if (status === 'resumed') return { say: 'resumed', at: item.overrun_seen_at ?? 0, lost: item.lost ?? 0 };
  if (status === 'due') return { say: 'due' };
  if ((status !== 'beyond' && status !== 'risk' && status !== 'danger') || item.method !== 'age') return null;
  const to = item.eta_late ?? 0;
  return item.eta !== undefined && item.eta > at ? { say: 'between', from: item.eta, to } : { say: 'latest', to };
}

/** What the topic keeps, for a partition the retention threatens or has reached; null otherwise, or when nothing of it is read.
 * Seconds; `retention` -1: no limit. `history`: the data there are, served for a short history only. */
export function keptSaid(read: GroupRetention | null | undefined, o: { topic: string; partition: number; status: RetentionStatus | null; lost: number | null }): { retention: number | null; segment: number | null; history: number | null } | null {
  const threatened = !!o.lost || (o.status !== null && ['overrun', 'danger', 'risk', 'resumed', 'due'].includes(o.status));
  const topic = read?.topics.find((t) => t.topic === o.topic);
  if (!threatened || !topic) return null;
  const item = read!.items.find((i) => i.topic === o.topic && i.partition === o.partition);
  const s = (ms: number | undefined) => (ms === undefined || ms <= 0 ? null : ms / 1000);
  const out = { retention: topic.retention_ms === -1 ? -1 : s(topic.retention_ms), segment: s(topic.segment_ms), history: s(item?.history_ms) };
  return out.retention === null && out.segment === null && out.history === null ? null : out;
}

/** Of the partitions shown, the one the retention reaches first; undefined when none says how long it has. */
export function closestToLoss<R extends { topic: string; partition: number }>(rows: R[], positions: Position[]): R | undefined {
  const shown = new Map(rows.map((r) => [`${r.topic}|${r.partition}`, r]));
  let found: R | undefined;
  let left = Infinity;
  for (const p of positions) {
    const row = shown.get(`${p.topic}|${p.partition}`);
    if (row && p.retention_left_ms !== undefined && p.retention_left_ms !== null && p.retention_left_ms < left) [found, left] = [row, p.retention_left_ms];
  }
  return found;
}

/** The ink of an age: a late one is amber under 5 minutes, red from 5. */
export const ageTone = (behind: number | null, late: boolean): 'ok' | 'warn' | 'bad' | undefined =>
  behind === null ? undefined : !late ? 'ok' : behind < 300 ? 'warn' : 'bad';

/** Where to read the messages of a position, one rule for the Lag and Members tabs. At a past date the position of then says nothing of what can be read now. */
export function places(row: { commit: number | null; end: number | null; past: number; lost: number | null }, at: number | undefined): { say: 'start' | 'end' | 'position' | 'around'; extra: Record<string, number> }[] {
  if (at !== undefined) return [];
  if (row.lost) return [{ say: 'start', extra: { from: 0 } }];
  if (row.past) return row.end === null ? [] : [{ say: 'end', extra: { around: row.end } }];
  return row.commit === null ? [] : [{ say: 'position', extra: { offset: row.commit } }, { say: 'around', extra: { around: row.commit } }];
}

/** Since when a partition that no longer advances stands still, s: its last advance, else what the server dates the freeze from. `atLeast`: that date is
 * only when Koncierge began to watch. Null when nothing dates it. */
export function stuckSince(row: { topic: string; partition: number; lastAdvance: number | null }, summary: Pick<GroupRow, 'blocked' | 'stalled'>): { at: number; atLeast: boolean } | null {
  const said = [...(summary.blocked ?? []), ...(summary.stalled ?? [])].find((b) => b.topic === row.topic && b.partition === row.partition);
  if (row.lastAdvance !== null) return { at: row.lastAdvance, atLeast: false };
  return said?.since ? { at: said.since / 1000, atLeast: !!said.no_commit } : null;
}
