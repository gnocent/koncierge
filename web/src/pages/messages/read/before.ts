// What the reader draws before « Lire », from the collection alone. Pure: no Svelte, no DOM, no clock.
import type { LogPartition } from '../../../lib/api/messages';
import type { Mode } from '../../../lib/messages/address.ts';
import { narrowed } from '../../../lib/zoomOn.ts';
import { cellsOf, waitingAt, worstOf, type State } from './readers.ts';
import { xOf, type Day } from './what.ts';

/** Where the reading chosen stands on the day, from x to x; null: an offset has no place in time. `lasts` (ms) null: not known. */
export function sliceOf(mode: Mode, day: Day, lasts: number | null, from: number | undefined, width: number): [number, number] | null {
  if (mode === 'offset') return null;
  if (mode === 'date') {
    if (from === undefined) return null;
    return [xOf(day, from, width), xOf(day, from + (lasts ?? 0), width)];
  }
  const end = day.from + day.step * day.total.length;
  return [mode === 'tail' || lasts === null ? width : xOf(day, end - lasts, width), width];
}

export interface Rack {
  rack: string | null;
  partitions: { id: number; broker: number | null }[];
}

export function byRack(partitions: { id: number; leader: number }[], racks: Map<number, string | null>): Rack[] {
  const out = new Map<string | null, Rack['partitions']>();
  for (const p of partitions) {
    const rack = racks.get(p.leader) ?? null;
    if (!out.has(rack)) out.set(rack, []);
    out.get(rack)!.push({ id: p.id, broker: p.leader < 0 ? null : p.leader });
  }
  return [...out].map(([rack, list]) => ({ rack, partitions: list.sort((a, b) => a.id - b.id) })).sort((a, b) => (a.rack === null ? 1 : b.rack === null ? -1 : a.rack.localeCompare(b.rack)));
}

/** The consumer groups of the topic, the one with the most ahead of it first; `unread` null: no partition says it. */
export function readersOf(partitions: LogPartition[]): { group: string; unread: number | null }[] {
  const names = [...new Set(partitions.flatMap((p) => (p.groups ?? []).map((g) => g.group)))];
  return names
    .map((group) => ({ group, unread: cellsOf(partitions, group, undefined).unread }))
    .sort((a, b) => (b.unread ?? -1) - (a.unread ?? -1) || a.group.localeCompare(b.group));
}

/** The `lu` of the screen, `partition:<n>` or `group:<name>`; null for anything else (another screen may write there). */
export function choiceOf(lu: string | null): { kind: 'partition'; id: number } | { kind: 'group'; name: string } | null {
  if (!lu) return null;
  const m = /^partition:(\d+)$/.exec(lu);
  if (m) return { kind: 'partition', id: Number(m[1]) };
  return lu.startsWith('group:') && lu.length > 6 ? { kind: 'group', name: lu.slice(6) } : null;
}

/** What the data already loaded say of one partition; each field absent when it is not known. */
export interface PartFacts {
  partition: number;
  /** Null: no leader; undefined: the topic is not read yet. */
  leader: number | null | undefined;
  replicas: number[];
  /** The replicas that are not in the ISR. */
  outOfSync: number[];
  start?: number;
  end?: number;
  /** Messages kept: the end less the start. */
  kept?: number;
  /** Produced over the day collected; null: not collected. */
  produced: number | null;
}

export function partFacts(
  id: number,
  log: LogPartition[],
  info: { id: number; leader: number; replicas: number[]; isr: number[] }[] | null | undefined,
  produced: number | null,
): PartFacts | null {
  const l = log.find((p) => p.partition === id);
  const i = info?.find((p) => p.id === id);
  if (!l && !i) return null;
  const [start, end] = [l?.start ?? undefined, l?.end ?? undefined];
  return {
    partition: id,
    leader: !i ? undefined : i.leader < 0 ? null : i.leader,
    replicas: i?.replicas ?? [],
    outOfSync: i ? i.replicas.filter((r) => !i.isr.includes(r)) : [],
    start,
    end,
    kept: start !== undefined && end !== undefined ? end - start : undefined,
    produced,
  };
}

/** Where a consumer group stands on one topic: what is ahead of it, since when, its state and the partitions where it is the most behind. */
export interface GroupFacts {
  group: string;
  /** Null: no partition says it. */
  unread: number | null;
  /** When the oldest message not read was written; null: not known. */
  since: number | null;
  state: State;
  /** At most three, the longest wait first (then the most messages). */
  worst: { partition: number; lag: number; behind: number | null }[];
  /** Where « Lire où il en est » would start; null when it waits nowhere. */
  at: { partition: number; offset: number } | null;
}

export function groupFacts(log: LogPartition[], group: string, offsetsAt: number | undefined): GroupFacts {
  const c = cellsOf(log, group, offsetsAt);
  const worst = log
    .flatMap((p) => {
      const g = p.groups?.find((x) => x.group === group);
      return g?.lag ? [{ partition: p.partition, lag: g.lag, behind: g.behind ?? null }] : [];
    })
    .sort((a, b) => (b.behind ?? -1) - (a.behind ?? -1) || b.lag - a.lag || a.partition - b.partition)
    .slice(0, 3);
  return { group, unread: c.unread, since: c.since, state: worstOf(c.cells), worst, at: waitingAt(log, group) };
}

/** The address a second click on a partition writes: the sentence reads that partition alone. Nothing is read. */
export function partitionNarrow(q: URLSearchParams, lu: string, id: number): string | null {
  return narrowed(q, lu, { partition: String(id), wait: '1' }, ['offset', 'around', 'before', 'after', 'until_offset', 'cursor']);
}

/** The same for a consumer group: the sentence starts at its position, the same one as « Lire où il en est »; null when it has none. */
export function positionNarrow(q: URLSearchParams, lu: string, at: { partition: number; offset: number } | null): string | null {
  if (!at) return null;
  return narrowed(q, lu, { partition: String(at.partition), offset: String(at.offset), wait: '1' }, ['around', 'before', 'after', 'from', 'until', 'until_offset', 'cursor', 'last', 'tail']);
}
