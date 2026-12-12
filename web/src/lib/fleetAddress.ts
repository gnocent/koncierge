// The view and the open cluster of the home of the fleet, in the address. Pure (no import of the app): the specs without a browser read it.

/** The three views of the home: the blocks, the compact rows, the table. */
export type FleetViewName = 'full' | 'dense' | 'table';

/** The view that the address asks for: `as=table`, else `dense=1`, else the blocks. */
export function fleetViewOf(q: URLSearchParams): FleetViewName {
  if (q.get('as') === 'table') return 'table';
  return q.get('dense') === '1' ? 'dense' : 'full';
}

/** The parameters of the address for a view; the one at its default is null. */
export function viewParams(v: FleetViewName): { dense: string | null; as: string | null } {
  return { dense: v === 'dense' ? '1' : null, as: v === 'table' ? 'table' : null };
}

/** The cluster whose detail the address opens, or null. */
export function openedOf(q: URLSearchParams): string | null {
  return q.get('cluster') || null;
}
