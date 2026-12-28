// The geometry of the axis Bout en bout: producers, topics, brokers in their rack, consumers, consumer groups, one unit for one pixel. Pure.
// The chains come from `flow.paths` (physical view): the ribbons are drawn from them, nothing is computed twice.
import type { Flow, FlowNode, FlowPath } from '../../lib/api/flow';
import { addWeights, weightOf, type Weight } from '../../lib/weight.ts';
import type { Lu } from './address';

/** What is chosen: an object of the address, or a consumer by its full id `<consumer group>/<id>`. */
export type Pick = Lu | { kind: 'member'; name: string };

const SERIES = ['--series-1', '--series-3', '--series-4', '--series-2', '--series-7', '--series-6', '--series-8', '--series-5'];
export const REST_COLOR = '--rack-n';
/** Above this many consumers, a consumer group is one block with their number. */
export const FOLD_MEMBERS = 12;
/** The least height of a broker (13 px) when brokers are many; racks stand whole when they do not fit. */
export const BROKER_MIN = 13;
/** The heads of the columns, and the field of the filter between two of them. */
const TOP = 40;
const BOT = 8;
const CELL = 6;
/** Under this width the drawing scrolls sideways: a window of 1280 px shows it whole, its scroll bars included. */
export const LEAST_WIDTH = 940;

export interface PTopic {
  id: string;
  name: string;
  kind: FlowNode['kind'];
  /** Topics behind the node (the folded rest counts them). */
  count: number;
  /** CSS custom property of its colour. */
  color: string;
  written: number;
  read: number;
  /** What is written, in bytes. */
  weight: Weight;
  /** A part of the rate is not measured: the figure is a floor. */
  partial: boolean;
  /** Nobody reads any of its topics (the server's `no_reader` counts them all). */
  unread: boolean;
  /** How many of its topics nobody reads, and what they receive (msg/s); a family read in part sends only that share to the frame. */
  noReader: number;
  noReaderRate: number;
  /** Share of its written rate that goes to the frame of the topics nobody reads. */
  lostShare: number;
  producers: { count: number | null; writers: string[]; writerCount: number; /** Id of the one producers node that serves several topics of the answer (a family alone). */ shared?: string };
}
export interface PPlace {
  id: string;
  rack: string;
  /** 0 for a rack. */
  n: number;
  rate: number;
  read: number;
  /** Both in bytes. */
  weight: Weight;
  readWeight: Weight;
  down: boolean;
  partial: boolean;
}
export interface PGroup {
  id: string;
  name: string;
  kind: FlowNode['kind'];
  /** `unknown`: the server gave no state, the consumer group is not measured. */
  state: 'ok' | 'warn' | 'bad' | 'unknown';
  stopped: boolean;
  partial: boolean;
  /** An even share or a share group: the rate is not a count. */
  approx: boolean;
  /** Groups behind the node (the folded rest counts them). */
  count: number;
  read: number;
  weight: Weight;
  lag: number;
  /** Seconds the oldest unread message has waited, or the delay of the state; null when unknown. */
  late: number | null;
  members: string[];
  memberCount: number;
}
export interface PMember {
  id: string;
  name: string;
  group: string;
  host?: string;
  read: number;
  weight: Weight;
  /** Its own, which may not be that of its consumer group; `idle`: it holds no partition of the flow. */
  state: 'ok' | 'warn' | 'bad' | 'idle' | 'unknown';
}
interface Chain {
  t: string;
  p: string;
  m?: string;
  g: string;
  r: number;
  /** The part of `r` that is an estimate (an even share, a share group), not a measure. */
  ra: number;
  weight: Weight;
  lag: number;
  /** The partitions of the topic it reads, when the server numbers them (few enough of them, one topic a node). */
  parts: number[];
}
interface Write {
  t: string;
  p: string;
  r: number;
  weight: Weight;
  parts: number[];
}
export interface PathModel {
  topics: PTopic[];
  places: PPlace[];
  racks: string[];
  /** The places of the chains are brokers (the flow is asked with `broker`), not racks. */
  atBrokers: boolean;
  groups: PGroup[];
  members: Map<string, PMember>;
  writes: Write[];
  chains: Chain[];
  /** Some rate is an even share, not a measure. */
  even: boolean;
  approx: boolean;
  written: number;
  read: number;
  writtenWeight: Weight;
  readWeight: Weight;
  /** What is read of it that is an estimate: `read` is a floor of the measured when some of it is, an estimate when all of it is. */
  readEstimated: number;
}

const sum = <T>(a: T[], f: (x: T) => number) => a.reduce((s, x) => s + f(x), 0);
const NONE: Weight = { sum: 0, known: false, short: false };
/** 3, 14 and 21: the numbers of the partitions, once each, in order. */
export const numbers = (parts: readonly number[]): string => [...new Set(parts)].sort((a, b) => a - b).join(' ');
export const TAG_H = 16;
/** A figure of 12 px, and the sides of its label. */
const tagWidth = (said: string) => Math.ceil(said.length * 6.8 + 9);
/** The first `k` of the numbers and how many more there are: « 3 14 +5 ». */
const cutTo = (all: readonly string[], k: number): string => (k >= all.length ? all.join(' ') : `${all.slice(0, k).join(' ')} +${all.length - k}`);
/** The labels of one line, the widest cut first until they hold side by side in `room`; null when a number each does not. */
function fitted(lists: string[][], room: number): string[] | null {
  const kept = lists.map((l) => l.length);
  const said = () => lists.map((l, i) => cutTo(l, kept[i]));
  const wide = (l: string[]) => l.reduce((a, s) => a + tagWidth(s) + 2, -2);
  for (;;) {
    const now = said();
    if (wide(now) <= room) return now;
    const cuttable = now.map((s, i) => (kept[i] > 1 ? tagWidth(s) : 0));
    const most = cuttable.indexOf(Math.max(...cuttable));
    if (!cuttable[most]) return null;
    kept[most]--;
  }
}
const placeOf = (id: string) => (id.startsWith('b:') ? id : id.startsWith('r:') ? id : `r:${id}`);

