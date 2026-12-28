// The lines of the two columns of the Flow screen (axes Family and Topic), the ribbons between them and what is folded. Pure: no
// Svelte, no DOM. The states and the counts are those served. Ages are in seconds, rates in messages per second.
import type { Flow, FlowLink, FlowNode } from '../../lib/api/flow';
import { weightOf } from '../../lib/weight.ts';
import type { Lu } from './address.ts';

export type Tone = 'ok' | 'warn' | 'bad' | 'stopped';
/** `rate_partial`: a sum that lacks a rate, so a floor. */
type Node = FlowNode & { rate_partial?: boolean };

export const REST_TOPICS = 'rest:topics';
export const UNREAD_TOPICS = 'rest:unread';
export const REST_GROUPS = 'rest:groups';

export interface TopicLine {
  id: string;
  /** `rest`: the other topics or families; `unread`: the topics nobody reads. Both are folds, without a name. */
  kind: 'topic' | 'family' | 'rest' | 'unread';
  name: string;
  /** The node served, for a line that is not a fold. */
  node?: FlowNode;
  count: number;
  rate: number;
  partial: boolean;
  /** `rate` in bytes/s, an estimate; absent when not known. `bytesFloor`: some of it is missing. */
  bytes?: number;
  bytesFloor?: boolean;
  /** Producers counted; null when one was not. */
  makers: number | null;
  pairs: number;
  late: number;
  bad: number;
  noReader: number;
}

export interface GroupLine {
  id: string;
  kind: 'group' | 'group_family' | 'rest';
  name: string;
  node?: FlowNode;
  count: number;
  rate: number;
  partial: boolean;
  /** As those of a `TopicLine`. */
  bytes?: number;
  bytesFloor?: boolean;
  /** The rate of a consumer group is not measured (share group): the line says so, not 0. */
  unknown?: boolean;
  pairs: number;
  late: number;
  bad: number;
  /** Consumer groups of the line that are late, and that are known to be stopped. */
  lateGroups: number;
  stoppedGroups: number;
  tone: Tone | null;
  /** Some reading of the line is not judged, or not known to be: it is not said up to date. */
  unjudged: boolean;
  /** Of its oldest message not read; null when not known. */
  age: number | null;
}

export interface LinkLine {
  source: string;
  target: string;
  rate: number;
  /** As those of a `TopicLine`. */
  bytes?: number;
  bytesFloor?: boolean;
  approx: boolean;
  lag: number;
  pairs: number;
  /** The readings of the ribbon by colour. */
  parts: { bad: number; warn: number; ok: number };
  age: number | null;
  stopped: boolean;
  never: boolean;
  /** The catch-up of the longest reading, ms; none when not known. */
  eta: number | null;
  copies?: FlowLink['copies'];
}

export interface FlowLines {
  topics: TopicLine[];
  groups: GroupLine[];
  links: LinkLine[];
  /** A family zoomed: its producers are counted for the whole of it. Undefined without one. */
  block?: number | null;
}

/** The lines each column can hold, folds included. */
export interface Room {
  topics: number;
  groups: number;
}

const PREFIX = { family: 'f:', topic: 't:', group: 'g:', group_family: 'gf:', broker: 'b:', rack: 'r:', member: 'm:' } as const;
/** The node of the chosen object: it is never folded, here or by the server (`keep=`). */
export const idOf = (lu: Lu): string => PREFIX[lu.kind] + lu.name;

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const late = (n: FlowNode) => n.trouble > 0;
/** The bytes per second of the nodes of one line, or of the links of one ribbon; a floor as soon as one of them is, or has a rate and no bytes. */
export const bytesOf = (all: Parameters<typeof weightOf>[0]): { bytes?: number; bytesFloor?: boolean } => {
  const w = weightOf(all);
  return w.known ? { bytes: w.sum, bytesFloor: w.short } : {};
};
const ageOf = (n: FlowNode): number | null => {
  const ms = n.behind?.age ?? n.behind?.lo;
  return ms === undefined ? null : ms / 1000;
};
const rank = (n: FlowNode) => (n.state === 'bad' ? 0 : n.state === 'warn' ? 1 : n.stopped ? 2 : 3);
/** The age that ranks a consumer group; the few seconds of a healthy one do not: it goes by its rate, as the topics do, and their ribbons cross less. */
const delayOf = (n: FlowNode) => (rank(n) < 3 ? (ageOf(n) ?? 0) : 0);

/** The first `room` of a sorted list, the chosen one among them in place of the last when it is beyond. */
function keepFirst(sorted: Node[], room: number, chosen: string | null): Node[] {
  const kept = sorted.slice(0, Math.max(0, room));
  const want = sorted.find((n) => n.id === chosen);
  if (want && kept.length && !kept.includes(want)) kept[kept.length - 1] = want;
  return kept;
}

