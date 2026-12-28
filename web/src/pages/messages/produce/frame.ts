// The geometry of the way of the messages, in px: from the form to their partitions, one zone by rack, then to the consumer groups and
// the queue before each. A refused message stops before its partition. A wait that is not known stays unknown. Pure.
import type { TopicLog } from '../../../lib/api/messages';
import type { ClusterMap } from '../../../lib/api/home';
import type { TopicDetail } from '../../../lib/api/topics';
import { link } from '../../../lib/groupDraw.ts';

export interface WayPartition {
  id: number;
  broker: number | null;
  rack: string | null;
}

export interface WayGroup {
  name: string;
  /** By partition, the messages waiting before the next one written; absent or null: not known. */
  ahead: ReadonlyMap<number, number | null>;
  /** Messages a second it reads on one partition; null: not known. */
  rate: number | null;
  members: { host: string; member: string; rack: string | null }[];
}

export interface WayInput {
  width: number;
  height: number;
  partitions: WayPartition[];
  /** One for each message whose partition is known, with the height in the form where its ribbon starts. */
  from: { partition: number; y: number }[];
  /** The partitions of the messages refused: nothing reaches them. */
  stop?: number[];
  /** The partitions of the messages left without an answer: they may be written. */
  unsure?: number[];
  groups: WayGroup[];
  /** Nothing leaves as it is: the refused partitions stay aimed at, to say what would become of them. */
  would?: boolean;
}

/** The partitions of the topic where they are led; a partition without a leader, or a rack not told, stays unknown. */
export function placesOf(detail: Pick<TopicDetail, 'partitions'> | null, map: Pick<ClusterMap, 'racks'> | null): WayPartition[] {
  const racks = new Map((map?.racks ?? []).flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => [b.id, r.name || null] as const))));
  return (detail?.partitions ?? []).map((p) => ({ id: p.id, broker: p.leader < 0 ? null : p.leader, rack: racks.get(p.leader) ?? null, rate: p.rate }));
}

/** The log of more partitions than this is not asked at once. */
export const LOG_MOST = 100;

/** The consumer groups of the log, each with what waits before it; null: the log is not read. */
export function groupsOf(log: Pick<TopicLog, 'partitions'> | null): WayGroup[] | null {
  if (!log) return null;
  const by = new Map<string, { ahead: Map<number, number | null>; rates: number[]; members: Map<string, WayGroup['members'][number]> }>();
  for (const p of log.partitions) {
    for (const g of p.groups ?? []) {
      let e = by.get(g.group);
      if (!e) by.set(g.group, (e = { ahead: new Map(), rates: [], members: new Map() }));
      e.ahead.set(p.partition, g.lag ?? null);
      if (g.rate !== undefined) e.rates.push(g.rate);
      if (g.host) e.members.set(`${g.member} ${g.host}`, { host: g.host, member: g.member?.startsWith(`${g.group}-`) ? g.member.slice(g.group.length + 1) : (g.member ?? ''), rack: g.rack || null });
    }
  }
  return [...by].map(([name, e]) => ({ name, ahead: e.ahead, rate: e.rates.length ? e.rates.reduce((a, b) => a + b, 0) / e.rates.length : null, members: [...e.members.values()] }));
}

export type Wait =
  | { kind: 'now'; ahead: number }
  | { kind: 'in'; ahead: number; seconds: number; partition: number }
  | { kind: 'unknown'; ahead: number | null };

export interface Cell {
  id: number;
  broker: number | null;
  x: number;
  y: number;
  w: number;
  h: number;
  /** The messages that go there. */
  hits: number;
}

export interface Zone {
  rack: string | null;
  x: number;
  y: number;
  w: number;
  h: number;
  cells: Cell[];
}

