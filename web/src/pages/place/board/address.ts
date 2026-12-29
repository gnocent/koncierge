// The address of the three screens of the physical view and their state: the one place that also reads the old
// parameters (`layer`, `map`, `measure`, `b`), so that a link kept by someone still opens what it showed.

export type BoardScreen = 'map' | 'rack' | 'machine';

/** What is looked at; `flow` (the rate) and `exchanges` (map only) included. `flow` is not written. */
export const AXES = ['flow', 'disk', 'leaders', 'load', 'replication', 'write', 'exchanges'] as const;
export type BoardAxis = (typeof AXES)[number];
export type BoardView = 'drawing' | 'time' | 'table';
/** The object shown on the right. */
export type Read = { kind: 'broker' | 'machine' | 'rack' | 'topic'; name: string };

export interface BoardAddress {
  by: BoardAxis;
  as: BoardView;
  lu: Read | null;
  unit: 'bytes' | 'msgs';
  q: string;
  /** Every topic touched, on the right of a rack or of a machine. */
  all: boolean;
}

const OLD_MEASURES: Record<string, BoardAxis> = { replicas: 'leaders', leaders: 'leaders', disk: 'disk', growth: 'disk', cpu: 'load', ram: 'load' };

export function readAddress(query: URLSearchParams, screen: BoardScreen): BoardAddress {
  const map = screen === 'map';
  const old = map ? query.get('map') : null;
  // The axis of the requests is that of the writes now: its old addresses lead to it.
  const axis = (name: string | null | undefined) => AXES.find((a) => a === (name === 'requests' ? 'write' : name) && (map || a !== 'exchanges'));
  const by =
    axis(query.get('by')) ??
    (old === 'flow' ? 'exchanges' : old === 'evolution' && query.get('measure') ? OLD_MEASURES[query.get('measure')!] : axis(query.get('layer'))) ??
    'flow';
  const asked = map ? query.get('as') : null;
  const as = asked === 'time' || asked === 'table' ? asked : old === 'evolution' ? 'time' : old === 'table' ? 'table' : 'drawing';
  return {
    by,
    as,
    lu: readObject(query.get('lu'), screen) ?? readObject(query.get('b') && `broker:${query.get('b')}`, screen),
    unit: query.get('unit') === 'msgs' ? 'msgs' : 'bytes',
    q: query.get('q') ?? '',
    all: query.get('all') === 'topics',
  };
}

function readObject(text: string | null, screen: BoardScreen): Read | null {
  const [, kind, name] = /^(broker|machine|rack|topic):(.+)$/.exec(text ?? '') ?? [];
  if (!kind || (kind === 'broker' && !/^\d+$/.test(name)) || (kind === 'topic' && screen !== 'rack')) return null;
  return { kind: kind as Read['kind'], name };
}

/** The patch of `router.set` for a state: what is by default leaves the address, and so do the old parameters. */
export function addressPatch(a: BoardAddress): Record<string, string | null> {
  return {
    by: a.by === 'flow' ? null : a.by,
    as: a.as === 'drawing' ? null : a.as,
    lu: a.lu ? `${a.lu.kind}:${a.lu.name}` : null,
    unit: a.unit === 'msgs' ? 'msgs' : null,
    q: a.q || null,
    all: a.all ? 'topics' : null,
    layer: null,
    map: null,
    measure: null,
    b: null,
  };
}

/** What Escape takes off a rack or a machine before it leaves them: the thing chosen, else the family opened. Null when neither. */
export const letGo = (q: URLSearchParams): Record<string, null> | null => (q.has('lu') ? { lu: null } : q.has('family') ? { family: null, q: null } : null);