function groupColumn(flow: Flow, room: number, chosen: string | null): GroupLine[] {
  const nodes = (flow.groups ?? []) as Node[];
  const single = nodes
    .filter((n) => n.kind !== 'others')
    .sort((a, b) => rank(a) - rank(b) || delayOf(b) - delayOf(a) || b.rate - a.rate || a.name.localeCompare(b.name));
  const served = nodes.filter((n) => n.kind === 'others');
  const unjudged = new Set((flow.links ?? []).filter((l) => l.kind === 'read' && l.pairs === 0).map((l) => l.target));
  // A fold of the server or of a family says neither what it has stopped nor what is not judged in it.
  const blind = !!(flow.stopped_groups || flow.reads?.unjudged);
  const fits = !served.length && single.length <= room;
  const kept = fits ? single : keepFirst(single, room - 1, chosen);
  const line = (n: Node): GroupLine => ({
    id: n.id,
    kind: n.kind as 'group' | 'group_family',
    name: n.name,
    node: n,
    count: n.count,
    rate: n.rate,
    partial: !!n.rate_partial,
    ...bytesOf([n]),
    unknown: !!n.rate_unknown,
    pairs: n.pairs,
    late: n.trouble,
    bad: n.bad ?? 0,
    lateGroups: n.kind === 'group' ? Number(late(n)) : Math.min(n.trouble, n.count),
    stoppedGroups: n.stopped ? 1 : 0,
    tone: n.stopped ? 'stopped' : (n.state ?? null),
    age: ageOf(n),
    unjudged: n.kind === 'group' ? !n.stopped && (n.pairs === 0 || unjudged.has(n.id)) : blind || n.pairs === 0,
  });
  const out = kept.map(line);
  const folded = [...single.filter((n) => !kept.includes(n)), ...served];
  const rest = folded.map((n) => ({ ...line(n), kind: n.kind }));
  if (!rest.length) return out;
  const ages = rest.map((r) => r.age).filter((a) => a !== null);
  out.push({
    id: REST_GROUPS,
    kind: 'rest',
    name: '',
    count: sum(rest, (r) => r.count),
    rate: sum(rest, (r) => r.rate),
    partial: rest.some((r) => r.partial),
    ...bytesOf(folded),
    unknown: rest.every((r) => r.unknown),
    pairs: sum(rest, (r) => r.pairs),
    late: sum(rest, (r) => r.late),
    bad: sum(rest, (r) => r.bad),
    lateGroups: sum(rest, (r) => r.lateGroups),
    stoppedGroups: sum(rest, (r) => r.stoppedGroups),
    tone: rest.some((r) => r.bad) ? 'bad' : rest.some((r) => r.late) ? 'warn' : rest.some((r) => r.unjudged || r.stoppedGroups) ? null : 'ok',
    unjudged: rest.some((r) => r.unjudged),
    age: ages.length ? Math.max(...ages) : null,
  });
  return out;
}

/** The topics or families, and for each node the line that holds it. */
function topicColumn(flow: Flow, room: number, chosen: string | null, searched: boolean): { lines: TopicLine[]; at: Map<string, string> } {
  const nodes = (flow.topics ?? []) as Node[];
  const producers = new Map((flow.producers ?? []).map((p) => [p.id, p.uncounted ? null : p.count]));
  const makersOf = (n: Node) => producers.get(`p:${n.id}`) ?? null;
  const oldest = new Map<string, number>();
  for (const l of flow.links ?? []) {
    if (l.kind === 'read' && l.trouble > 0) oldest.set(l.source, Math.max(oldest.get(l.source) ?? 0, l.delay ?? 0));
  }
  const alone = (n: Node) => n.readers === 0 && (n.no_reader ?? 0) > 0;
  const order = (a: Node, b: Node) =>
    Number(late(b)) - Number(late(a)) || (oldest.get(b.id) ?? 0) - (oldest.get(a.id) ?? 0) || Number(alone(a)) - Number(alone(b)) || b.rate - a.rate || a.name.localeCompare(b.name);
  const single = nodes.filter((n) => n.kind !== 'others').sort(order);
  const served = nodes.filter((n) => n.kind === 'others');
  const byTopic = flow.level !== 'families';
  // Topic by topic in a crowd, only what is late keeps a line of its own; what a search asks for is not folded away.
  const crowd = byTopic && flow.groups_by === 'family' && !searched;

  let kept = single;
  if (crowd || served.length || single.length > room) {
    const wanted = crowd ? single.filter((n) => late(n) || n.id === chosen) : single;
    kept = keepFirst(wanted, room - (byTopic ? 2 : 1), chosen).sort(order);
  }
  const lines: TopicLine[] = kept.map((n) => ({
    id: n.id,
    kind: n.kind as 'topic' | 'family',
    name: n.name,
    node: n,
    count: n.count,
    rate: n.rate,
    partial: !!n.rate_partial,
    ...bytesOf([n]),
    makers: makersOf(n),
    pairs: n.pairs,
    late: n.trouble,
    bad: n.bad ?? 0,
    noReader: n.no_reader ?? 0,
  }));
  const at = new Map(lines.map((l) => [l.id, l.id]));
  const rest = [...single.filter((n) => !at.has(n.id)), ...served];
  if (!rest.length) return { lines, at };

  const makers = rest.map(makersOf);
  const unread = byTopic ? sum(rest, (n) => n.no_reader ?? 0) : 0;
  const unreadRate = byTopic ? sum(rest, (n) => n.no_reader_rate ?? 0) : 0;
  const count = sum(rest, (n) => n.count) - unread;
  const base = { name: '', partial: rest.some((n) => n.rate_partial) };
  if (count > 0) {
    lines.push({
      ...base,
      id: REST_TOPICS,
      kind: 'rest',
      count,
      rate: Math.max(0, sum(rest, (n) => n.rate) - unreadRate),
      // What the topics nobody reads receive is told apart, in messages only: no bytes for what is left.
      ...(unreadRate ? {} : bytesOf(rest)),
      makers: makers.includes(null) ? null : sum(makers, (m) => m!),
      pairs: sum(rest, (n) => n.pairs),
      late: sum(rest, (n) => n.trouble),
      bad: sum(rest, (n) => n.bad ?? 0),
      noReader: byTopic ? 0 : sum(rest, (n) => n.no_reader ?? 0),
    });
    for (const n of rest) at.set(n.id, REST_TOPICS);
  }
  if (unread > 0) lines.push({ ...base, id: UNREAD_TOPICS, kind: 'unread', count: unread, rate: unreadRate, makers: null, pairs: 0, late: 0, bad: 0, noReader: unread });
  return { lines, at };
}

