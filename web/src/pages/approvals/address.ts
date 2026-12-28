// The address of the Approvals screen, and the translation of the old ones. Pure: no DOM, no router, no clock.

/** The pills of the foot, in their order. The three first are the requests that wait; `all` has no pill. */
export const PILLS = ['todo', 'mine', 'notmine', 'running', 'executed', 'refused', 'withdrawn', 'failed', 'expired'] as const;
export type Pill = (typeof PILLS)[number];
export type Choice = Pill | 'all';

export interface Address {
  approval?: number;
  state: Choice;
  by: 'due' | 'kind' | 'who';
  view: 'draw' | 'table';
  kind?: string;
  who?: string;
  destructive: boolean;
  q: string;
}

export function readAddress(q: URLSearchParams): Address {
  const state = q.get('state');
  const by = q.get('by');
  const id = q.get('approval');
  return {
    approval: id && /^\d+$/.test(id) ? Number(id) : undefined,
    state: state === 'all' ? 'all' : (PILLS.find((p) => p === state) ?? 'todo'),
    by: by === 'kind' || by === 'who' ? by : 'due',
    view: q.get('as') === 'table' ? 'table' : 'draw',
    kind: q.get('kind') || undefined,
    who: q.get('who') || undefined,
    destructive: q.get('nature') === 'destructive',
    q: q.get('q') ?? '',
  };
}

/** The `state` to write for a pill: the default one is not written. */
export const stateParam = (c: Choice): string | null => (c === 'todo' ? null : c);

/** The state to ask of the server: the three kinds of waiting requests are one reading. */
export const serverState = (c: Choice): string => (c === 'todo' || c === 'mine' || c === 'notmine' ? 'pending' : c);

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  if (q.get('as') === 'kinds') Object.assign(out, { as: null, by: 'kind' });
  if (q.get('state') === 'pending') out.state = null;
  return Object.keys(out).length ? out : null;
}
