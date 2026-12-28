// The rows of the table of the readers of a topic: filtered, then sorted. Without a sort, the ranking of the server; what is not known
// stays last both ways. Pure.
import { CROWD, membersOf, type Facts, type Kind, type Reader } from './facts.ts';

export interface ReaderRow {
  g: Reader;
  rank: number;
  /** What it reads of what is produced, 1: all of it; null not known. */
  share: number | null;
  rate: number | null;
  members: number | null;
  /** How long before it loses messages, ms; negative: already. */
  left: number | null;
}

export type SortKey = 'rank' | 'name' | 'members' | 'rate' | 'share' | 'lag' | 'age' | 'gap' | 'left';

const VALUES: Record<SortKey, (r: ReaderRow) => number | string | null> = {
  rank: (r) => r.rank,
  name: (r) => r.g.group,
  members: (r) => r.members,
  rate: (r) => r.rate,
  share: (r) => r.share,
  lag: (r) => r.g.from.lag ?? null,
  age: (r) => r.g.age,
  gap: (r) => r.g.from.gap_ms ?? null,
  left: (r) => r.left,
};

export const ONLY: readonly Kind[] = ['late', 'stopped', 'ok', 'unmeasured'];
/** The `only=` of the address, where `unmeasured` is written `unknown`. */
export const readOnly = (v: string | null): Kind | undefined => (v === 'unknown' ? 'unmeasured' : ONLY.find((k) => k === v && k !== 'unmeasured'));

export function readerRows({ facts, produced, q = '', only, sort = 'rank', down = false }: { facts: Facts; produced?: number; q?: string; only?: Kind; sort?: SortKey; down?: boolean }): ReaderRow[] {
  const find = q.trim().toLowerCase();
  const rows = facts.readers.map((g, rank): ReaderRow => {
    const { from } = g;
    const rate = from.rate_unknown ? null : from.rate;
    const kept = from.retention_left;
    return {
      g,
      rank,
      rate,
      share: rate === null || !produced || from.type === 'share' ? null : rate / produced,
      members: membersOf(from),
      left: from.type === 'share' ? null : kept?.lost ? -1 : (kept?.ms ?? null),
    };
  });
  const value = VALUES[sort];
  return rows
    .filter((r) => (!only || r.g.kind === only) && (!find || r.g.group.toLowerCase().includes(find) || !!r.g.from.team?.toLowerCase().includes(find)))
    .sort((a, b) => {
      const [x, y] = [value(a), value(b)];
      if (x === null || y === null) return x === y ? a.rank - b.rank : x === null ? 1 : -1;
      const d = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
      return (down ? -d : d) || a.rank - b.rank;
    });
}

/** The facts of the drawing under the filter of the address: the ranking kept, the scale that of all the readers. */
export function shownFacts(facts: Facts, q: string, only: Kind | undefined): Facts {
  if (!q.trim() && !only) return facts;
  const readers = readerRows({ facts, q, only }).map((r) => r.g);
  return { ...facts, readers, crowd: readers.length > CROWD };
}