function ribbons(links: FlowLink[], sources: Map<string, string>, groups: GroupLine[]): LinkLine[] {
  const targets = new Map(groups.map((g) => [g.id, g]));
  const rest = targets.get(REST_GROUPS);
  const out = new Map<string, LinkLine>();
  const held = new Map<string, FlowLink[]>();
  for (const l of links) {
    const source = sources.get(l.source);
    const group = targets.get(l.target) ?? rest;
    if (l.kind !== 'read' || !source || !group) continue;
    const stopped = group.tone === 'stopped';
    // A reading that is abandoned is not judged, so has no delay: the age of its consumer group stands for it.
    const age = l.delay ?? (stopped ? group.age : null);
    const bad = l.bad ?? 0;
    const parts = { bad, warn: l.trouble - bad, ok: l.pairs - l.trouble };
    const key = `${source}|${group.id}`;
    const eta = l.catchup?.state === 'eta' ? (l.catchup.eta_ms ?? null) : null;
    const had = out.get(key);
    held.set(key, [...(held.get(key) ?? []), l]);
    if (!had) {
      out.set(key, { source, target: group.id, rate: l.rate, approx: !!l.approx, lag: l.lag, pairs: l.pairs, parts, age, stopped, never: l.catchup?.state === 'never', eta, copies: l.copies });
      continue;
    }
    had.rate += l.rate;
    had.approx ||= !!l.approx;
    had.lag += l.lag;
    had.pairs += l.pairs;
    had.parts = { bad: had.parts.bad + parts.bad, warn: had.parts.warn + parts.warn, ok: had.parts.ok + parts.ok };
    had.age = age === null ? had.age : Math.max(age, had.age ?? 0);
    had.never ||= l.catchup?.state === 'never';
    had.eta = eta === null ? had.eta : Math.max(eta, had.eta ?? 0);
    const c = l.copies;
    if (c) had.copies = had.copies ? { leader: had.copies.leader + c.leader, rack: had.copies.rack + c.rack, rack_any: had.copies.rack_any + c.rack_any, cross_rack: had.copies.cross_rack + c.cross_rack } : c;
  }
  return [...out].map(([key, l]) => ({ ...l, ...bytesOf(held.get(key)!) }));
}

export function flowLines(flow: Flow, lu: Lu | null, room: Room, searched = false): FlowLines {
  const chosen = lu ? idOf(lu) : null;
  const { lines, at } = topicColumn(flow, room.topics, chosen, searched);
  const groups = groupColumn(flow, room.groups, chosen);
  const scope = flow.scope?.[0];
  const whole = scope && (flow.producers ?? []).find((p) => p.id === `p:${scope.id}`);
  return { topics: lines, groups, links: ribbons(flow.links ?? [], at, groups), ...(scope ? { block: !whole || whole.uncounted ? null : whole.count } : {}) };
}

/** The bar of a consumer group and whether it may be called up to date: what was read before a silence says nothing of now. */
export function groupPaint(tone: Tone | null, crowd: boolean, mute: boolean): { bar: string; fresh: boolean } {
  const bar = crowd || mute || tone === null ? 'var(--disk)' : tone === 'stopped' ? 'url(#gd-stuck)' : tone === 'ok' ? 'var(--series-2)' : `var(--${tone})`;
  return { bar, fresh: !mute };
}
