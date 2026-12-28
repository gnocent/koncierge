// The address of the Replays screen, and the translation of the old one. Pure: no DOM, no router, no clock.

export interface Address {
  axis: 'now' | 'past';
  view: 'draw' | 'table';
  /** The replay asked for. */
  job?: number;
  /** The topic whose replay is being written. */
  start?: string;
  offset: number;
  /** The filters of the past replays; empty: everything. */
  state: string[];
  actor: string[];
  target: string[];
  source: string[];
}

const words = (v: string | null) => (v ?? '').split(',').filter(Boolean);
const whole = (v: string | null) => (v !== null && /^\d+$/.test(v) ? Number(v) : undefined);

export function readAddress(q: URLSearchParams): Address {
  return {
    axis: q.get('by') === 'past' ? 'past' : 'now',
    view: q.get('as') === 'table' ? 'table' : 'draw',
    job: whole(q.get('job')),
    start: q.get('start') || undefined,
    offset: whole(q.get('offset')) ?? 0,
    state: words(q.get('state')),
    actor: words(q.get('actor')),
    target: words(q.get('target')),
    source: words(q.get('source')),
  };
}

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  return q.get('as') === 'advance' ? { as: null } : null;
}
