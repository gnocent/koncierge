// The address of the Audit of every cluster: what it says, and the older ones it still understands. Pure: no Svelte, no DOM, no clock.

const DAY = 86_400_000;
export const SPANS = { '24h': DAY, '7d': 7 * DAY, '30d': 30 * DAY } as const;
export type Span = keyof typeof SPANS;
export type By = 'actor' | 'object' | 'cluster';

export interface AuditAddress {
  view: 'drawing' | 'table';
  /** Undefined: by account, or by object when there is one account only. */
  by?: By;
  period: Span;
  /** A period of free dates (`period=other`), 30 days at the most; a longer one is for the table. */
  dates?: { from: number; to?: number };
  /** The table is there because the drawing does not hold the period: said above it. */
  long: boolean;
}

/** The parameters to change so that an older address reads as today's; undefined when there is none. */
export function translate(q: URLSearchParams): Record<string, string | undefined> | undefined {
  // The entry goes with the frieze that opened it: kept, it would bring the table back.
  return q.get('as') === 'frieze' ? { as: undefined, entry: undefined } : undefined;
}

export function readAddress(q: URLSearchParams, now: number): AuditAddress {
  const by = q.get('by');
  const period = q.get('period');
  const from = Number(q.get('from'));
  const to = Number(q.get('to'));
  const free = period === 'other' && from > 0 ? { from, to: to > 0 ? to : undefined } : undefined;
  const long = period === 'all' || (period === 'other' && (!free || (free.to ?? now) - free.from > SPANS['30d']));
  // One entry, or a restoration that was prepared, is read on its line.
  const table = long || q.get('as') === 'table' || q.has('entry') || q.has('plan');
  return {
    view: table ? 'table' : 'drawing',
    by: by === 'actor' || by === 'object' || by === 'cluster' ? by : undefined,
    period: period === '7d' || period === '30d' ? period : '24h',
    dates: long ? undefined : free,
    long,
  };
}

export const axisOf = (by: By | undefined, people: number): By => by ?? (people === 1 ? 'object' : 'actor');
