// The readers of a topic as the screen says them, from the answer of `?positions=1` and what is kept of the topic.
// Ages and dates are in seconds; an age not known is null, never 0. The order is the server's. Pure: no Svelte.

import type { EffectiveRetention, TopicReaderPlace, TopicReaders } from '../../../lib/api/topics';
import { LATE_MS, lateLevel } from '../../../lib/groupFacts.ts';
import { oldestOf } from '../settings/facts.ts';

export type Kind = 'stopped' | 'late' | 'unmeasured' | 'ok';
/** `lateUnknown`: a manual group whose activity is not known, never said stopped. `unread`: its lag was not read. */
export type Word = 'stopped' | 'slow' | 'catching' | 'late' | 'lateUnknown' | 'ok' | 'unmeasured' | 'unread' | 'pastEnd';
export type Tone = 'bad' | 'warn' | 'ok' | 'mute';

/** A partition of a reader, or a band past 64 partitions (`id` null). */
export interface Row {
  id: number | null;
  age: number | null;
  lag: number | null;
  lost: number;
  /** The age is a least one. */
  open: boolean;
  pastEnd: boolean;
  /** How old the oldest message kept is, where its bar begins; null: the left edge. */
  start: number | null;
}

/** Its members; null when they are not known: a group that picks its partitions itself, or that its coordinator did not describe. */
export const membersOf = (g: TopicReaderPlace): number | null => (g.coordination === 'manual' || (!g.members && g.state === '') ? null : (g.members ?? null));

export interface Reader {
  group: string;
  kind: Kind;
  word: Word;
  tone: Tone;
  /** What follows « depuis »: its last advance (`stopped`), the start of the rise (`slow`). */
  since: number | null;
  /** The oldest unread. */
  age: number | null;
  atLeast: boolean;
  /** Messages the retention deleted unread; 0 also when not known. */
  lost: number;
  /** null: no position is given, `from.no_positions` says why. */
  rows: Row[] | null;
  from: TopicReaderPlace;
}

export interface Facts {
  at: number;
  readers: Reader[];
  /** More readers than have a band each. */
  crowd: boolean;
  counts: Record<Kind, number>;
  /** No reader is listed and nothing says there is none. */
  unknown: boolean;
  /** The oldest unread of all, 0 when nothing waits. */
  worst: number;
  /** Where what is kept ends; null: no line. */
  limit: { age: number; by: 'set' | 'size' } | null;
  /** Nothing erases by age: compacted or without a limit. */
  endless: boolean;
  /** Why the retention is not known: not read, or a view at a date. */
  unsaid: 'unread' | 'past' | null;
}

export const CROWD = 5;
// Over a year, a limit says nothing of what the drawing shows.
const FAR_MS = 365 * 86_400_000;

function kept(r: EffectiveRetention | undefined): Pick<Facts, 'limit' | 'endless'> {
  const none = { limit: null, endless: false };
  if (!r || r.verdict === 'unknown') return none;
  if (r.verdict === 'unlimited' || r.verdict === 'compacted') return { limit: null, endless: true };
  const by = r.verdict === 'size' ? 'size' : 'set';
  const ms = by === 'size' ? r.median_ms : r.set_ms;
  if (ms === undefined || ms <= 0) return none;
  return ms > FAR_MS ? { limit: null, endless: true } : { limit: { age: ms / 1000, by }, endless: false };
}

/** Where the bar of each partition begins, according to what limits the topic. */
function starts(r: EffectiveRetention | undefined, limit: Facts['limit'], partitions: number[] | undefined): (i: number) => number | null {
  const all = limit?.age ?? null;
  const own = r && (r.verdict === 'size' || r.verdict === 'not_yet' || r.verdict === 'size_soon');
  if (!own || !partitions) return () => all;
  const by = new Map(r.partitions.map((p) => [p.partition, r.verdict === 'size' ? p.kept_ms : oldestOf(p)]));
  return (i) => {
    const ms = by.get(partitions[i]);
    return ms === undefined || ms === null ? null : ms / 1000;
  };
}