/** The writes (topic to place) and the readings (chains) of a flow, and the boxes they run through. */
/** The colours of the topics of a flow, to give back to `pathModel`: a topic keeps its colour once it is alone. */
export const coloursOf = (flow: Flow, before?: ReadonlyMap<string, string>): Map<string, string> => new Map(pathModel(flow, before).topics.map((q) => [q.id, q.color]));

/** What the drawing holds, for an answer that is drawn into it: each node of the answer goes to the same node, else to its family, else to the rest. */
export interface Into {
  topics: ReadonlySet<string>;
  groups: ReadonlySet<string>;
  otherTopics?: string;
  otherGroups?: string;
}

/** One consumer group, one consumer: as late as the latest of what it reads. The server's `state` tells a share of the readings, which is right
 *  for a family of consumer groups: here it would give amber to a delay of two hours beside a red one of fifty minutes. */
const stateOf = (n: FlowNode): FlowNode['state'] => (n.kind === 'group_family' || !n.trouble ? n.state : n.bad ? 'bad' : 'warn');

export function pathModel(flow: Flow, palette?: ReadonlyMap<string, string>, into?: Into): PathModel {
  const load = flow.broker_load ?? [];
  const places: PPlace[] = load.map((b) => ({
    id: `b:${b.id}`,
    rack: b.rack,
    n: b.id,
    rate: b.rate,
    read: b.read,
    weight: weightOf([b]),
    readWeight: weightOf([{ rate: b.read, bytes_rate: b.read_bytes_rate, bytes_partial: b.read_bytes_partial }]),
    down: b.down,
    partial: !!b.rate_partial,
  }));
  const racks = [...new Set([...load.map((b) => b.rack), ...(flow.brokers ?? []).filter((n) => n.id.startsWith('r:')).map((n) => n.id.slice(2))])].sort();
  const nodes = flow.topics ?? [];
  const others = nodes.find((n) => n.kind === 'others');
  const topicIds = new Set(nodes.map((n) => n.id));
  const drawnT = into?.topics ?? topicIds;
  const familyOf = new Map(nodes.filter((n) => n.family).map((n) => [n.id, n.family!]));
  // A folded node of the second reading that holds topics of one family goes to that family first, then to the node « others » of the drawing, even when both have the same id.
  const foldedFamily = new Map(nodes.filter((n) => n.kind === 'others' && n.family).map((n) => [n.id, n.family!]));
  const toTopic = (id: string) => (foldedFamily.has(id) && drawnT.has(`f:${foldedFamily.get(id)}`) ? `f:${foldedFamily.get(id)}` : drawnT.has(id) ? id : familyOf.has(id) && drawnT.has(`f:${familyOf.get(id)}`) ? `f:${familyOf.get(id)}` : (into ? into.otherTopics : others?.id) ?? null);
  const paths: FlowPath[] = flow.paths ?? [];
  const atBrokers = paths.some((p) => p.place.startsWith('b:'));
  const groupNodes = flow.groups ?? [];
  const groupIds = new Set(groupNodes.map((g) => g.id));
  const drawnG = into?.groups ?? groupIds;
  const gFamilyOf = new Map(groupNodes.filter((g) => g.family).map((g) => [g.id, g.family!]));
  const gOthers = into ? into.otherGroups : groupNodes.find((g) => g.kind === 'others')?.id;
  const gFoldedFamily = new Map(groupNodes.filter((g) => g.kind === 'others' && g.family).map((g) => [g.id, g.family!]));
  const toGroup = (id: string) => (gFoldedFamily.has(id) && drawnG.has(`gf:${gFoldedFamily.get(id)}`) ? `gf:${gFoldedFamily.get(id)}` : drawnG.has(id) ? id : gFamilyOf.has(id) && drawnG.has(`gf:${gFamilyOf.get(id)}`) ? `gf:${gFamilyOf.get(id)}` : (gOthers ?? null));

  const writes = new Map<string, Write>();
  for (const l of flow.links ?? []) {
    if (l.kind !== 'leader') continue;
    const t = toTopic(l.source);
    if (!t || !(l.target.startsWith('b:') || l.target.startsWith('r:'))) continue;
    const k = `${t}|${l.target}`;
    const w = writes.get(k) ?? writes.set(k, { t, p: l.target, r: 0, weight: NONE, parts: [] }).get(k)!;
    w.r += l.rate;
    w.weight = addWeights([w.weight, weightOf([l])]);
    // Gathered in a family, the partitions of several topics have the same numbers: none is said.
    if (t === l.source) w.parts.push(...(l.partitions ?? []));
  }
  const chains = new Map<string, Chain>();
  for (const p of paths) {
    const t = toTopic(p.topic);
    const g = toGroup(p.group);
    if (!t || !g) continue;
    const place = placeOf(p.place);
    const k = `${t}|${place}|${p.member ?? ''}|${g}`;
    const c = chains.get(k) ?? chains.set(k, { t, p: place, m: p.member, g, r: 0, ra: 0, weight: NONE, lag: 0, parts: [] }).get(k)!;
    c.r += p.rate;
    c.weight = addWeights([c.weight, weightOf([p])]);
    if (t === p.topic) c.parts.push(...(p.partitions ?? []));
    if (p.approx || p.even) c.ra += p.rate;
    c.lag += p.lag;
  }
  const ch = [...chains.values()];
  const wr = [...writes.values()];
  const tW = new Map<string, number>();
  for (const w of wr) tW.set(w.t, (tW.get(w.t) ?? 0) + w.r);
  const tR = new Map<string, number>();
  for (const c of ch) tR.set(c.t, (tR.get(c.t) ?? 0) + c.r);
  const heft = <T extends { weight: Weight }>(l: T[], of: (x: T) => boolean): Weight => addWeights(l.filter(of).map((x) => x.weight));

  const prod = new Map<string, PTopic['producers']>();
  const prodNodes = new Map((flow.producers ?? []).map((n) => [n.id, n]));
  const served = new Map<string, number>();
  for (const l of flow.links ?? []) if (l.kind === 'produced') served.set(l.source, (served.get(l.source) ?? 0) + 1);
  // A family alone: the one link of its producers goes to the node of the family (`scope`), not to its topics; the producers are then those of every topic drawn.
  const scoped = new Set((flow.scope ?? []).map((n) => n.id).filter((id) => !drawnT.has(id)));
  for (const l of flow.links ?? []) {
    if (l.kind !== 'produced') continue;
    const n = prodNodes.get(l.source);
    if (!n) continue;
    const names = [...new Set((n.writers?.items ?? []).map((w) => w.name))];
    const one = (shared: boolean): PTopic['producers'] => ({ count: n.uncounted ? null : n.count, writers: names, writerCount: n.writers?.count ?? 0, shared: shared ? n.id : undefined });
    if (scoped.has(l.target)) {
      for (const q of nodes) if (q.kind !== 'others') prod.set(q.id, one(true));
      continue;
    }
    const t = toTopic(l.target);
    if (t) prod.set(t, one((served.get(l.source) ?? 0) > 1));
  }
  const ordered = [...nodes].sort((a, b) => Number(a.kind === 'others') - Number(b.kind === 'others') || (tW.get(b.id) ?? b.rate) - (tW.get(a.id) ?? a.rate));
  const kept = new Map(ordered.flatMap((n) => { const c = palette?.get(n.id); return c && c !== REST_COLOR ? [[n.id, c] as const] : []; }));
  const free = SERIES.filter((c) => ![...kept.values()].includes(c));
  const topics: PTopic[] = ordered.map((n) => ({
    id: n.id,
    name: n.name,
    kind: n.kind,
    count: n.count,
    color: n.kind === 'others' ? REST_COLOR : (kept.get(n.id) ?? free.shift() ?? REST_COLOR),
    written: tW.get(n.id) ?? (wr.length ? 0 : n.rate),
    read: tR.get(n.id) ?? 0,
    weight: wr.length ? heft(wr, (w) => w.t === n.id) : weightOf([n]),
    partial: !!n.rate_partial,
    unread: !flow.no_reader_unknown && (n.no_reader ?? 0) > 0 && (n.kind === 'topic' || n.no_reader! >= n.count),
    noReader: flow.no_reader_unknown ? 0 : (n.no_reader ?? 0),
    noReaderRate: flow.no_reader_unknown ? 0 : (n.no_reader_rate ?? 0),
    lostShare: 0,
    producers: prod.get(n.id) ?? { count: null, writers: [], writerCount: 0 },
  }));

  // The share nobody reads is the server's own (`no_reader_rate` over the whole rate of the node), never taken of what is written to the brokers asked: a frame of the same share stays right when the drawing is reduced to some brokers.
  const nodeRate = new Map(nodes.map((n) => [n.id, n.rate]));
  for (const q of topics) q.lostShare = !q.noReader ? 0 : q.kind === 'topic' ? 1 : (nodeRate.get(q.id) ?? 0) > 0 ? Math.min(1, q.noReaderRate / nodeRate.get(q.id)!) : 0;

  const members = new Map<string, PMember>();
  const nameOf = new Map((flow.members ?? []).map((m) => [m.id, m]));
  const gRead = new Map<string, number>();
  const mRead = new Map<string, number>();
  const lag = new Map<string, number>();
  for (const c of ch) {
    gRead.set(c.g, (gRead.get(c.g) ?? 0) + c.r);
    lag.set(c.g, (lag.get(c.g) ?? 0) + c.lag);
    if (c.m) mRead.set(c.m, (mRead.get(c.m) ?? 0) + c.r);
  }
  const approxG = new Set(paths.filter((p) => p.approx || p.even).map((p) => toGroup(p.group)));
  const groups: PGroup[] = groupNodes.map((g) => ({
    id: g.id,
    name: g.name,
    kind: g.kind,
    state: stateOf(g) ?? 'unknown',
    stopped: !!g.stopped,
    partial: !!g.rate_partial,
    approx: !!g.share || approxG.has(g.id),
    count: g.count,
    read: gRead.get(g.id) ?? 0,
    weight: heft(ch, (c) => c.g === g.id),
    // The unread of a node is the sum of its chains once it has some (the same value without a reduction); reduced to brokers, the node's own total would not be that of the chains drawn.
    lag: lag.has(g.id) ? lag.get(g.id)! : (g.lag ?? 0),
    late: g.behind?.age !== undefined ? g.behind.age / 1000 : (g.delay ?? null),
    members: [],
    memberCount: g.members ?? 0,
  }));
  const byId = new Map(groups.map((g) => [g.id, g]));
  const ownerOf = (m: FlowNode) => groups.find((g) => g.id === m.group || g.id === `g:${m.group}` || g.name === m.group)?.id;
  const addMember = (id: string, group: string | undefined) => {
    const g = group ? byId.get(group) : undefined;
    if (!g || members.has(id)) return;
    const n = nameOf.get(id);
    members.set(id, { id, name: n?.name ?? id, group: g.id, host: n?.host, read: mRead.get(id) ?? 0, weight: heft(ch, (c) => c.m === id), state: mRead.has(id) ? (n && stateOf(n)) || (g.state === 'unknown' ? 'unknown' : 'ok') : 'idle' });
    g.members.push(id);
  };
  for (const c of ch) if (c.m) addMember(c.m, c.g);
  for (const m of flow.members ?? []) if (m.count !== 0) addMember(m.id, ownerOf(m));
  for (const g of groups) {
    g.members.sort((a, b) => members.get(b)!.read - members.get(a)!.read);
    g.memberCount = Math.max(g.memberCount, g.members.length);
  }
  return {
    topics,
    places,
    racks,
    atBrokers,
    groups,
    members,
    writes: wr,
    chains: ch,
    even: paths.some((p) => p.even) || !!(flow.brokers ?? []).some((n) => n.even),
    approx: paths.some((p) => p.approx),
    written: sum(wr, (w) => w.r),
    read: sum(ch, (c) => c.r),
    writtenWeight: heft(wr, () => true),
    readWeight: heft(ch, () => true),
    readEstimated: sum(ch, (c) => c.ra),
  };
}

