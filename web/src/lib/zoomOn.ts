// A first click on a thing of a drawing chooses it, a second one shows it alone, when the view can be narrowed to it and stay
// the same view. Decided here for every drawing. Pure: no Svelte.
import { readChoice } from './groupChoice.ts';
import type { GroupModel } from './groupModel.ts';
import { zoomOf } from './groupZoom.ts';

/** What a click does: `target` is the address of the view narrowed to the thing, null when it cannot be; `page` that of its own page,
 *  null when it has none in the menu of the screen (`pageOf`). The view narrows first: the page opens where nothing is left to narrow. */
export function pressOn(clicked: string, chosen: string | null | undefined, target: string | null, page: string | null = null): 'choose' | 'filter' | 'open' | 'none' {
  if (clicked !== chosen) return 'choose';
  if (target !== null) return 'filter';
  return page === null ? 'none' : 'open';
}

/** The query with these names set, the thing `lu` still chosen; null when it is already narrowed so. `drop` goes away. */
export function narrowed(q: URLSearchParams, lu: string, set: Record<string, string>, drop: string[] = []): string | null {
  if (Object.entries(set).every(([k, v]) => q.get(k) === v)) return null;
  const next = new URLSearchParams(q);
  for (const k of drop) next.delete(k);
  next.set('lu', lu);
  for (const [k, v] of Object.entries(set)) next.set(k, v);
  return next.toString();
}

export interface Thing {
  kind: string;
  name: string;
}

/** The brokers as the address of the Flow screen writes them, by their number. */
export const brokerList = (ids: number[]) => [...ids].sort((a, b) => a - b).join(',');

/** The query of the Flow screen narrowed to one thing: a topic or a consumer group keeps the family it was found in, and each
 *  other (the reading of the topic by the group); a rack is
 *  narrowed to its brokers, `ids`. */
export function flowZoom(q: URLSearchParams, t: Thing, ids: number[] = []): string | null {
  const lu = `${t.kind}:${t.name}`;
  // The views by broker and end to end both place the flow on brokers.
  const path = q.get('view') === 'path';
  const placed = path || q.get('view') === 'physical';
  // End to end, the names of the address cross: what is posed adds to what is there. The other views hold one name.
  const others = (own: string) => (path ? [own] : ['family', 'group_family', 'topic', 'group']);
  if (t.kind === 'member') return !path ? null : narrowed(q, lu, { member: t.name }, ['member']);
  if (t.kind === 'family') return narrowed(q, lu, { family: t.name }, others('family'));
  if (t.kind === 'group_family') return narrowed(q, lu, { group_family: t.name }, others('group_family'));
  if (t.kind === 'topic') return narrowed(q, lu, { topic: t.name, ...(placed ? {} : { level: 'topics' }) }, ['topic']);
  if (t.kind === 'group') return narrowed(q, lu, { group: t.name }, ['group']);
  if (!placed) return null;
  // What is set anew goes to the end of the address: it is the first that « back one level » takes off.
  if (t.kind === 'rack') return ids.length ? narrowed(q, lu, { broker: brokerList(ids) }, ['broker']) : null;
  return t.kind === 'broker' ? narrowed(q, lu, { broker: t.name }, ['broker']) : null;
}

/** The parameter of the list of consumer groups that each axis of its drawings filters on. */
const GROUP_PARAMS: Record<string, string> = { family: 'family', host: 'host', subnet: 'net', broker: 'broker', topic: 'topic' };
/** `lu` is `<kind>:<name>`; a consumer group alone and a fold cannot be filtered. */
export function groupsZoom(q: URLSearchParams, lu: string): string | null {
  const cut = lu.indexOf(':');
  const param = GROUP_PARAMS[lu.slice(0, cut)];
  const name = lu.slice(cut + 1);
  // Another broker is no longer the rack or the machine that the link named (`on`).
  return param && name ? narrowed(q, lu, { [param]: name }, ['offset', ...(param === 'broker' ? ['on'] : [])]) : null;
}

/** The last of these filters that the address holds, taken off with the choice; null when it holds none. */
export function widened(q: URLSearchParams, own: string[]): string | null {
  const last = [...q.keys()].filter((k) => own.includes(k)).pop();
  if (!last) return null;
  const next = new URLSearchParams(q);
  next.delete(last);
  next.delete('lu');
  if (last === 'broker') next.delete('on');
  return next.toString();
}

/** The last filter of the list of consumer groups, taken off. */
export const groupsUndo = (q: URLSearchParams): string | null => widened(q, [...Object.values(GROUP_PARAMS), 'team', 'coordinator']);

