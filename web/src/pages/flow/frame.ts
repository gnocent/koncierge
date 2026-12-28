// The geometry of the axes Family and Topic: producers, topics, ribbons, consumer groups and their lag, one unit for one pixel. Pure.
import type { FlowLines, GroupLine, LinkLine, Room, TopicLine } from './model';

/** Above the lines, the heads of the columns; under them, a margin. */
export const TOP = 36;
const BOTTOM = 6;
/** A topic on two text lines, on one, and a consumer group. */
const TALL_TOPIC = 40;
const TOPIC = 26;
const GROUP = 36;
/** Under this width the words and the columns are the short ones. */
export const NARROW = 1050;

/** The lines each column holds in a drawing of this height. */
export function roomOf(h: number): Room {
  const avail = Math.max(0, h - TOP - BOTTOM);
  return { topics: Math.floor(avail / TOPIC), groups: Math.floor(avail / GROUP) };
}

export interface Columns {
  /** The end of the producers, the two sides of the topics, the two of the consumer groups, the two of their lag. */
  p1: number;
  t0: number;
  t1: number;
  g0: number;
  g1: number;
  d0: number;
  d1: number;
}

export function columns(w: number, crowd: boolean): Columns {
  const short = w < NARROW;
  const [p1, t0] = crowd ? (short ? [50, 108] : [56, 116]) : short ? [118, 214] : [142, 258];
  const [g0, g1, d0] = short ? [w - 386, w - 176, w - 160] : [w - 462, w - 230, w - 214];
  // The ribbons keep room to turn.
  const t1 = Math.min(short ? (crowd ? 432 : 438) : 520, g0 - 90);
  return { p1, t0, t1, g0, g1, d0, d1: w - 14 };
}

export interface TopicBox {
  line: TopicLine;
  c: number;
  y: number;
  h: number;
  /** Nobody reads it: a dead end. */
  stub: boolean;
  /** The thickness of what is produced into it. */
  w: number;
}

export interface GroupBox {
  line: GroupLine;
  c: number;
  /** The room of the line, and the height of the bar the ribbons reach. */
  y: number;
  h: number;
  bar: number;
}

export type PartTone = 'bad' | 'warn' | 'ok' | 'stopped' | 'unknown';

export interface Ribbon {
  link: LinkLine;
  /** The whole of it: its two tops and its thickness. */
  y0: number;
  y1: number;
  w: number;
  /** Its readings by colour, the late ones above. */
  parts: { tone: PartTone; y0: number; y1: number; w: number }[];
}

export interface Frame {
  x: Columns;
  w: number;
  h: number;
  topics: TopicBox[];
  groups: GroupBox[];
  ribbons: Ribbon[];
  /** The producers of the family zoomed, one block: they are counted for the whole of it. */
  block: { y: number; h: number } | null;
}

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);

/** Lines as high as their words or their flow; what is left is shared equally. */
function place<T extends { low: number; flow: number; n: number }>(l: T[], k: number, base: number, room: number): (T & { y: number; h: number; c: number })[] {
  const need = (n: T) => Math.max(n.low, n.n * base + n.flow * k + 6);
  const all = sum(l, need);
  const free = Math.max(0, room - all) / (l.length || 1);
  const squeeze = Math.min(1, room / (all || 1));
  let y = TOP;
  return l.map((n) => {
    const h = need(n) * squeeze + free;
    const o = { ...n, y, h, c: y + h / 2 };
    y += h;
    return o;
  });
}

