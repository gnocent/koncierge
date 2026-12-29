// The address of the Topics screen: the axis, the view, the object chosen and the states that the pills of the foot keep, and the
// translation of the addresses of the screen it replaces. Pure: no DOM, no router, no clock.
import { STATE_CODES, type TopicStateCode as StateCode } from '../../lib/topicState.ts';

export { STATE_CODES, type StateCode };

export const AXES = ['size', 'produced', 'read', 'lag', 'retention', 'split', 'batches'] as const;
export type Axis = (typeof AXES)[number];
export type View = 'draw' | 'time' | 'table';

export interface Lu {
  kind: 'topic' | 'family';
  name: string;
}

export interface Address {
  axis: Axis;
  view: View;
  /** The object chosen; null: the screen chooses. */
  lu: Lu | null;
  states: StateCode[];
}

export function parseStates(v: string | null): StateCode[] {
  const asked = (v ?? '').split(',');
  return STATE_CODES.filter((s) => asked.includes(s));
}

export function parseLu(v: string | null): Lu | null {
  const m = /^(topic|family):(.+)$/.exec(v ?? '');
  return m ? { kind: m[1] as Lu['kind'], name: m[2] } : null;
}

export const luParam = (lu: Lu | null): string | null => (lu ? `${lu.kind}:${lu.name}` : null);

/** A pill holds the codes of one word: they go on or off together. */
export function toggleStates(on: StateCode[], codes: StateCode[]): string | null {
  const off = codes.every((c) => on.includes(c));
  return STATE_CODES.filter((s) => (off ? on.includes(s) && !codes.includes(s) : on.includes(s) || codes.includes(s))).join(',') || null;
}

export function readAddress(q: URLSearchParams): Address {
  const past = q.has('at');
  let axis = AXES.find((a) => a === q.get('by')) ?? 'size';
  // The retention and the partitioning are not kept in the past.
  if (past && (axis === 'retention' || axis === 'split')) axis = 'size';
  const as = q.get('as');
  let view: View = as === 'time' ? 'time' : as === 'table' || (as === null && q.has('sort')) ? 'table' : 'draw';
  if (view === 'time' && (axis === 'retention' || axis === 'split' || axis === 'batches')) view = 'draw';
  return { axis, view, lu: parseLu(q.get('lu')), states: parseStates(q.get('state')) };
}

const SORT_OF: Record<Exclude<Axis, 'size' | 'split' | 'batches'>, { sort: string; down: boolean }> = {
  produced: { sort: 'rate', down: true },
  read: { sort: 'read', down: true },
  lag: { sort: 'age', down: true },
  retention: { sort: 'kept', down: false },
};

/** What the table is sorted on until a head is pressed: the axis chosen. The bytes are not kept in the past. */
export function tableSort(axis: Axis, past: boolean): { sort: string; down: boolean } {
  return axis === 'size' || axis === 'split' || axis === 'batches' ? { sort: past ? 'partitions' : 'bytes', down: true } : SORT_OF[axis];
}

const BY_OF_COLOR: Record<string, Axis> = { throughput: 'produced', lag: 'lag', retention: 'retention' };

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  const as = q.get('as');
  const by = q.get('by');
  if (as === 'map' || as === 'blocks') out.as = null;
  if (as === 'split') Object.assign(out, { as: null, by: 'split' });
  if (by === 'growth') Object.assign(out, { as: 'time', by: 'size' });
  const color = q.get('color');
  if (color !== null) {
    out.color = null;
    if (BY_OF_COLOR[color] && by === null && as !== 'split') out.by = BY_OF_COLOR[color];
    if (color === 'unread' && !q.has('readers')) out.readers = 'none';
    if (color === 'under_replicated' && !q.has('state')) out.state = 'under_replicated';
  }
  if (q.has('unit')) out.unit = null;
  return Object.keys(out).length ? out : null;
}