const PLACES: Record<string, string> = { rack: 'rack', machine: 'm', broker: 'b' };
/** The path of the physical view of a rack or a machine, or of the page of a broker, unless it is the one in view. */
export function placePath(here: Thing | null, t: Thing): string | null {
  const at = PLACES[t.kind];
  return !at || (here?.kind === t.kind && here.name === t.name) ? null : `/${at}/${encodeURIComponent(t.name)}`;
}

/** Whether a click fell on the empty of a drawing: it closes the detail. The magnifying glass is never the empty, nor what shows the hand. */
export const inVoid = (e: Event) => {
  const on = e.target as Element;
  return !on.closest('[role="button"], a, button, input, select, label, .ribbon, .loupe') && getComputedStyle(on).cursor !== 'pointer';
};

/** Whether an Escape is for the drawing: not typed in a field, not taken by a dialog or a menu. */
export const escapes = (e: KeyboardEvent) => e.key === 'Escape' && !e.defaultPrevented && !(e.target as Element).closest?.('input, textarea, select, dialog, [role="dialog"], [role="menu"], [popover]');

/** The Partitions tab of a topic narrows to a broker: the partitions it holds a copy of. */
export const topicPartsZoom = (q: URLSearchParams, lu: string): string | null => (lu.startsWith('broker:') ? narrowed(q, lu, { broker: lu.slice(7) }) : null);
export const topicPartsUndo = (q: URLSearchParams): string | null => widened(q, ['broker']);

/** The Consumers tab of a topic narrows to a consumer group; the field and the filters of the crowd go. */
export const topicReadersZoom = (q: URLSearchParams, lu: string): string | null => (lu.startsWith('group:') ? narrowed(q, lu, { group: lu.slice(6) }, ['q', 'only']) : null);
export const topicReadersUndo = (q: URLSearchParams): string | null => widened(q, ['group']);

/** The replicas of a broker: a family or a topic alone, by its exact name; a partition or another broker cannot be. */
export function replicasZoom(q: URLSearchParams, lu: string): string | null {
  const cut = lu.indexOf(':');
  const kind = lu.slice(0, cut), name = lu.slice(cut + 1);
  return (kind === 'family' || kind === 'topic') && name ? narrowed(q, lu, { [kind]: name }) : null;
}

export const replicasUndo = (q: URLSearchParams): string | null => widened(q, ['family', 'topic']);

/** The ACLs narrowed to what `open` chooses, `p:<principal>` or `r:<type>:<pattern>:<name>`; only they can be. */
export function securityZoom(q: URLSearchParams, open: string): string | null {
  if ((q.get('tab') ?? 'acls') !== 'acls') return null;
  const [kind, type, , ...name] = open.split(':');
  // Equalities, not the text filters: `User:app` must not bring `User:app-2`, nor `orders` bring `orders-eu`.
  const set: Record<string, string> = kind === 'p' ? { account: open.slice(2) } : kind === 'r' && name.length ? { type, exact: open.split(':').slice(2).join(':') } : {};
  if (!Object.keys(set).length || Object.entries(set).every(([k, v]) => q.get(k) === v)) return null;
  const next = new URLSearchParams(q);
  next.delete('offset');
  next.set('open', open);
  for (const [k, v] of Object.entries(set)) next.set(k, v);
  return next.toString();
}

/** A view whose choice is not `lu` (an event, an alert, a gesture): the filter is set, the choice stays. Null when already narrowed so. */
function filtered(q: URLSearchParams, set: Record<string, string>): string | null {
  if (Object.entries(set).every(([k, v]) => q.get(k) === v)) return null;
  const next = new URLSearchParams(q);
  for (const [k, v] of Object.entries(set)) next.set(k, v);
  return next.toString();
}

/** The last of these narrowings, taken off with the choice: a type and a name go together. */
export function securityUndo(q: URLSearchParams): string | null {
  const last = [...q.keys()].filter((k) => ['account', 'exact', 'principal', 'type', 'name'].includes(k)).pop();
  if (!last) return null;
  const next = new URLSearchParams(q);
  for (const k of last === 'principal' || last === 'account' ? [last] : last === 'exact' ? ['type', 'exact'] : ['type', 'name', 'match']) next.delete(k);
  next.delete('open');
  return next.toString();
}

