// The address of the Before and after screen, and the translation of the old ones. Pure: no DOM, no router, no clock.

export type Axis = 'broker' | 'topic';
export type View = 'draw' | 'table';
export type Open = { kind: 'broker'; id: number } | { kind: 'machine'; host: string } | { kind: 'topics' } | { kind: 'groups' };

export interface Address {
  axis: Axis;
  view: View;
  /** Unix ms; null: the screen takes the last hour. */
  from: number | null;
  to: number | null;
  /** What the side panel shows; null: nothing was asked. */
  open: Open | null;
}

export function parseOpen(v: string | null): Open | null {
  if (v === 'topics' || v === 'groups') return { kind: v };
  const broker = /^b(\d+)$/.exec(v ?? '');
  if (broker) return { kind: 'broker', id: Number(broker[1]) };
  const machine = /^m(.+)$/.exec(v ?? '');
  return machine ? { kind: 'machine', host: machine[1] } : null;
}

export function openParam(open: Open | null): string | null {
  if (!open) return null;
  if (open.kind === 'broker') return `b${open.id}`;
  return open.kind === 'machine' ? `m${open.host}` : open.kind;
}

const date = (v: string | null) => (/^\d+$/.test(v ?? '') ? Number(v) : null);

export function readAddress(q: URLSearchParams): Address {
  return {
    axis: q.get('by') === 'topic' ? 'topic' : 'broker',
    view: q.get('view') === 'table' ? 'table' : 'draw',
    from: date(q.get('from')),
    to: date(q.get('to')) ?? date(q.get('at')),
    open: parseOpen(q.get('open')),
  };
}

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const view = q.get('view');
  return view === 'racks' || view === 'flux' ? { view: null } : null;
}
