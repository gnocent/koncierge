// The address of the Families screen, and the translation of the old ones. Pure: no DOM, no router, no clock.
import { luParam, parseLu, parseStates, type StateCode } from '../topics/address.ts';

export { toggleStates } from '../topics/address.ts';

export const AXES = ['size', 'produced', 'read', 'lag'] as const;
export type Axis = (typeof AXES)[number];
export type View = 'draw' | 'time' | 'table';

export interface Address {
  axis: Axis;
  view: View;
  /** The family chosen; null: the screen chooses. */
  lu: string | null;
  states: StateCode[];
}

export const familyParam = (name: string | null): string | null => luParam(name === null ? null : { kind: 'family', name });

export function readAddress(q: URLSearchParams): Address {
  const as = q.get('as');
  const lu = parseLu(q.get('lu'));
  return {
    axis: AXES.find((a) => a === q.get('by')) ?? 'size',
    view: as === 'time' ? 'time' : as === 'table' || (as === null && q.has('sort')) ? 'table' : 'draw',
    lu: lu?.kind === 'family' ? lu.name : null,
    states: parseStates(q.get('state')),
  };
}

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  if (q.get('as') === 'map') out.as = null;
  // The growth said what the size says in time: the table, which has its own columns, stays.
  if (q.get('by') === 'growth') {
    out.by = null;
    if (q.get('as') !== 'table') out.as = 'time';
  }
  // The table alone has a unit to choose.
  if (q.has('unit') && !(q.get('as') === 'table' && q.get('unit') === 'bytes')) out.unit = null;
  return Object.keys(out).length ? out : null;
}
