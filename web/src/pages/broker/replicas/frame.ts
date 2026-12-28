// The geometry of the drawing of the replicas of a broker: the columns, the rows of topics with their tiles, the racks of each side and
// the ribbons between them. Pure: no DOM; a name is measured by the function it is given.
import type { ReplicaPeer, ReplicaRow } from '../../../lib/api/home';
import type { Axis } from './address';
import type { TopicLine } from './facts';

export const TOP = 38;
const ROWS_TOP = 70;
const FOOT_ROOM = 58;
const TILE_H = 21;
export const LINE = TILE_H + 4;
const LEAST = 32;
const REST_H = 40;
const MIN_UNIT = 18;
// Room kept for « + N » after the last tile of a topic cut short.
export const MORE_W = 36;

export function columns(w: number) {
  const narrow = w < 1050, big = w > 1400;
  const z = big ? 180 : narrow ? 110 : 126, gap = big ? 110 : narrow ? 44 : 56, x0 = 14 + z + gap, x1 = w - x0, inner = x1 - x0;
  const pad = 12, stop = narrow ? 78 : 80;
  const lw = Math.round(inner * (big ? 0.36 : narrow ? 0.3 : 0.335)), cw = Math.round(inner * (big ? 0.2 : narrow ? 0.205 : 0.18));
  const name = x0 + pad + cw + 14, state = x1 - pad - lw - 12 - stop;
  return { w, z, gap, x0, x1, inner, pad, lw, cw, narrow, big, x: { copies: x0 + pad, name, state, leads: x1 - pad - lw, end: x1 - pad }, nameW: state - name - 10 };
}
export type Columns = ReturnType<typeof columns>;

export const valueOf = (r: ReplicaRow, axis: Axis): number | undefined => (axis === 'size' ? r.size : axis === 'growth' ? r.growth : r.rate);

export interface Tile { r: ReplicaRow; x: number; w: number }

/** Tiles as wide as what they weigh (`most` is the widest), wrapped in `room`. */
export function layTiles(list: ReplicaRow[], room: number, axis: Axis, most: number, wide: number): Tile[][] {
  const lines: Tile[][] = [[]];
  let x = 0;
  for (const r of list) {
    const v = valueOf(r, axis) ?? 0;
    const w = Math.min(room, 28 + (wide - 28) * (most ? Math.abs(v) / most : 0) + (axis === 'growth' && v < 0 ? 4 : 0));
    if (x + w > room && lines[lines.length - 1].length) {
      lines.push([]);
      x = 0;
    }
    lines[lines.length - 1].push({ r, x, w });
    x += w + 3;
  }
  return lines;
}

/** A topic name on two lines at most, cut at a separator; the second one is shortened in its middle. */
export function wrapName(name: string, room: number, measure: (s: string) => number): string[] {
  if (measure(name) <= room) return [name];
  let cut = 0;
  for (let i = 1; i < name.length; i++) if ('.-_'.includes(name[i - 1]) && measure(name.slice(0, i)) <= room) cut = i;
  if (!cut) while (cut < name.length && measure(name.slice(0, cut + 1)) <= room) cut++;
  cut ||= 1;
  let rest = name.slice(cut);
  if (measure(rest) > room) {
    let keep = rest.length - 1;
    const short = () => `${rest.slice(0, Math.ceil(keep / 2))}…${rest.slice(rest.length - Math.floor(keep / 2))}`;
    while (keep > 2 && measure(short()) > room) keep--;
    rest = short();
  }
  return [name.slice(0, cut), rest];
}

export interface Row {
  /** Absent on the last row, which gathers the topics that do not fit. */
  line?: TopicLine;
  rest?: TopicLine[];
  names: string[];
  copies: Tile[][];
  leads: Tile[][];
  /** The tiles that do not hold, per side. */
  moreCopies?: number;
  moreLeads?: number;
  y: number;
  h: number;
}

export const replicasOf = (row: Row): ReplicaRow[] => (row.line ? row.line.topic.replicas : (row.rest ?? []).flatMap((l) => l.topic.replicas));
export const topicsOf = (row: Row): string[] => (row.line ? [row.line.topic.topic] : (row.rest ?? []).map((l) => l.topic.topic));

