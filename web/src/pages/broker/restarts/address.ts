// The address of the tab Restarts of a broker. Pure: no DOM, no router, no clock.
import type { ReadyUnit } from '../../../lib/api/operations';

export type Scope = 'broker' | 'machine' | 'rack';
export type Lu = { kind: 'run'; left: number } | { kind: 'broker'; id: number };

export interface Address {
  by: Scope;
  view: 'draw' | 'table';
  /** The object chosen; null: the screen chooses. */
  lu: Lu | null;
}

export function parseLu(v: string | null): Lu | null {
  const m = /^(run|broker):(\d+)$/.exec(v ?? '');
  if (!m) return null;
  return m[1] === 'run' ? { kind: 'run', left: Number(m[2]) } : { kind: 'broker', id: Number(m[2]) };
}

export const luParam = (lu: Lu | null): string | null => (!lu ? null : lu.kind === 'run' ? `run:${lu.left}` : `broker:${lu.id}`);

export function readAddress(q: URLSearchParams): Address {
  const by = q.get('by');
  return { by: by === 'machine' || by === 'rack' ? by : 'broker', view: q.get('as') === 'table' ? 'table' : 'draw', lu: parseLu(q.get('lu')) };
}

/** What is asked to the server for that scope; null when the machine or the rack of the broker is not known. */
export function unitOf(by: Scope, broker: { id: number; machine?: string; rack?: string }): ReadyUnit | null {
  if (by === 'broker') return { broker: String(broker.id) };
  if (by === 'machine') return broker.machine ? { machine: broker.machine } : null;
  return broker.rack ? { rack: broker.rack } : null;
}
