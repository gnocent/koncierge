// The address of the Flow screen, read and written. The parameter names are those that links of the product write.
// Pure: no Svelte, no DOM. A patch is what router.set takes: null removes the parameter.

export type Axis = 'path' | 'family' | 'topic' | 'broker';
const LU_KINDS = ['family', 'topic', 'group', 'group_family', 'broker', 'rack', 'member'] as const;
export type LuKind = (typeof LU_KINDS)[number];
/** The object chosen (?lu=<kind>:<name>). */
export interface Lu {
  kind: LuKind;
  name: string;
}
/** The one zoom shown: a single name, or a topic read by a group; `broker`: one id, or several separated by commas; `member`: `<consumer group>/<identifier>`. */
export type Zoom = { family?: string; topic?: string; group?: string; group_family?: string; broker?: string; member?: string };
export type Patch = Record<string, string | null>;

export interface FlowAddress {
  axis: Axis;
  table: boolean;
  zoom: Zoom | null;
  lu: Lu | null;
}

/** The names of the zoom from the most precise; a topic with a group goes before them all. */
const PRECISION = ['member', 'group', 'topic', 'group_family', 'family'] as const;

/** The views that place the flow on brokers: the one by broker and the end to end. */
const onBrokers = (q: URLSearchParams) => q.get('view') === 'physical' || q.get('view') === 'path';

function readZoom(q: URLSearchParams): Zoom | null {
  // A broker narrows the view by broker whatever else does.
  const broker = onBrokers(q) ? q.get('broker') : null;
  const rest = q.get('view') === 'path' ? readAllNames(q) : readNames(q);
  return broker ? { ...rest, broker } : rest;
}

/** End to end, the server crosses every name of the address (a family and a consumer group, a topic and a consumer): all of them count, in the order they were posed. */
function readAllNames(q: URLSearchParams): Zoom | null {
  const names = [...new Set(q.keys())].filter((k) => (PRECISION as readonly string[]).includes(k) && q.get(k));
  return names.length ? (Object.fromEntries(names.map((k) => [k, q.get(k)!])) as Zoom) : null;
}

function readNames(q: URLSearchParams): Zoom | null {
  const topic = q.get('topic');
  const group = q.get('group');
  // A consumer is told by its consumer group: the group of the address stays with it.
  const member = q.get('member');
  if (member) return group ? { group, member } : { member };
  if (topic && group) return { topic, group };
  const key = PRECISION.find((k) => q.get(k));
  return key ? { [key]: q.get(key)! } : null;
}

function readLu(raw: string | null): Lu | null {
  const s = raw ?? '';
  const cut = s.indexOf(':');
  const kind = LU_KINDS.find((k) => k === s.slice(0, cut));
  const name = s.slice(cut + 1);
  return cut > 0 && kind && name ? { kind, name } : null;
}

export function readAddress(q: URLSearchParams): FlowAddress {
  const zoom = readZoom(q);
  const axis: Axis = q.get('view') === 'path' ? 'path' : q.get('view') === 'physical' ? 'broker' : zoom || q.get('level') === 'topics' ? 'topic' : 'family';
  // Only the views by broker and end to end draw the racks.
  const lu = readLu(q.get('lu'));
  return { axis, table: q.get('as') === 'table', zoom, lu: lu?.kind === 'rack' && axis !== 'broker' && axis !== 'path' ? null : lu };
}

/** What an address written before this screen needs when it is opened; null when it needs nothing. */
export function opening(q: URLSearchParams): Patch | null {
  if (!q.has('members') && !q.has('lag')) return null;
  const group = q.get('group');
  // The detail of the consumers is now that of the chosen group, which lists its members.
  const lu: Patch = q.get('members') === '1' && group && !readLu(q.get('lu')) ? { lu: `group:${group}` } : {};
  return { members: null, lag: null, ...lu };
}

/** The kinds of objects each axis draws, and each table lists. */
const DRAWN: Record<Axis, LuKind[]> = { path: ['topic', 'group', 'group_family', 'family', 'broker', 'rack', 'member'], family: ['family', 'group', 'group_family'], topic: ['topic', 'group', 'group_family'], broker: ['broker', 'rack', 'family', 'group', 'group_family'] };
const LISTED: Record<Axis, LuKind[]> = { path: ['topic', 'group', 'group_family', 'family'], family: ['family'], topic: ['topic', 'group', 'group_family'], broker: ['broker'] };
const dropped = (lu: Lu | null | undefined, kinds: LuKind[]): Patch => (lu && !kinds.includes(lu.kind) ? { lu: null } : {});

export function chooseAxis(axis: Axis, lu?: Lu | null, table = false): Patch {
  return { ...axisPatch(axis), ...dropped(lu, (table ? LISTED : DRAWN)[axis]) };
}

// The zoom is kept from one axis to the next, except what the next cannot draw: the member only exists end to end.
function axisPatch(axis: Axis): Patch {
  if (axis === 'family') return { level: null, view: null, family: null, topic: null, group: null, group_family: null, broker: null, on: null, member: null };
  if (axis === 'path') return { level: null, view: 'path' };
  return axis === 'topic' ? { level: 'topics', view: null, broker: null, on: null, member: null } : { level: null, view: 'physical', member: null };
}

export const chooseView = (table: boolean, lu?: Lu | null, axis: Axis = 'topic'): Patch => ({ as: table ? 'table' : null, ...dropped(lu, (table ? LISTED : DRAWN)[axis]) });

/** The cross of the token and Escape: the last name posed in the address goes, the others stay. */
export function removeZoom(q: URLSearchParams): Patch {
  const keys = [...q.keys()];
  const key = keys.filter((k) => q.get(k) && (k === 'broker' || PRECISION.some((p) => p === k))).pop();
  if (!key) return {};
  // `level` written after the topic was posed with it (the second click): it goes too, and the topic chosen is then not drawn.
  if (key !== 'topic' || keys[keys.indexOf(key) + 1] !== 'level') return { [key]: null, ...(key === 'broker' ? { on: null } : {}) };
  return { topic: null, level: null, ...(readLu(q.get('lu'))?.kind === 'topic' ? { lu: null } : {}) };
}

/** A click on an object chooses it; Escape, the cross or the empty of the drawing (null) take it off. */
export function chooseLu(lu: Lu | null): Patch {
  const next = lu && `${lu.kind}:${lu.name}`;
  return { lu: next };
}

/** What a second reading, reduced to the chosen object, asks of the server (end to end axis): the names of the zoom and that of the choice, which the server crosses; null when the zoom is already that object. */
export function fineParams(lu: Lu, zoom: Zoom | null, rackBrokers: number[] = []): Record<string, string> | null {
  const one = (k: string, v: string) => ({ [k]: v });
  const ask =
    lu.kind === 'rack' ? (rackBrokers.length ? one('broker', [...rackBrokers].sort((a, b) => a - b).join(',')) : null) : lu.kind === 'broker' ? one('broker', lu.name) : one(lu.kind, lu.name);
  if (!ask) return null;
  const named = Object.fromEntries(Object.entries(zoom ?? {}).filter(([, v]) => v)) as Record<string, string>;
  return Object.entries(ask).every(([k, v]) => named[k] === v) ? null : { ...named, ...ask };
}

/** The axes that have a table of their own: the end to end one is told by the table of the topics until it has its own. */
export type ListAxis = Exclude<Axis, 'path'>;