export interface Box {
  id: string;
  y: number;
  h: number;
}
export interface TBox extends Box {
  topic: PTopic;
  /** Height of the bar of its producers, centred on the box. */
  bar: number;
  /** A ribbon of its written rate leaves it (it is not the nobody-reads frame). */
  off: boolean;
}
export interface RackBox extends Box {
  rack: string;
  count: number;
}
export interface BBox extends Box {
  place: PPlace;
  /** The box stands for the whole rack (brokers do not fit). */
  whole: boolean;
  off: boolean;
}
export interface MBox extends Box {
  member: PMember;
  /** Standing in a folded block. */
  folded: boolean;
  off: boolean;
}
export interface GBox extends Box {
  group: PGroup;
  /** One block with the number of consumers, over twelve. */
  folded: boolean;
  off: boolean;
}
export interface Rib {
  key: string;
  stage: 'in' | 'out';
  topic: string;
  /** Ids of the boxes it runs between. */
  from: string;
  to: string;
  x0: number;
  x1: number;
  rate: number;
  weight: Weight;
  lag: number;
  /** Start and end: top and height. */
  a: number;
  ah: number;
  z: number;
  zh: number;
  /** Shut out by the choice: the drawing fades it. */
  off: boolean;
  /** Ends in the frame of the topics nobody reads. */
  lost?: boolean;
  /** The partitions it carries, when they are numbered. */
  parts: number[];
}
/** The partitions written on the ribbons where they reach a broker or a consumer, one label a topic, the last one against the box. */
export interface Tag {
  key: string;
  /** Of the label, its height being TAG_H. */
  x: number;
  y: number;
  w: number;
  color: string;
  /** The numbers that hold, then how many more: « 3 14 +5 ». */
  said: string;
  topic: string;
  /** All the numbers. */
  parts: number[];
}
export interface Cols {
  p0: number;
  p1: number;
  t0: number;
  t1: number;
  b0: number;
  b1: number;
  m0: number;
  m1: number;
  g0: number;
  g1: number;
}
export interface PathFrame {
  w: number;
  h: number;
  k: number;
  x: Cols;
  topics: TBox[];
  racks: RackBox[];
  brokers: BBox[];
  members: MBox[];
  groups: GBox[];
  /** The frame in dashes of the topics nobody reads. */
  lost: (Box & { n: number; rate: number; partial: boolean }) | null;
  /** Racks stand whole, without their brokers. */
  whole: boolean;
  /** Ribbons end at brokers and consumers, not at racks and consumer groups. */
  detail: boolean;
  ribbons: Rib[];
  /** The exact ribbons of the chain chosen (from `fine`), over the rest, which fades. */
  front: Rib[] | null;
  /** Writers are named in the producers column. */
  named: boolean;
  /** The numbers of the partitions: a column writes those of all its boxes, some cut, or none. */
  tags: Tag[];
}
export interface PathOpts {
  zoomed?: boolean;
  chosen?: Pick | null;
  fine?: Flow | null;
}

