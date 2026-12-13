// The view and the open cluster of the home of the fleet, in the address. Pure (no import of the app): the specs without a browser read it.

import type { FleetSpan } from './api/home';

/** The views of the home: Control (the default), Topology, the compact rows, the table; `full` is the former blocks (kept until they go). */
export type FleetViewName = 'controle' | 'topologie' | 'dense' | 'table' | 'full';

const VIEWS: readonly FleetViewName[] = ['controle', 'topologie', 'dense', 'table', 'full'];

/** The view that the address asks for: `as=<view>`, else `dense=1`, else Control (the former `as=synthese` is no view any more: it leads there too). */
export function fleetViewOf(q: URLSearchParams): FleetViewName {
  const as = q.get('as') as FleetViewName | null;
  if (as && VIEWS.includes(as)) return as;
  return q.get('dense') === '1' ? 'dense' : 'controle';
}

/** The parameters of the address for a view; the one at its default is null. */
export function viewParams(v: FleetViewName): { dense: string | null; as: string | null } {
  return { dense: v === 'dense' ? '1' : null, as: v === 'controle' || v === 'dense' ? null : v };
}

/** The cluster whose detail the address opens, or null. */
export function openedOf(q: URLSearchParams): string | null {
  return q.get('cluster') || null;
}

/** The span of the strip of the summary: `span=7d`, anything else (or nothing) is 24 h. */
export function spanOf(q: URLSearchParams): FleetSpan {
  return q.get('span') === '7d' ? '7d' : '24h';
}

/** The parameter of the address for a span; 24 h, the default, leaves none. */
export function spanParam(s: FleetSpan): string | null {
  return s === '7d' ? '7d' : null;
}