/** The rows that hold in the height `foot`, with the widest tiles that keep the most topics on their own row. */
export function layRows(lines: TopicLine[], c: Columns, axis: Axis, foot: number, names: (name: string) => string[]): { rows: Row[]; wide: number; bottom: number; most: number } {
  const most = Math.max(0, ...lines.flatMap((l) => l.topic.replicas.map((r) => Math.abs(valueOf(r, axis) ?? 0))));
  const room = foot - FOOT_ROOM - ROWS_TOP;
  // No topic is taller than the room: its first row is always drawn.
  const fit = Math.max(1, Math.floor((room - (lines.length > 1 ? REST_H : 0) - 7) / LINE));
  const cap = (laid: Tile[][], w: number) => {
    if (laid.length <= fit) return { tiles: laid, more: 0 };
    const tiles = laid.slice(0, fit);
    const last = [...tiles[fit - 1]];
    let more = laid.slice(fit).reduce((a, l) => a + l.length, 0);
    while (last.length > 1 && last[last.length - 1].x + last[last.length - 1].w + MORE_W > w) {
      last.pop();
      more++;
    }
    const end = last[last.length - 1];
    last[last.length - 1] = { ...end, w: Math.min(end.w, w - MORE_W - end.x) };
    tiles[fit - 1] = last;
    return { tiles, more };
  };
  const lay = (wide: number) =>
    lines.map((line) => {
      const all = line.topic.replicas;
      const { tiles: leads, more: moreLeads } = cap(layTiles(all.filter((r) => r.role === 'leader'), c.lw - 20, axis, most, wide), c.lw - 20);
      const { tiles: copies, more: moreCopies } = cap(layTiles(all.filter((r) => r.role !== 'leader'), c.cw, axis, most, wide), c.cw);
      const said = names(line.topic.topic);
      return { line, names: said, copies, leads, moreCopies, moreLeads, h: Math.max(LEAST, 7 + LINE * Math.max(leads.length, copies.length), said.length > 1 ? 50 : 0) };
    });
  const kept = (laid: { h: number }[]) => {
    let n = laid.length;
    let sum = laid.reduce((a, o) => a + o.h, 0);
    while (n > 1 && sum + (n < laid.length ? REST_H : 0) > room + 1) sum -= laid[--n].h;
    return n;
  };
  let laid = lay(28), wide = 28, best = -1, hidden = Infinity;
  for (let q = axis === 'produced' ? 94 : c.narrow ? 80 : 86; q >= 28; q -= 6) {
    const l = lay(q), n = kept(l);
    const cut = l.slice(0, n).reduce((a, o) => a + o.moreCopies + o.moreLeads, 0);
    if (n > best || (n === best && cut < hidden)) [laid, wide, best, hidden] = [l, q, n, cut];
  }
  const tail = laid.slice(best).map((o) => o.line);
  const shown: Omit<Row, 'y'>[] = laid.slice(0, best);
  if (tail.length) shown.push({ rest: tail, names: [], copies: [], leads: [], h: REST_H });
  const grow = shown.length ? Math.max(0, Math.min((room - shown.reduce((a, o) => a + o.h, 0)) / shown.length, 17)) : 0;
  let y = ROWS_TOP;
  const rows = shown.map((o) => {
    const row = { ...o, y, h: o.h + grow };
    y += row.h;
    return row;
  });
  return { rows, wide, bottom: y, most };
}

/** A replica shared with another broker, and the topic it is in. */
export interface Shared { topic: string; r: ReplicaRow }

/** Per broker, what this one copies from it (`sends`) and what is copied to it, or taken over by it when this one is gone (`gets`). */
export function exchanges(lines: TopicLine[], lost: boolean): { sends: Map<number, Shared[]>; gets: Map<number, Shared[]> } {
  const sends = new Map<number, Shared[]>(), gets = new Map<number, Shared[]>();
  const add = (to: Map<number, Shared[]>, id: number, s: Shared) => to.get(id)?.push(s) ?? to.set(id, [s]);
  for (const line of lines)
    for (const r of line.topic.replicas) {
      const s = { topic: line.topic.topic, r };
      if (r.role === 'leader') for (const b of lost ? (r.leader === undefined ? [] : [r.leader]) : r.others) add(gets, b, s);
      else if (r.role && r.leader !== undefined) add(sends, r.leader, s);
    }
  return { sends, gets };
}

export interface Rack { name: string; own: boolean; brokers: ReplicaPeer[] }

/** The racks in the order of their names, with the brokers other than this one. */
export function racksOf(peers: ReplicaPeer[], id: number): Rack[] {
  const own = peers.find((p) => p.id === id)?.rack;
  return [...new Set(peers.map((p) => p.rack))].sort().map((name) => ({ name, own: name === own, brokers: peers.filter((p) => p.rack === name && p.id !== id).sort((a, b) => a.id - b.id) }));
}

export interface Box { id: number; x: number; w: number; cy: number; h: number; count: number }
export interface FlankZone { rack: string; y: number; h: number; more: number }