/** A tab of a consumer group narrowed to a topic, a family, a machine or a member (`q=`); null for a partition and for what is alone already. `model`: what is drawn, null when the view cannot be narrowed. */
export function consumerGroupZoom(q: URLSearchParams, lu: string, model: GroupModel | null): string | null {
  const chosen = model && readChoice(lu, model);
  const alone = chosen ? zoomOf(chosen, model!) : null;
  return alone === null ? null : narrowed(q, lu, { q: alone });
}
export const consumerGroupUndo = (q: URLSearchParams): string | null => widened(q, ['q']);

/** A receiving broker of a crowd of Reassignments, shown alone: `openable` are those that the drawing in view can show so. */
export function movesZoom(q: URLSearchParams, lu: string, openable: number[]): string | null {
  const id = /^broker:(\d+)$/.exec(lu)?.[1];
  return id && openable.includes(Number(id)) ? narrowed(q, lu, { broker: id }) : null;
}

/** The topics narrow to a family: a list of one topic says nothing more, and the table draws no family. */
export function topicsZoom(q: URLSearchParams, lu: string): string | null {
  return lu.startsWith('family:') && q.get('as') !== 'table' ? narrowed(q, lu, { family: lu.slice(7) }, ['offset']) : null;
}
export const topicsUndo = (q: URLSearchParams): string | null => widened(q, ['family']);

/** The bands of a team are the drawing of the teams: neither its table nor the objects open one. */
export function teamsZoom(q: URLSearchParams, lu: string): string | null {
  return lu.startsWith('team:') && q.get('by') !== 'object' && q.get('as') !== 'table' ? narrowed(q, lu, { team: lu.slice(5) }) : null;
}
/** By object, and in the form that gives a team, `team=` is something else: it is not taken off. */
export const teamsUndo = (q: URLSearchParams): string | null => (q.get('by') === 'object' || q.get('as') === 'table' || q.has('give') ? null : widened(q, ['team']));

/** These filters as the address holds them, for a link that must keep the list it was counted on. */
export const heldFilters = (q: URLSearchParams, names: readonly string[]): Record<string, string> =>
  Object.fromEntries(names.flatMap((n) => (q.get(n) ? [[n, q.get(n)!]] : [])));

/** The notes narrow to a shelf: `about:<code>` or `kw:<keyword>`, the parameter of the address of the same name. */
export function notesZoom(q: URLSearchParams, lu: string): string | null {
  const [, param, code] = /^(about|kw):(.+)$/.exec(lu) ?? [];
  return param ? narrowed(q, lu, { [param]: code }) : null;
}
export const notesUndo = (q: URLSearchParams): string | null => widened(q, ['about', 'kw']);

/** These parameters taken off; null when the address holds none of the first ones. */
function lifted(q: URLSearchParams, own: string[], with_: string[] = []): string | null {
  const last = [...q.keys()].filter((k) => own.includes(k) && q.get(k)).pop();
  if (!last) return null;
  const next = new URLSearchParams(q);
  for (const k of [last, ...with_]) next.delete(k);
  return next.toString();
}

/** The events of one object, exactly: the screen reads `subject` and its kind `of` together. */
export const eventsZoom = (q: URLSearchParams, t: Thing): string | null => (q.get('subject') === t.name ? null : filtered(q, { subject: t.name, of: t.kind }));
export const eventsUndo = (q: URLSearchParams): string | null => lifted(q, ['subject'], ['of']);

/** The alerts of one object, going on or past; `on`: `<kind>:<name>` as the address writes it. */
export const alertsZoom = (q: URLSearchParams, on: string): string | null => filtered(q, { on });
export const alertsUndo = (q: URLSearchParams): string | null => lifted(q, ['on']);

/** The Journal and the Audit, narrowed to an object or to an account. */
// Narrowed to one account, the view would turn by object of itself: it stays by account.
export const journalZoom = (q: URLSearchParams, by: 'object' | 'actor', name: string): string | null => filtered(q, by === 'actor' ? { actor: name, by } : { object: name });
export const journalUndo = (q: URLSearchParams): string | null => lifted(q, ['object', 'actor']);

/** The Activity of a broker, a machine or a rack: a family is opened on its topics, the choice and the search left behind. */
export function activityZoom(q: URLSearchParams, lu: string): string | null {
  const family = lu.startsWith('family:') ? lu.slice(7) : '';
  if (!family || q.get('family') === family) return null;
  const next = new URLSearchParams(q);
  next.delete('lu');
  next.delete('q');
  next.set('family', family);
  return next.toString();
}
/** The family closed, with the search made within it. */
export function activityUndo(q: URLSearchParams): string | null {
  return q.has('family') ? widened(new URLSearchParams([...q].filter(([k]) => k !== 'q')), ['family']) : null;
}
