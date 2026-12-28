// The address of the tab Health of a broker and of a host, and the translation of the old ones. Pure: no DOM, no router, no clock.

export type Subject = 'broker' | 'machine';

const BANDS = { broker: ['kafka', 'replication', 'leaders', 'cpu', 'disk'], machine: ['kafka', 'cpu', 'io', 'net'] } as const;

/** What is chosen: a band, or one disk (`dir`: a log directory of the broker, a mount point of the host). */
export type Lu = { band: 'kafka' | 'replication' | 'leaders' | 'cpu' | 'io' | 'net' | 'disk' } | { disk: string };

export interface Address {
  /** null: what the verdict says. */
  lu: Lu | null;
  /** null: the drawing. `repl` is a broker's alone. */
  view: 'curves' | 'repl' | null;
}

export function parseLu(subject: Subject, v: string | null): Lu | null {
  if (v === null) return null;
  if (v.startsWith('disk:')) return v.length > 5 ? { disk: v.slice(5) } : null;
  if (subject === 'broker' && v === 'disk') return { band: 'disk' };
  const band = BANDS[subject].find((b) => b === v);
  return band ? { band } : null;
}

export const luParam = (lu: Lu | null): string | null => (!lu ? null : 'disk' in lu ? `disk:${lu.disk}` : lu.band);

export function readAddress(subject: Subject, q: URLSearchParams): Address {
  const view = q.get('view');
  return {
    lu: parseLu(subject, q.get('lu')),
    view: view === 'curves' || (view === 'repl' && subject === 'broker') ? view : null,
  };
}

/** What an old address changes to, to be set once when the tab opens; null when there is nothing to translate. */
export function translate(subject: Subject, q: URLSearchParams): Record<string, string | null> | null {
  const view = q.get('view');
  if (view === 'sat' || view === 'rate') return { view: 'curves' };
  if (view !== 'disk') return null;
  // A host has one gauge per disk: none is named, the verdict chooses.
  return subject === 'broker' && !q.get('lu') ? { view: null, lu: 'disk' } : { view: null };
}