export interface Box {
  group: WayGroup;
  wait: Wait | null;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Others {
  total: number;
  /** Those of them whose wait is long or not known. */
  waiting: number;
  names: { name: string; x: number; y: number; w: number }[];
  more: number;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Ribbon {
  d: string;
  to: 'partition' | 'group';
  unsure: boolean;
}

export interface Way {
  width: number;
  height: number;
  /** One cell each, too many for a line each. */
  grid: boolean;
  /** The partitions aimed at. */
  hit: number;
  zones: Zone[];
  ribbons: Ribbon[];
  /** The way of a refused message, with where its cross stands. */
  stops: { d: string; x: number; y: number }[];
  boxes: Box[];
  others: Others | null;
}

const LEAST = 560;
const NARROW = 700;
/** The head of a zone, the space between two, and the least height of a line of a partition. */
const HEAD = 34;
const BETWEEN = 10;
const LINE = 20;
const PER = 10;
/** Past this many messages the ribbons are bundled. */
const BUNDLE = 5;
const BOX = 104;
const TALL = 196;
const GAP = 14;
const NAME = 26;
/** A message a minute away or less is read at once. */
const SOON = 60;

/** How long a consumer group takes to reach a message written now on these partitions: the latest one. */
export function waitOf(g: WayGroup, partitions: number[]): Wait {
  let most = 0;
  let at = partitions[0] ?? 0;
  for (const p of partitions) {
    const n = g.ahead.get(p);
    if (n === undefined || n === null) return { kind: 'unknown', ahead: null };
    if (n > most) [most, at] = [n, p];
  }
  if (most === 0) return { kind: 'now', ahead: 0 };
  if (!g.rate) return { kind: 'unknown', ahead: most };
  const seconds = Math.round(most / g.rate);
  return seconds < SOON ? { kind: 'now', ahead: most } : { kind: 'in', ahead: most, seconds, partition: at };
}

/** The unknown first, then the longest wait. */
const rank = (w: Wait | null) => (w === null || w.kind === 'now' ? 0 : w.kind === 'in' ? w.seconds : Infinity);

const ribbon = (x0: number, y0: number, x1: number, y1: number, w: number) => link(x0, y0 - w / 2, x1, y1 - w / 2, w, w);

export function wayOf(input: WayInput): Way {
  const width = Math.max(LEAST, input.width);
  const height = input.height;
  const narrow = width < NARROW;
  const p0 = narrow ? 52 : 74;
  const p1 = p0 + (narrow ? 150 : 172);
  const g0 = p1 + (narrow ? 56 : 78);

  const stop = new Set(input.stop ?? []);
  const unsure = new Set(input.unsure ?? []);
  const hits = new Map<number, number>();
  for (const f of input.from) if (input.would || !stop.has(f.partition)) hits.set(f.partition, (hits.get(f.partition) ?? 0) + 1);

  // The partitions, by rack; those without one last.
  const racks = [...new Set(input.partitions.map((p) => p.rack))].sort((a, b) => (a === null ? 1 : b === null ? -1 : a.localeCompare(b)));
  const by = racks.map((r) => input.partitions.filter((p) => p.rack === r).sort((a, b) => a.id - b.id));
  const free = height - racks.length * HEAD - Math.max(0, racks.length - 1) * BETWEEN;
  const grid = free / Math.max(1, input.partitions.length) < LINE;
  const rows = by.reduce((n, l) => n + (grid ? Math.ceil(l.length / PER) : l.length), 0);
  const row = Math.min(grid ? 24 : 42, free / Math.max(1, rows));
  const centre = new Map<number, number>();
  const zones: Zone[] = [];
  let y = 0;
  racks.forEach((rack, i) => {
    const x = p0;
    const cells = by[i].map((p, k): Cell => {
      const at = { id: p.id, broker: p.broker, hits: hits.get(p.id) ?? 0 };
      if (!grid) {
        const c = y + HEAD - 4 + (k + 0.5) * row;
        centre.set(p.id, c);
        const h = Math.min(20, row - 2);
        return { ...at, x: x + 13, y: c - h / 2, w: 40, h };
      }
      const cw = (p1 - p0 - 24) / PER;
      const cy = y + HEAD - 4 + Math.floor(k / PER) * row;
      centre.set(p.id, cy + row / 2);
      return { ...at, x: x + 14 + (k % PER) * cw, y: cy, w: cw - 2, h: Math.max(2, row - 1.6) };
    });
    const h = HEAD + Math.ceil(by[i].length / (grid ? PER : 1)) * row;
    zones.push({ rack, x, y, w: p1 - p0, h, cells });
    y += h + BETWEEN;
  });

  // From the form to the partitions.
  const ribbons: Ribbon[] = [];
  const stops: Way['stops'] = [];
  const known = input.from.filter((f) => centre.has(f.partition));
  const going = known.filter((f) => !stop.has(f.partition));
  if (going.length <= BUNDLE) {
    for (const f of going) ribbons.push({ d: ribbon(0, f.y, p0 + 12, centre.get(f.partition)!, 9), to: 'partition', unsure: unsure.has(f.partition) });
  } else {
    const ys = going.map((f) => f.y);
    const [lo, hi] = [Math.min(...ys), Math.max(...ys)];
    for (let i = 0; i < BUNDLE; i++) {
      ribbons.push({ d: ribbon(0, lo + (i * (hi - lo)) / (BUNDLE - 1), p0, 30 + ((i + 0.5) * (height - 60)) / BUNDLE, 13), to: 'partition', unsure: false });
    }
  }
  const refused = known.filter((f) => stop.has(f.partition));
  for (const f of refused.slice(0, BUNDLE)) {
    const c = centre.get(f.partition)!;
    const m = p0 / 2;
    stops.push({ d: `M0 ${f.y}C${m} ${f.y} ${m} ${c} ${p0 + 12} ${c}`, x: m, y: (f.y + c) / 2 });
  }

  // The consumer groups: those that will wait first, a box each while they fit, the others by their names.
  const live = [...hits.keys()].filter((p) => centre.has(p));
  const all = input.groups
    .map((group) => ({ group, wait: live.length ? waitOf(group, live) : null }))
    .sort((a, b) => rank(b.wait) - rank(a.wait) || a.group.name.localeCompare(b.group.name, undefined, { numeric: true }));
  const fit = Math.max(1, Math.floor((height + GAP) / (BOX + GAP)));
  const boxed = all.length <= fit ? all.length : Math.min(Math.max(1, all.filter((g) => rank(g.wait) > 0).length), 2, fit - 1);
  const listed = all.slice(boxed);
  const gw = width - g0 - 1;
  const most = live.length > 1 ? TALL : 168;
  const h = listed.length ? Math.min(128, (height - GAP) / 2) : Math.min(live.length ? most : BOX, (height - GAP * (all.length - 1)) / Math.max(1, all.length));
  const top = listed.length ? 0 : Math.max(0, (height - h * boxed - GAP * (boxed - 1)) / 2);
  // While all have a box, the longest wait stands last, under those that read at once.
  const shown = listed.length ? all.slice(0, boxed) : [...all].sort((a, b) => rank(a.wait) - rank(b.wait) || a.group.name.localeCompare(b.group.name, undefined, { numeric: true }));
  const boxes = shown.map((g, i): Box => ({ ...g, x: g0, y: top + i * (h + GAP), w: gw, h }));
  let others: Others | null = null;
  if (listed.length) {
    const oy = boxed * (h + GAP);
    const oh = height - oy;
    const cw = (gw - 28) / 2;
    const lines = Math.max(0, Math.floor((oh - 86) / NAME));
    const names = listed.slice(0, lines * 2).map((g, i) => ({ name: g.group.name, x: g0 + 16 + (i % 2) * cw, y: oy + 60 + Math.floor(i / 2) * NAME, w: cw }));
    others = { total: listed.length, waiting: listed.filter((g) => rank(g.wait) > 0).length, names, more: listed.length - names.length, x: g0, y: oy, w: gw, h: oh };
  }

  // From the partitions to who reads them.
  const ends = [...boxes.map((b) => b.y + b.h / 2), ...(others ? [others.y + others.h / 2] : [])];
  if (live.length) {
    const bundled = live.length > BUNDLE;
    const sources = bundled ? [height / 2] : live.map((p) => centre.get(p)!);
    for (const [i, at] of sources.entries()) {
      for (const end of ends) ribbons.push({ d: ribbon(p1, at, g0, end, bundled ? 14 : 9 / Math.sqrt(live.length)), to: 'group', unsure: !bundled && unsure.has(live[i]) });
    }
  }

  return { width, height, grid, hit: live.length, zones, ribbons, stops, boxes, others };
}
