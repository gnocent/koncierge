// The address of the tab Replicas of a broker, and the translation of the old ones. Pure: no DOM, no router, no clock.

export const AXES = ['size', 'growth', 'produced'] as const;
export type Axis = (typeof AXES)[number];
export type View = 'draw' | 'time' | 'table';

export type Lu = { kind: 'partition'; topic: string; partition: number } | { kind: 'topic' | 'family'; name: string } | { kind: 'broker'; id: number };

export interface Address {
  axis: Axis;
  view: View;
  /** The object chosen; null: the screen chooses. */
  lu: Lu | null;
  q: string;
  /** The one family or topic shown, by its exact name; absent: all. */
  family?: string;
  topic?: string;
  /** The comparison of the foot, under the names of the address and of the server. */
  cmp: 'hour' | 'day' | 'week' | null;
  unit: 'bytes' | null;
  dir: string | null;
  /** Axis Produced, view in time: one line per partition, the most written ones of the broker, all topics together. */
  parts?: boolean;
}

const CMP = { '1h': 'hour', '1d': 'day', '1w': 'week' } as const;

/** `<topic>/<n>`: a topic name never holds a slash. */
function partitionOf(v: string): Lu | null {
  const m = /^([^/]+)\/(\d+)$/.exec(v);
  return m ? { kind: 'partition', topic: m[1], partition: Number(m[2]) } : null;
}

export function parseLu(v: string | null): Lu | null {
  const m = /^(partition|topic|broker|family):(.+)$/.exec(v ?? '');
  if (!m) return null;
  const [, kind, name] = m;
  if (kind === 'partition') return partitionOf(name);
  if (kind === 'broker') return /^\d+$/.test(name) ? { kind, id: Number(name) } : null;
  return { kind: kind as 'topic' | 'family', name };
}

export function luParam(lu: Lu | null): string | null {
  if (!lu) return null;
  if (lu.kind === 'partition') return `partition:${lu.topic}/${lu.partition}`;
  return lu.kind === 'broker' ? `broker:${lu.id}` : `${lu.kind}:${lu.name}`;
}

/** `plain` is the view of an address that names none: the Table on a phone. */
export function readAddress(q: URLSearchParams, plain: View = 'draw'): Address {
  const as = q.get('as');
  const cmp = q.get('cmp');
  return {
    axis: AXES.find((a) => a === q.get('by')) ?? 'size',
    view: as === 'draw' || as === 'time' || as === 'table' ? as : plain,
    lu: parseLu(q.get('lu')),
    q: q.get('q') ?? '',
    ...(q.get('family') ? { family: q.get('family')! } : {}),
    ...(q.get('topic') ? { topic: q.get('topic')! } : {}),
    cmp: cmp === '1h' || cmp === '1d' || cmp === '1w' ? CMP[cmp] : null,
    unit: q.get('unit') === 'bytes' ? 'bytes' : null,
    dir: q.get('dir') || null,
    ...(q.get('parts') === '1' ? { parts: true } : {}),
  };
}

/** Whether the lines are only some of what the broker holds. */
export const isNarrowed = (a: Address): boolean => !!(a.q.trim() || a.family || a.topic);

/** What an old address changes to, to be set once when the tab opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  const view = q.get('view');
  if (view !== null) {
    out.view = null;
    if (view === 'time') Object.assign(out, { as: 'time', by: 'produced' });
    if (view === 'rank') out.as = 'table';
    if (view === 'compare') Object.assign(out, { as: 'table', cmp: '1d' });
  }
  const rep = q.get('rep');
  if (rep !== null) {
    out.rep = null;
    const lu = luParam(partitionOf(rep) ?? (rep && !rep.includes('/') ? { kind: 'topic', name: rep } : null));
    if (lu) out.lu = lu;
  }
  // A link frames a partition with `focus`; one that does not read as a partition chooses nothing.
  const focus = q.get('focus');
  if (focus !== null) {
    out.focus = null;
    const lu = luParam(partitionOf(focus));
    if (lu) out.lu = lu;
  }
  // `focus` without `tab` leads here: the tab is written so that the address still does once it is gone.
  return Object.keys(out).length ? { ...out, tab: 'replicas' } : null;
}