type Reach = (c: Chain, place: (p: string) => PPlace | undefined) => boolean;
/** Does the chain pass through what is chosen? Names, as the address gives them. */
function reach(model: PathModel, chosen: Pick | null | undefined): Reach | null {
  if (!chosen) return null;
  const topics = new Map(model.topics.map((t) => [t.id, t]));
  const groups = new Map(model.groups.map((g) => [g.id, g]));
  const n = chosen.name;
  switch (chosen.kind) {
    case 'topic':
    case 'family':
      return (c) => topics.get(c.t)?.name === n;
    case 'group':
    case 'group_family':
      return (c) => groups.get(c.g)?.name === n;
    case 'broker':
      return (c) => c.p === `b:${n}`;
    case 'rack':
      return (c, place) => (c.p.startsWith('r:') ? c.p === `r:${n}` : place(c.p)?.rack === n);
    case 'member':
      return (c) => c.m === `m:${n}`;
  }
}

/** The five columns in `w` pixels. Under 1131 px the ribbons get shorter, so that the names of the consumer groups keep their room. */
export function pathColumns(w: number): Cols {
  const W0 = Math.max(w, LEAST_WIDTH);
  const tight = Math.min(1, Math.max(0, (1131 - W0) / 160));
  const t0 = Math.round(150 - 12 * tight);
  const b0 = Math.round(t0 + 344 - 22 * tight);
  const m0 = Math.round(b0 + 244 - 26 * tight);
  return { p0: 14, p1: 104, t0, t1: t0 + 238, b0, b1: b0 + 124, m0, m1: m0 + 24, g0: m0 + 36, g1: W0 - 14 };
}