export function flowFrame({ lines, w, h, crowd }: { lines: FlowLines; w: number; h: number; crowd: boolean }): Frame {
  const x = columns(w, crowd);
  const room = Math.max(0, h - TOP - BOTTOM);
  const from = new Map<string, LinkLine[]>(lines.topics.map((t) => [t.id, []]));
  const to = new Map<string, LinkLine[]>(lines.groups.map((g) => [g.id, []]));
  const links = lines.links.filter((l) => from.has(l.source) && to.has(l.target));
  for (const l of links) {
    from.get(l.source)!.push(l);
    to.get(l.target)!.push(l);
  }
  const stub = (t: TopicLine) => !from.get(t.id)!.length && (t.kind === 'unread' || t.noReader > 0);
  // The thinnest ribbon: a line with many of them must not grow for that alone.
  const base = Math.min(2, 28 / Math.max(1, ...[...from.values(), ...to.values()].map((l) => l.length)));

  const flat = crowd || lines.topics.length * TALL_TOPIC > room;
  const ts = lines.topics.map((t) => ({ line: t, low: flat || stub(t) ? TOPIC : TALL_TOPIC, n: Math.max(1, from.get(t.id)!.length), flow: Math.max(t.rate, sum(from.get(t.id)!, (l) => l.rate)) }));
  const gs = lines.groups.map((g) => ({ line: g, low: GROUP, n: Math.max(1, to.get(g.id)!.length), flow: sum(to.get(g.id)!, (l) => l.rate) }));
  const biggest = Math.max(0, ...lines.topics.map((t) => t.rate), ...lines.groups.map((g) => g.rate));
  // The largest thickness of a message a second that fits in both columns.
  let lo = 0;
  let hi = biggest > 0 ? (170 * Math.min(1.5, h / 568)) / biggest : 0;
  const fits = (k: number) => [ts, gs].every((col) => sum<(typeof ts)[number] | (typeof gs)[number]>(col, (n) => Math.max(n.low, n.n * base + n.flow * k + 6)) <= room);
  for (let i = 0; i < 40; i++) {
    const m = (lo + hi) / 2;
    if (fits(m)) lo = m;
    else hi = m;
  }
  const th = (rate: number) => base + rate * lo;

  const T = place(ts, lo, base, room);
  const G = place(gs, lo, base, room);
  const topics: TopicBox[] = T.map((s) => {
    const wide = th(s.line.rate);
    const box = Math.max(TOPIC - 4, Math.min(s.h - 4, Math.max(s.low - 4, Math.max(wide, s.n * base + s.flow * lo) + 4)));
    return { line: s.line, c: s.c, y: s.c - box / 2, h: box, stub: stub(s.line), w: wide };
  });
  const groups: GroupBox[] = G.map((s) => ({ line: s.line, c: s.c, y: s.y, h: s.h, bar: Math.max(9, Math.min(s.h - 4, sum(to.get(s.line.id)!, (l) => th(l.rate)))) }));

  // Each reader reads the whole topic: the ribbons leave one above the other, in the order they arrive.
  const tc = new Map(T.map((s) => [s.line.id, s.c]));
  const gc = new Map(G.map((s) => [s.line.id, s.c]));
  const sorted = [...links].sort((a, b) => tc.get(a.source)! - tc.get(b.source)! || gc.get(a.target)! - gc.get(b.target)!);
  const seats = new Map<string, number>();
  const take = (key: string, c: number, all: LinkLine[], wide: number) => {
    const y = seats.get(key) ?? c - sum(all, (l) => th(l.rate)) / 2;
    seats.set(key, y + wide);
    return y;
  };
  const ribbons: Ribbon[] = sorted.map((l) => {
    const wide = th(l.rate);
    const y0 = take(`s ${l.source}`, tc.get(l.source)!, from.get(l.source)!, wide);
    const y1 = take(`t ${l.target}`, gc.get(l.target)!, to.get(l.target)!, wide);
    const shares: [PartTone, number][] = l.stopped ? [['stopped', 1]] : !l.pairs ? [['unknown', 1]] : [['bad', l.parts.bad], ['warn', l.parts.warn], ['ok', l.parts.ok]];
    const total = sum(shares, (s) => s[1]) || 1;
    let at = 0;
    const parts = shares.filter((s) => s[1] > 0).map(([tone, n]) => {
      const part = { tone, y0: y0 + at, y1: y1 + at, w: (wide * n) / total };
      at += part.w;
      return part;
    });
    return { link: l, y0, y1, w: wide, parts };
  });

  let block: Frame['block'] = null;
  if (lines.block !== undefined && topics.length) {
    const all = sum(topics, (t) => t.w);
    block = { y: (topics[0].c + topics.at(-1)!.c) / 2 - all / 2, h: all };
  }
  return { x, w, h, topics, groups, ribbons, block };
}

/** The measures of an age are taken this far apart, seconds: a finer column has none of its own. */
const AGE_EVERY = 300;

/** The ages with each measure held until the next one is due; none when nothing was measured at all. */
export function heldAges(cells: (number | null)[] | undefined, step: number): (number | null)[] | null {
  if (!cells?.some((v) => v !== null)) return null;
  const hold = Math.ceil(AGE_EVERY / step) - 1;
  let last: number | null = null;
  let since = 0;
  return cells.map((v) => {
    if (v !== null) {
      last = v;
      since = 0;
      return v;
    }
    return ++since <= hold ? last : null;
  });
}