function readerOf(g: TopicReaderPlace, partitions: number[] | undefined, start: (i: number) => number | null): Reader {
  const p = g.positions;
  const rows = p
    ? p.age_s.map((age, i): Row => {
        const id = partitions?.[i] ?? null;
        return { id, age, lag: p.lag?.[i] ?? null, lost: p.lost?.[i] ?? 0, open: id !== null && !!p.open?.includes(id), pastEnd: id !== null && !!p.past_end?.includes(id), start: start(i) };
      })
    : null;
  const b = g.behind;
  const known = [...(b ? [(b.age ?? b.hi ?? b.lo) / 1000] : []), ...(rows ?? []).flatMap((r) => (r.age === null ? [] : [r.age]))];
  const age = g.lag === 0 ? 0 : known.length ? Math.max(...known) : null;
  const late = age !== null && age * 1000 >= LATE_MS;
  const waits = (g.lag ?? 0) > 0;
  // The rule of `isStopped` (lib/lag.ts, which brings the words with it).
  const stopped = waits && (g.coordination === 'manual' ? g.active === 'inactive' : membersOf(g) === 0);
  const pastEnd = !!p?.past_end?.length;
  // A partition with neither: its end was not read, or it has no position.
  const blank = !!rows?.some((r) => r.age === null && r.lag === null);
  const unmeasured = g.lag === undefined || pastEnd || (!late && (!!g.undated || blank || (waits && (age === null || !!b?.open))));
  const kind: Kind = stopped ? 'stopped' : late && g.lag !== undefined ? 'late' : unmeasured ? 'unmeasured' : 'ok';
  let word: Word = 'ok';
  let since: number | undefined;
  if (kind === 'stopped') {
    word = 'stopped';
    since = g.last_advance;
  } else if (kind === 'late') {
    const state = g.catchup?.state;
    word = g.coordination === 'manual' && g.active === 'unknown' ? 'lateUnknown' : state === 'never' ? 'slow' : state === 'eta' ? 'catching' : 'late';
    if (word === 'slow') since = g.catchup?.since;
  } else if (kind === 'unmeasured') {
    word = g.lag === undefined ? 'unread' : pastEnd && !g.undated ? 'pastEnd' : 'unmeasured';
  }
  const tone: Tone = kind === 'stopped' ? 'bad' : kind === 'late' ? lateLevel(age! * 1000)! : kind === 'ok' ? 'ok' : 'mute';
  const lost = g.lost_messages ?? (rows ?? []).reduce((n, r) => n + r.lost, 0);
  return { group: g.group, kind, word, tone, since: since ? since / 1000 : null, age, atLeast: !!age && (!!g.undated || !!b?.open), lost, rows, from: g };
}

/** `state`: that of the topic, which says whether « no reader » is known. */
export function readerFacts(answer: TopicReaders, retention: EffectiveRetention | undefined, state?: string): Facts {
  // What is really kept is measured live only.
  const r = answer.live ? retention : undefined;
  const { limit, endless } = kept(r);
  const start = starts(r, limit, answer.partitions);
  const readers = (answer.items ?? []).map((g) => readerOf(g, answer.partitions, start));
  const counts: Record<Kind, number> = { stopped: 0, late: 0, unmeasured: 0, ok: 0 };
  for (const g of readers) counts[g.kind]++;
  return {
    at: answer.at / 1000,
    readers,
    crowd: readers.length > CROWD,
    counts,
    // Other states may hide that the readers are not known: only these two say there is none.
    unknown: !readers.length && state !== undefined && state !== 'no_reader' && state !== 'ok',
    worst: Math.max(0, ...readers.map((g) => g.age ?? 0)),
    limit,
    endless,
    unsaid: !answer.live ? 'past' : !r || r.verdict === 'unknown' ? 'unread' : null,
  };
}

/** The reader the address names, else the first of the ranking. */
export const chosenReader = (readers: Reader[], name: string | null | undefined): Reader | null => readers.find((g) => g.group === name) ?? readers[0] ?? null;

/** A hatched grey bar is drawn for it: a partition, or the whole reader, that is not measured. */
export const hatched = (g: Reader): boolean => (g.rows?.length ? g.rows.some((r) => r.pastEnd || (r.age === null && r.lag !== 0)) : g.age === null);

/** The keys of the curves, in an order that the ranking does not move. */
export const gridKeys = (readers: Reader[], topic: string, cap: number): string =>
  readers.slice(0, cap).map((g) => `${g.group}|${topic}`).sort().join('\n');