/** The boxes and ribbons of a model in `w` × `h` pixels: one scale for all the ribbons, as large as the five columns allow. */
export function pathFrame(model: PathModel, w: number, h: number, opts: PathOpts = {}): PathFrame {
  const W0 = Math.max(w, LEAST_WIDTH);
  let H = h - TOP - BOT;
  const placeById = new Map(model.places.map((p) => [p.id, p]));
  const rackOfPlace = (id: string) => (id.startsWith('r:') ? id.slice(2) : (placeById.get(id)?.rack ?? ''));
  const rackId = (rack: string) => `r:${rack}`;
  const topics = model.topics;
  const tById = new Map(topics.map((t) => [t.id, t]));
  const lostTopics = topics.filter((t) => t.noReader > 0);
  const lostSet = new Set(lostTopics.map((t) => t.id));

  // groups: barycentre of their topics, stopped ones at the bottom
  const ti = new Map(topics.map((t, i) => [t.id, i]));
  const bary = (g: PGroup) => {
    let a = 0;
    let n = 0;
    for (const c of model.chains)
      if (c.g === g.id) {
        const p = Math.max(c.r, 0.001);
        a += (ti.get(c.t) ?? 0) * p;
        n += p;
      }
    return n ? a / n : 99;
  };
  const groups = [...model.groups].sort((a, b) => Number(a.stopped) - Number(b.stopped) || bary(a) - bary(b) || b.read - a.read);
  // One block with their number: too many, or not given one by one.
  const folds = (g: PGroup) => g.memberCount > FOLD_MEMBERS || (!g.members.length && g.memberCount > 0 && !g.stopped);
  const mem = (g: PGroup) => (folds(g) ? [] : g.members.map((m) => model.members.get(m)!));

  // brokers or whole racks
  const racksSeen = model.racks.filter((r) => model.places.some((p) => p.rack === r) || model.chains.some((c) => rackOfPlace(c.p) === r) || model.writes.some((x) => rackOfPlace(x.p) === r));
  const brokersAll = model.places.filter((p) => racksSeen.includes(p.rack)).sort((a, b) => a.rack.localeCompare(b.rack) || a.n - b.n);
  const need = brokersAll.length * (BROKER_MIN + 2) + racksSeen.length * 30;
  const whole = !brokersAll.length || need > H;
  const detail = !!opts.zoomed && !whole && model.atBrokers;

  const tW = (t: PTopic) => t.written;
  const mR = (m: PMember) => m.read;
  const lostRate = lostTopics.reduce((s, t) => s + t.written * t.lostShare, 0);
  const placeRate = (p: PPlace) => Math.max(p.rate, p.read);
  const rackRate = (r: string) => model.places.filter((p) => p.rack === r).reduce((s, p) => s + placeRate(p), 0);

  let TM = 44;
  let GM = 40;
  let ET = 9;
  let EG = 8;
  const hT = (t: PTopic, k: number) => Math.max(TM, k * tW(t));
  const hB = (p: PPlace, k: number) => Math.max(brokersAll.length > 14 ? BROKER_MIN : 17, k * placeRate(p) + 2);
  const hRackWhole = (r: string, k: number) => Math.max(60, k * rackRate(r) + 20);
  // A consumer is as tall as the numbers of its partitions while there is room for all of them.
  let cell = CELL;
  const hM = (m: PMember, k: number) => Math.max(cell, k * mR(m));
  const hG = (g: PGroup, k: number) => (folds(g) || !g.members.length ? Math.max(GM, k * g.read) : Math.max(GM, mem(g).reduce((a, m) => a + hM(m, k) + 2, -2)));
  const hLost = (k: number) => Math.max(24, k * lostRate);
  const total = (k: number) =>
    Math.max(
      topics.reduce((a, t) => a + hT(t, k) + ET, -ET),
      whole ? racksSeen.reduce((a, r) => a + hRackWhole(r, k) + 14, 0) : brokersAll.reduce((a, b) => a + hB(b, k) + 2, 0) + racksSeen.length * 30 - 10,
      groups.reduce((a, g) => a + hG(g, k) + EG, -EG) + (lostTopics.length ? EG + hLost(k) : 0),
    );
  const flot = Math.max(1, ...topics.map(tW));
  let k = 0;
  const fit = () => {
    let lo = 0;
    // The largest rate takes no more than half of the height, however small it is.
    let hi = (0.46 * H) / flot;
    for (let i = 0; i < 40; i++) {
      const m = (lo + hi) / 2;
      if (total(m) <= H) lo = m;
      else hi = m;
    }
    return lo;
  };
  if (detail && model.chains.some((c) => c.m && c.parts.length)) {
    cell = TAG_H - 1;
    [TM, GM, ET, EG] = [21, 28, 4, 4];
    if (total(0) > H) cell = CELL;
  }
  for (const [a, b, c, d] of [
    [44, 40, 9, 8],
    [30, 34, 7, 7],
    [24, 30, 5, 5],
    [21, 28, 4, 4],
  ]) {
    TM = a;
    GM = b;
    ET = c;
    EG = d;
    if (total(0) > H) continue;
    k = fit();
    if (k * flot >= 120) break;
  }
  // Even the tightest packing does not fit: the drawing grows and its frame scrolls.
  if (total(0) > H) {
    H = Math.ceil(total(0)) + 4;
    k = fit();
  }

  const named = topics.some((t) => t.producers.writers.length);
  const x = pathColumns(w);
  if (named) {
    x.p1 += 56;
    x.t0 += 56;
    x.t1 += 30;
  }
  const stack = (hs: number[], gap0: number, extra = 0) => {
    const base = hs.reduce((a, v) => a + v + gap0, -gap0) + extra;
    const free = Math.max(0, H - base);
    const gap = hs.length > 1 ? gap0 + Math.min(16, free / (hs.length - 1)) : gap0;
    const tot = hs.reduce((a, v) => a + v + gap, -gap) + extra;
    let y = TOP + Math.max(0, (H - tot) / 2);
    return hs.map((hh) => {
      const r = { y, h: hh };
      y += hh + gap;
      return r;
    });
  };

  const tBoxes: TBox[] = stack(topics.map((t) => hT(t, k)), ET).map((p, i) => ({
    id: topics[i].id,
    ...p,
    topic: topics[i],
    bar: Math.max(1.6, Math.min(p.h - 6, k * tW(topics[i]))),
    off: false,
  }));
  const lostH = lostTopics.length ? hLost(k) : 0;
  const gPos = stack([...groups.map((g) => hG(g, k)), ...(lostTopics.length ? [lostH] : [])], EG);
  const gBoxes: GBox[] = groups.map((g, i) => ({ id: g.id, ...gPos[i], group: g, folded: folds(g), off: false }));
  const lost = lostTopics.length ? { id: 'lost', ...gPos[groups.length], n: lostTopics.reduce((s, t) => s + t.noReader, 0), rate: lostRate, partial: lostTopics.some((t) => t.partial) } : null;
  const mBoxes: MBox[] = [];
  for (const g of gBoxes) {
    if (g.folded) {
      for (const id of g.group.members) mBoxes.push({ id, y: g.y, h: g.h, member: model.members.get(id)!, folded: true, off: false });
      continue;
    }
    const ms = mem(g.group);
    const tt = ms.reduce((a, m) => a + hM(m, k) + 2, -2);
    let y = g.y + (g.h - tt) / 2;
    for (const m of ms) {
      const hh = hM(m, k);
      mBoxes.push({ id: m.id, y, h: hh, member: m, folded: false, off: false });
      y += hh + 2;
    }
  }

  // racks and their brokers
  const racks: RackBox[] = [];
  const brokers: BBox[] = [];
  {
    const hR = (r: string) => (whole ? hRackWhole(r, k) : brokersAll.filter((b) => b.rack === r).reduce((a, b) => a + hB(b, k) + 2, 0) + 26);
    const tot = racksSeen.reduce((a, r) => a + hR(r), 0);
    const gap = racksSeen.length > 1 ? Math.min(22, Math.max(4, (H - tot) / (racksSeen.length - 1))) : 0;
    let y = TOP + Math.max(0, (H - tot - gap * (racksSeen.length - 1)) / 2);
    for (const r of racksSeen) {
      const hh = hR(r);
      racks.push({ id: rackId(r), rack: r, y, h: hh, count: model.places.filter((p) => p.rack === r).length });
      if (whole) {
        const own = model.places.filter((p) => p.rack === r);
        brokers.push({ id: rackId(r), y, h: hh, place: { id: rackId(r), rack: r, n: 0, rate: sum(own, (p) => p.rate), read: sum(own, (p) => p.read), weight: addWeights(own.map((p) => p.weight)), readWeight: addWeights(own.map((p) => p.readWeight)), down: false, partial: own.some((p) => p.partial) }, whole: true, off: false });
      } else {
        let yy = y + 22;
        for (const b of brokersAll.filter((b) => b.rack === r)) {
          const bh = hB(b, k);
          brokers.push({ id: b.id, y: yy, h: bh, place: b, whole: false, off: false });
          yy += bh + 2;
        }
      }
      y += hh + gap;
    }
  }

  // ribbons
  const slot = new Map<string, Box>();
  for (const b of brokers) slot.set(b.id, b);
  for (const r of racks) slot.set(r.id, whole ? slot.get(r.id)! : { id: r.id, y: r.y + 10, h: r.h - 20 });
  const tSlot = new Map(tBoxes.map((b) => [b.id, b as Box]));
  const mSlot = new Map(mBoxes.map((b) => [b.id, b as Box]));
  const gSlot = new Map<string, Box>(gBoxes.map((b) => [b.id, b]));
  if (lost) gSlot.set('lost', lost);
  const rideMember = (c: Chain) => (c.m && mSlot.has(c.m) && !mBoxes.find((m) => m.id === c.m)!.folded ? c.m : null);

  const hit = reach(model, opts.chosen);
  const placeFn = (p: string) => placeById.get(p);
  const writeHit = (() => {
    if (!hit) return null;
    const s = new Set<string>();
    for (const c of model.chains) if (hit(c, placeFn)) s.add(`${c.t}|${c.p}`);
    const kind = opts.chosen!.kind;
    return (wr: Write) => (kind === 'topic' || kind === 'family' ? tById.get(wr.t)?.name === opts.chosen!.name : kind === 'broker' ? wr.p === `b:${opts.chosen!.name}` : kind === 'rack' ? rackOfPlace(wr.p) === opts.chosen!.name : s.has(`${wr.t}|${wr.p}`));
  })();

  const build = (writes: Write[], chains: Chain[], fine: boolean): Rib[] => {
    const lvl = (p: string) => (fine || detail ? p : rackId(rackOfPlace(p)));
    const agg = new Map<string, Rib>();
    const add = (key: string, r: Omit<Rib, 'rate' | 'weight' | 'lag' | 'off' | 'a' | 'ah' | 'z' | 'zh' | 'parts'>, rate: number, weight: Weight, lag: number, on: boolean, parts: number[]) => {
      const e = agg.get(key) ?? agg.set(key, { ...r, rate: 0, weight: NONE, lag: 0, off: !!hit, a: 0, ah: 0, z: 0, zh: 0, parts: [] }).get(key)!;
      e.rate += rate;
      e.weight = addWeights([e.weight, weight]);
      e.parts.push(...parts);
      e.lag += lag;
      if (on) e.off = false;
    };
    for (const wr of writes) {
      const p = lvl(wr.p);
      if (!slot.has(p) || !tSlot.has(wr.t)) continue;
      add(`i|${wr.t}|${p}`, { key: `i|${wr.t}|${p}`, stage: 'in', topic: wr.t, from: wr.t, to: p, x0: x.t1, x1: x.b0 }, wr.r, wr.weight, 0, !hit || !!writeHit?.(wr), wr.parts);
    }
    for (const c of chains) {
      const p = lvl(c.p);
      const m = detail || fine ? rideMember(c) : null;
      const to = m ?? c.g;
      if (!slot.has(p) || !(m ? mSlot : gSlot).has(to)) continue;
      add(`o|${c.t}|${p}|${to}`, { key: `o|${c.t}|${p}|${to}`, stage: 'out', topic: c.t, from: p, to, x0: x.b1, x1: x.m0 }, c.r, c.weight, c.lag, !hit || hit(c, placeFn), c.parts);
    }
    if (lost && !fine)
      for (const wr of writes) {
        if (!lostSet.has(wr.t)) continue;
        const p = lvl(wr.p);
        if (!slot.has(p)) continue;
        // The bytes of a part of a family are not known: its topics do not have the same mean size.
        const share = tById.get(wr.t)!.lostShare;
        add(`l|${wr.t}|${p}`, { key: `l|${wr.t}|${p}`, stage: 'out', topic: wr.t, from: p, to: 'lost', x0: x.b1, x1: x.g0, lost: true }, wr.r * share, share === 1 ? wr.weight : { ...NONE, short: true }, 0, !hit || !!writeHit?.(wr), wr.parts);
      }
    const all = [...agg.values()];
    const th = (r: number, min: number) => Math.max(min, k * r);
    const minT = fine ? 2 : 0.9;
    const pile = (list: Rib[], box: (r: Rib) => Box | undefined, other: (r: Rib) => number, set: (r: Rib, y: number, hh: number) => void) => {
      const by = new Map<Box, Rib[]>();
      for (const r of list) {
        const b = box(r);
        if (b) (by.get(b) ?? by.set(b, []).get(b)!).push(r);
      }
      for (const [b, rs] of by) {
        rs.sort((p, q) => other(p) - other(q) || (ti.get(p.topic) ?? 0) - (ti.get(q.topic) ?? 0));
        const tot = rs.reduce((s, r) => s + th(r.rate, minT), 0);
        const e = tot > b.h ? b.h / tot : 1;
        let y = b.y + (b.h - tot * e) / 2;
        for (const r of rs) {
          const hh = th(r.rate, minT) * e;
          set(r, y, hh);
          y += hh;
        }
      }
    };
    const mid = (b: Box | undefined) => (b ? b.y + b.h / 2 : 0);
    const ins = all.filter((r) => r.stage === 'in');
    const outs = all.filter((r) => r.stage === 'out');
    const target = (r: Rib) => (r.lost ? gSlot.get('lost') : (mSlot.get(r.to) ?? gSlot.get(r.to)));
    pile(ins, (r) => tSlot.get(r.from), (r) => mid(slot.get(r.to)), (r, y, hh) => ((r.a = y), (r.ah = hh)));
    pile(ins, (r) => slot.get(r.to), (r) => mid(tSlot.get(r.from)), (r, y, hh) => ((r.z = y), (r.zh = hh)));
    pile(outs, (r) => slot.get(r.from), (r) => mid(target(r)), (r, y, hh) => ((r.a = y), (r.ah = hh)));
    pile(outs, (r) => target(r), (r) => mid(slot.get(r.from)), (r, y, hh) => ((r.z = y), (r.zh = hh)));
    return all.filter((r) => r.ah > 0 && r.zh > 0);
  };

  const ribbons = build(model.writes, model.chains, false);
  let front: Rib[] | null = null;
  let exact: PathModel | null = null;
  if (opts.fine && hit) {
    const fm = pathModel(opts.fine, undefined, { topics: new Set(tById.keys()), groups: new Set(model.groups.map((g) => g.id)), otherTopics: topics.find((q) => q.kind === 'others')?.id, otherGroups: model.groups.find((g) => g.kind === 'others')?.id });
    front = build(fm.writes, fm.chains, true).map((r) => ({ ...r, off: false }));
    exact = fm;
  }
  const rank = (ids: Set<string>) => (id: string) => !hit || ids.has(id);
  const litT = new Set<string>();
  const litP = new Set<string>();
  const litG = new Set<string>();
  const litM = new Set<string>();
  if (hit) {
    for (const c of model.chains)
      if (hit(c, placeFn)) {
        litT.add(c.t);
        litP.add(c.p);
        litP.add(rackId(rackOfPlace(c.p)));
        litG.add(c.g);
        if (c.m) litM.add(c.m);
      }
    for (const wr of model.writes) if (writeHit?.(wr)) (litT.add(wr.t), litP.add(wr.p), litP.add(rackId(rackOfPlace(wr.p))));
  }
  // The exact answer names the brokers and the consumers that the whole one keeps folded in racks and consumer groups.
  for (const c of exact?.chains ?? []) (litT.add(c.t), litP.add(c.p), litG.add(c.g), c.m && litM.add(c.m));
  for (const wr of exact?.writes ?? []) (litT.add(wr.t), litP.add(wr.p));
  for (const b of tBoxes) b.off = !rank(litT)(b.id);
  for (const b of brokers) b.off = !rank(litP)(b.id);
  for (const b of mBoxes) b.off = !rank(litM)(b.id);
  for (const b of gBoxes) b.off = !rank(litG)(b.id);

  // The numbers of the partitions, over the ends of the ribbons: before the brokers that lead them, before the consumers that read them.
  const tagged = (stage: Rib['stage'], room: number, x1: number, boxes: Box[]): Tag[] => {
    const own = new Map<string, Rib[]>();
    for (const r of front ?? ribbons) if (r.stage === stage && !r.lost && r.parts.length) (own.get(r.to) ?? own.set(r.to, []).get(r.to)!).push(r);
    const out: Tag[] = [];
    for (const [id, rs] of own) {
      const b = boxes.find((q) => q.id === id);
      // Folded in its consumer group, or a stopped one: it has no box of its own, the others keep their numbers.
      if (!b) continue;
      const labels = [...new Set(rs.map((r) => r.topic))].sort((p, r) => (ti.get(p) ?? 0) - (ti.get(r) ?? 0)).map((q) => {
        const parts = [...new Set(rs.filter((r) => r.topic === q).flatMap((r) => r.parts))].sort((m, n) => m - n);
        return { q, parts, words: parts.map(String) };
      });
      // On one line before the box; one under the other where it is tall enough, when they would be cut on one line; else cut.
      const whole = labels.map((o) => cutTo(o.words, o.words.length));
      const side = fitted(labels.map((o) => o.words), room);
      const line = side?.join() === whole.join() || b.h < labels.length * (TAG_H + 1) - 3;
      const said = line ? side : labels.map((o) => fitted([o.words], room)?.[0] ?? '');
      if (!said || said.includes('') || b.h < TAG_H - 2) continue;
      const rows = line ? 1 : labels.length;
      const top = b.y + (b.h - rows * (TAG_H + 1) + 1) / 2;
      let right = x1;
      for (const [i, o] of (line ? [...labels.entries()].reverse() : [...labels.entries()])) {
        const w = tagWidth(said[i]);
        out.push({ key: `${stage}|${id}|${o.q}`, x: right - w, y: line ? top : top + i * (TAG_H + 1), w, color: tById.get(o.q)!.color, said: said[i], topic: o.q, parts: o.parts });
        if (line) right -= w + 2;
      }
    }
    return out;
  };
  const tags = whole || !(detail || front) ? [] : [...tagged('in', x.b0 - x.t1 - 14, x.b0 - 5, brokers), ...tagged('out', x.m0 - x.b1 - 14, x.m0 - 5, mBoxes.filter((m) => !m.folded))];

  return { w: W0, h: H + TOP + BOT, k, x, topics: tBoxes, racks, brokers, members: mBoxes, groups: gBoxes, lost, whole, detail, ribbons, front, named, tags };
}
