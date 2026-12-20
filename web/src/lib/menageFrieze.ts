// The timeline of the cleanup screen (0.50), pure: one bar per candidate, from its last sign of life (or the start of the observation when
// none was seen) to the reading. Every date comes from the report (`since`, `since_at_least_days`, `observed_days`, the reading itself):
// none is invented, and an object with no date at all starts at the left edge of the axis and says so.
import type { Menage, Picked } from './menage.ts';
import { pickedItems } from './menage.ts';
import { selKey } from './menageMap.ts';

const DAY = 86_400_000;

/** Every candidate of the screen, topics then groups, in the order of the map. */
export function candidateRows(m: Menage): Picked[] {
  const all = new Set<string>();
  for (const c of [...m.cells, ...m.noBytes, ...m.unread]) if (c.candidate) all.add(selKey('topic', c.name));
  for (const g of m.groups) all.add(selKey('group', g.name));
  return pickedItems(m, all);
}

/** Where the bar of an object begins (epoch ms): its last sign of life, else the days known since the watch began; absent when neither is known. */
export function startOf(m: Pick<Menage, 'collectedAt'>, r: Pick<Picked, 'since' | 'atLeastDays'>): number | undefined {
  if (r.since !== undefined) return r.since;
  return r.atLeastDays !== undefined ? m.collectedAt - r.atLeastDays * DAY : undefined;
}

export interface FriezeRow {
  item: Picked;
  /** Epoch ms of the start of the bar (the left edge of the axis when no date is known). */
  start: number;
  /** No date at all: the bar starts at the beginning of the axis. */
  noDate: boolean;
  /** In % of the axis. */
  left: number;
  width: number;
  /** Groups only: where Kafka erases the offsets by itself, in %, when it is after the reading. */
  erasePct?: number;
}

export interface FriezeTick {
  pct: number;
  /** First of a month, epoch ms (UTC). */
  at: number;
}

export interface Frieze {
  from: number;
  to: number;
  topics: FriezeRow[];
  groups: FriezeRow[];
  /** The reading, the delay, the start of the observation (absent when unknown), in % of the axis. */
  nowPct: number;
  delayPct: number;
  delayAt: number;
  observedPct?: number;
  observedAt?: number;
  ticks: FriezeTick[];
}

/** The months that start inside the axis, at most 14. */
export function monthTicks(from: number, to: number, pct: (ms: number) => number): FriezeTick[] {
  const out: FriezeTick[] = [];
  const d = new Date(from);
  let at = Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1);
  while (at < to && out.length < 14) {
    out.push({ pct: pct(at), at });
    const n = new Date(at);
    at = Date.UTC(n.getUTCFullYear(), n.getUTCMonth() + 1, 1);
  }
  return out;
}

const MIN_WIDTH = 0.8;

/** The axis and the bars: the oldest first inside each part, then by name. */
export function friezeOf(m: Menage): Frieze {
  const items = candidateRows(m);
  const observedAt = m.observedDays !== undefined ? m.collectedAt - m.observedDays * DAY : undefined;
  const delayAt = m.collectedAt - m.idleDays * DAY;
  const starts = items.map((i) => startOf(m, i)).filter((s): s is number => s !== undefined);
  const from = Math.min(m.collectedAt - DAY, ...starts, ...(observedAt === undefined ? [] : [observedAt]));
  const erases = items.map((i) => i.offsetsErasedAt).filter((e): e is number => e !== undefined && e > m.collectedAt);
  const to = Math.max(m.collectedAt, ...erases);
  const span = to - from;
  const pct = (ms: number) => Math.max(0, Math.min(100, ((ms - from) / span) * 100));
  const nowPct = pct(m.collectedAt);
  const row = (item: Picked): FriezeRow => {
    const s = startOf(m, item);
    const left = s === undefined ? 0 : pct(s);
    return {
      item,
      start: s ?? from,
      noDate: s === undefined,
      left,
      width: Math.max(MIN_WIDTH, nowPct - left),
      erasePct: item.offsetsErasedAt !== undefined && item.offsetsErasedAt > m.collectedAt ? pct(item.offsetsErasedAt) : undefined,
    };
  };
  const order = (a: FriezeRow, b: FriezeRow) => a.start - b.start || a.item.name.localeCompare(b.item.name);
  const rows = items.map(row);
  return {
    from,
    to,
    topics: rows.filter((r) => r.item.kind === 'topic').sort(order),
    groups: rows.filter((r) => r.item.kind === 'group').sort(order),
    nowPct,
    delayPct: pct(delayAt),
    delayAt,
    observedPct: observedAt === undefined ? undefined : pct(observedAt),
    observedAt,
    ticks: monthTicks(from, to, pct),
  };
}