/** The boxes of one side, a zone per rack. With `every` a broker that shares nothing is drawn too; the own rack only when it shares. */
export function flank(racks: Rack[], shared: Map<number, Shared[]>, o: { x: number; w: number; left: boolean; foot: number; every: boolean; big: boolean }): { zones: FlankZone[]; boxes: Box[]; cols: number } {
  const count = (id: number) => shared.get(id)?.length ?? 0;
  const gap = 10, head = 34;
  const held = racks.filter((r) => r.brokers.length && (!r.own || r.brokers.some((b) => count(b.id))));
  const lay = (every: boolean, cols: number) => {
    const sets = held.map((r) => {
      const shown = every ? r.brokers : r.brokers.filter((b) => count(b.id));
      return { rack: r.name, shown, more: r.brokers.length - shown.length };
    });
    const lines = sets.map((s) => Math.ceil(s.shown.length / cols) + (s.more ? 0.7 : 0));
    const unit = (o.foot - TOP - gap * (sets.length - 1) - sets.length * (head + 6)) / (lines.reduce((a, b) => a + b, 0) || 1);
    return { sets, lines, unit, cols };
  };
  const two = Math.max(0, ...held.map((r) => r.brokers.length)) > 6 ? 2 : 1;
  let laid = lay(o.every, two);
  // Too many brokers for their boxes: those that share nothing are counted instead of drawn, then the columns are doubled.
  if (laid.unit < MIN_UNIT && o.every) laid = lay(false, two);
  if (laid.unit < MIN_UNIT) laid = lay(false, 4);
  const { sets, lines, unit, cols } = laid;
  const bw = (o.w - 20 - 6 * (cols - 1)) / cols, bh = Math.max(16, Math.min(o.big ? 58 : 46, unit - 7));
  const zones: FlankZone[] = [], boxes: Box[] = [];
  let y = TOP;
  sets.forEach((s, i) => {
    const h = i === sets.length - 1 ? o.foot - y : head + 6 + lines[i] * unit;
    const step = (h - head - 6 - (s.more ? 20 : 0)) / Math.max(1, Math.ceil(s.shown.length / cols));
    zones.push({ rack: s.rack, y, h, more: s.more });
    s.shown.forEach((b, j) => boxes.push({ id: b.id, x: o.x + (o.left ? 12 : 8) + (j % cols) * (bw + 6), w: bw, cy: y + head + (Math.floor(j / cols) + 0.5) * step, h: Math.min(bh, step - 1), count: count(b.id) }));
    y += h + gap;
  });
  return { zones, boxes, cols };
}

export interface Ribbon { id: number; row: number; list: Shared[]; late: boolean; w: number; points: { x: number; y: number; w: number }[] }

/** From box to row, each ribbon has its own place on both ends, in the order of the other end. */
export function ribbons(boxes: Box[], shared: Map<number, Shared[]>, rows: Row[], o: { left: boolean; edge: number; big: boolean }): Ribbon[] {
  const rowOf = new Map(rows.flatMap((row, i) => topicsOf(row).map((t) => [t, i] as const)));
  const most = Math.max(1, ...boxes.map((b) => b.count));
  const k = Math.max(0, Math.min(o.big ? 5 : 3.4, (Math.min(46, ...boxes.map((b) => b.h)) - 6) / most));
  type Way = { box: Box; row: number; list: Shared[]; yb: number; yr: number };
  const ways: Way[] = [];
  for (const box of boxes) {
    const per = new Map<number, Shared[]>();
    for (const s of shared.get(box.id) ?? []) {
      const i = rowOf.get(s.topic);
      if (i !== undefined) per.set(i, [...(per.get(i) ?? []), s]);
    }
    let v = box.cy - (box.count * k) / 2;
    for (const [row, list] of [...per].sort((a, b) => a[0] - b[0])) {
      ways.push({ box, row, list, yb: v + (list.length * k) / 2, yr: 0 });
      v += list.length * k;
    }
  }
  rows.forEach((row, i) => {
    const here = ways.filter((w) => w.row === i).sort((a, b) => a.yb - b.yb);
    let v = row.y + row.h / 2 - (here.reduce((a, w) => a + w.list.length, 0) * k) / 2;
    for (const w of here) {
      w.yr = v + (w.list.length * k) / 2;
      v += w.list.length * k;
    }
  });
  return ways.map((way) => {
    const w = Math.max(1.6, way.list.length * k);
    const at = { x: o.left ? way.box.x + way.box.w : way.box.x, y: way.yb, w }, mid = { x: o.edge, y: way.yr, w };
    return { id: way.box.id, row: way.row, list: way.list, late: o.left && way.list.some((s) => s.r.role === 'out_of_isr'), w, points: o.left ? [at, mid] : [mid, at] };
  });
}
