// What the open lane of the events is made of: a row for each kind of object, its columns and what is told of it, and the curve of the
// partitions that miss a copy. Pure.
import type { Cell } from '../../components/lanes/types';
import type { LanesRead } from '../../lib/api/chronicle';
import type { Picto } from '../../lib/pictos';

export type Told = LanesRead['events']['told'][number];
export interface KindRow { key: string; icon: Picto; total: number | null; cells: Cell[]; inner: Cell[]; told: Told[] }

const ICONS: Record<string, Picto> = { brokers: 'broker', partitions: 'copies', groups: 'people', topics: 'messages', acl: 'lock', connect: 'plug', schema: 'messages' };
const kindOf = (type: string): string =>
  /^(broker|log_dir|quorum|controller)/.test(type) ? 'brokers'
  : /^(leader|isr|partition_|replicas|reassign)/.test(type) ? 'partitions'
  : /^(group|offset)/.test(type) ? 'groups'
  : /^(topic|partitions)/.test(type) ? 'topics'
  : /^acl/.test(type) ? 'acl'
  : /^connector/.test(type) ? 'connect' : 'schema';

export function kindRows(a: LanesRead): KindRow[] {
  const cells = (list: LanesRead['events']['kinds'][number]['cells'], step: number): Cell[] => list.map(([at, n, expected, warn, bad]) => ({ at, step, n, expected, warn, bad }));
  return a.events.kinds.map((k) => ({
    key: k.kind,
    icon: ICONS[k.kind] ?? 'events',
    total: k.total,
    cells: cells(k.cells, a.step_ms),
    inner: cells(k.inner ?? [], a.focus?.step_ms ?? a.step_ms),
    told: a.events.told.filter((x) => kindOf(x.type) === k.kind),
  }));
}

/** The rows share the height under the head of the lane; those a cause tells something of take more. */
export function places(keys: string[], y: number, h: number, cause: boolean): { y: number; h: number }[] {
  const weight = (key: string) => (cause ? ({ brokers: 1.25, partitions: 1.5, groups: 1.15 }[key] ?? 0.72) : 1);
  const all = keys.reduce((s, k) => s + weight(k), 0);
  let at = y + 32;
  return keys.map((k) => {
    const mine = (Math.max(0, h - 36) * weight(k)) / all;
    const place = { y: at, h: mine };
    at += mine;
    return place;
  });
}

/** The line of the partitions that miss a copy: from none at `at`, a step at each point, held to `end` while some still do. */
export function steps(isr: [number, number][], at: number, end: number): [number, number][] {
  const out: [number, number][] = [[at, 0]];
  for (const [ts, n] of isr) {
    const last = out[out.length - 1];
    out.push([ts, last[1]], [ts, n]);
  }
  const last = out[out.length - 1];
  if (last[1] > 0 && end > last[0]) out.push([end, last[1]]);
  return out;
}

/** Where the words of a cause are written: after its link, else before the date when they do not fit there and more room is left. */
export function beside(need: number, xc: number, left: number, right: number): { x: number; anchor: 'start' | 'end'; room: number } {
  const after = right - xc - 52;
  const before = xc - left - 12;
  return need > after && before > after ? { x: xc - 6, anchor: 'end', room: before } : { x: xc + 46, anchor: 'start', room: after };
}

/** Words after the end of a curve drawn from the date: where they begin and how much room they have, or none when they do not fit there. */
export function pastCurve(need: number, last: number, from: number, right: number): { x: number; anchor: 'start'; room: number } | null {
  const x = Math.max(from, last + 14);
  const room = right - x - 4;
  return room >= need ? { x, anchor: 'start', room } : null;
}

/** Cut words that keep too few letters say nothing: « 3… » is not a name. */
export const readable = (cut: string, whole: string): boolean => cut === whole || cut.length >= 9;
