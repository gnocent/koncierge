// The geometry of the History tab of a topic: what the frieze is handed (instants in milliseconds), the values of an instant, and the
// bands whose drawing depends on their box. Pure: no Svelte, no DOM, no clock. The times of the facts are in seconds.
import type { FriezeHole, FriezePill } from '../../../components/group/draw/frieze.types';
import { apart } from '../../../components/lanes/layout.ts';
import type { LeadersMoved, Neighbour, PastFacts, ReplicasMoved } from './facts.ts';
import { changeSay, settingName, type Words } from './top.ts';

/** A band as the frieze gives it: its scale of time, in milliseconds, and its pixels. */
export interface BandBox { x: (ms: number) => number; a: number; b: number; y: number; h: number }

const ICONS = { config: 'configuration', leaders: 'crown', replicas: 'copies', partitions: 'copies', born: 'copies' } as const;
/** The least height of the line of a partition. */
const LINE = 11;

const r = (n: number) => Math.round(n * 10) / 10;
/** Two labels of holes nearer than this, in pixels, are read as one: they are said as one. */
const BESIDE = 48;
const columnsOf = (f: PastFacts) => f.made.length || 1;
const endOf = (f: PastFacts) => (f.made.length ? f.from + f.made.length * f.step : f.to);

/** `plot`: the pixels of the scale of time, to keep the words of the holes apart. */
export function pastFrame(f: PastFacts, words: Words, plot = 600): { from: number; end: number; n: number; pills: FriezePill[]; holes: FriezeHole[] } {
  const pills = f.changes.map((c): FriezePill => {
    const short = c.kind === 'config' ? settingName(c.setting, words)
      : String(c.kind === 'replicas' ? c.count : c.kind === 'partitions' ? c.to : c.kind === 'born' ? c.partitions : c.moved.length || c.shrunk.length);
    return { id: c.key, from: c.at * 1000, icon: ICONS[c.kind], words: changeSay(c, words), short, tone: c.kind === 'leaders' && c.until === null ? 'bad' : undefined };
  });
  return { from: f.from * 1000, end: endOf(f) * 1000, n: columnsOf(f), pills, holes: holesSaid(f, words, plot) };
}

/** Every hole is hatched; labels that would touch, or read as one beside the other, are one sentence, and words wider than their hole stand
 *  beside it, not across its edge. */
function holesSaid(f: PastFacts, { t, tn }: Words, plot: number): FriezeHole[] {
  const px = plot / Math.max(1, endOf(f) - f.from);
  const wide = (words: string) => words.length * 7.6 + 24;
  const say = (group: PastFacts['holes']) => {
    const words = group.length > 1 ? tn('tpast.draw.holes', group.length) : t('tpast.draw.hole');
    const [a, b] = [(Math.min(...group.map((h) => h.from)) - f.from) * px, (Math.max(...group.map((h) => h.to)) - f.from) * px];
    const w = wide(words);
    const middle = b - a >= w || a < w ? (a + b) / 2 : a - w / 2 - 4;
    return { words, tx: Math.min(plot - w, Math.max(0, middle - w / 2)), tw: w };
  };
  const said = apart(f.holes, say, BESIDE).map(({ label }) => {
    const at = Math.round((f.from + (label.tx + label.tw / 2) / px) * 1000);
    return { from: at, to: at, words: label.words };
  });
  return [...f.holes.map((h) => ({ from: h.from * 1000, to: h.to * 1000 })), ...said] as FriezeHole[];
}

const leadersIn = (f: PastFacts) => f.changes.filter((c): c is LeadersMoved => c.kind === 'leaders');

/** How many partitions are without their leader, and without a copy, at some point of [t0, t1). */
function away(f: PastFacts, t0: number, t1: number): { left: number; out: number } {
  const on = leadersIn(f).flatMap((c) => c.spans.filter((s) => s.from < t1 && (s.to ?? Infinity) > t0));
  const many = (left: boolean) => new Set(on.filter((s) => s.left === left).map((s) => s.id)).size;
  return { left: many(true), out: many(false) };
}

/** What a partition went through, one colour at a time: without its leader, else short of a copy. */
export function troubles(f: PastFacts, id: number): { from: number; to: number; level: Level }[] {
  const mine = leadersIn(f).flatMap((c) => c.spans.filter((s) => s.id === id).map((s) => ({ ...s, to: s.to ?? f.to })));
  const edges = [...new Set(mine.flatMap((s) => [s.from, s.to]))].sort((a, b) => a - b);
  const out: { from: number; to: number; level: Level }[] = [];
  edges.slice(1).forEach((to, i) => {
    const on = mine.filter((s) => s.from <= edges[i] && s.to >= to);
    if (!on.length) return;
    const level: Level = on.some((s) => s.left) ? 'bad' : 'warn';
    const last = out.at(-1);
    if (last && last.to === edges[i] && last.level === level) last.to = to;
    else out.push({ from: edges[i], to, level });
  });
  return out;
}

export interface PastAt { col: number; hole: boolean; made: number | null; read: number | null; size: number | null; left: number | null; out: number | null }

/** What each band says of the column of an instant; nothing inside a hole. */
export function pastAt(f: PastFacts, t: number): PastAt {
  const col = Math.min(columnsOf(f) - 1, Math.max(0, f.step ? Math.floor((t - f.from) / f.step) : 0));
  if (f.holes.some((h) => t >= h.from && (t < h.to || !!h.open))) return { col, hole: true, made: null, read: null, size: null, left: null, out: null };
  const t0 = f.from + col * f.step;
  return { col, hole: false, made: f.made[col] ?? null, read: f.read?.[col] ?? null, size: f.size[col] ?? null, ...(f.unplaced ? { left: null, out: null } : away(f, t0, t0 + (f.step || 1))) };
}

type Level = 'warn' | 'bad';
export type LeadersBand =
  /** The placement is not read. */
  | { kind: 'unread' }
  /** No leader moved; `x`: where the topic begins to be seen. */
  | { kind: 'calm'; x: number; replicas: { key: string; x: number; count: number }[] }
  | { kind: 'rows'; rows: { id: number; y: number; h: number; spans: { x: number; w: number; level: Level }[] }[] }
  /** Too many for a line each: by column, how many are short of a copy, and how many are without their leader. `max`: all the partitions. */
  | { kind: 'bars'; max: number; bars: { x: number; w: number; left: number; out: number; leftH: number; outH: number }[] };

export function leadersBand(f: PastFacts, box: BandBox): LeadersBand {
  const x = (s: number) => r(Math.min(box.b, Math.max(box.a, box.x(s * 1000))));
  if (f.unplaced) return { kind: 'unread' };
  const moves = leadersIn(f);
  const touched = [...new Set(moves.flatMap((c) => [...c.moved.map((m) => m.id), ...c.shrunk]))];
  if (!touched.length) {
    const replicas = f.changes.filter((c): c is ReplicasMoved => c.kind === 'replicas').map((c) => ({ key: c.key, x: x(c.at), count: c.count }));
    return { kind: 'calm', x: x(f.born ?? f.from), replicas };
  }
  if (touched.length * LINE <= box.h) {
    const lost = new Set(moves.flatMap((c) => c.moved.map((m) => m.id)));
    const h = Math.min(16, box.h / touched.length);
    const top = box.y + (box.h - h * touched.length) / 2;
    const rows = touched
      .sort((p, q) => Number(lost.has(q)) - Number(lost.has(p)) || p - q)
      .map((id, i) => ({
        id, y: r(top + i * h), h: r(h),
        spans: troubles(f, id).map((s) => ({ x: x(s.from), w: r(Math.max(3, x(s.to) - x(s.from))), level: s.level })),
      }));
    return { kind: 'rows', rows };
  }
  const max = Math.max(f.partitions, touched.length);
  const k = (box.h - 6) / max;
  const bars = Array.from({ length: columnsOf(f) }, (_, i) => {
    const t0 = f.from + i * f.step;
    const n = away(f, t0, t0 + (f.step || 1));
    const u = x(t0);
    return { x: u, w: r(x(t0 + f.step) - u), ...n, leftH: r(n.left * k), outH: r(n.out * k) };
  }).filter((q) => q.left || q.out);
  return { kind: 'bars', max, bars };
}

/** The change a click on a mark of several opens: the one after the chosen one, round again; a lone one closes (null). */
export function nextPill(ids: string[], chosen: string | undefined): string | null {
  const i = chosen === undefined ? -1 : ids.indexOf(chosen);
  if (i >= 0 && ids.length === 1) return null;
  return ids[(i + 1) % ids.length];
}

export type AroundSpan = Neighbour & { x: number; w: number };

/** A broker that left and came back is one span: how long it was away. */
export function absences(near: Neighbour[]): Neighbour[] {
  const out: Neighbour[] = [];
  for (const n of near) {
    const left = n.type === 'broker_joined' ? [...out].reverse().find((o) => o.type === 'broker_left' && o.name === n.name) : undefined;
    if (left) left.to = n.to ?? n.from;
    else out.push({ ...n, ...(n.type === 'broker_left' ? { to: null } : {}) });
  }
  return out;
}

/** What happened next to the topic: its consumer groups on a line, the brokers and the collection on the other, and the gestures and
 *  operations on a third that exists only when there are some. */
export function aroundBand(f: PastFacts, box: BandBox): AroundSpan[][] {
  const spans = absences(f.near).map((n): AroundSpan => {
    const u = Math.max(box.a, box.x(n.from * 1000));
    const w = Math.max(8, (n.to === null ? box.b : box.x(n.to * 1000)) - u);
    return { ...n, x: r(Math.min(u, box.b - 8)), w: r(Math.min(w, box.b - Math.min(u, box.b - 8))) };
  });
  const deeds = spans.filter((s) => s.deed);
  return [spans.filter((s) => !s.deed && s.kind === 'group'), spans.filter((s) => !s.deed && s.kind !== 'group'), ...(deeds.length ? [deeds] : [])];
}

/** How a mark of the line "Autour" is drawn: an alert is red, a gesture a point, an operation a span, and what a consumer group or a
 *  broker went through (a rebalance, a restart) is neutral: it is not an alert. */
export function aroundTone(s: Pick<AroundSpan, 'alert' | 'deed' | 'kind'>): 'alert' | 'gesture' | 'span' | 'calm' {
  if (s.deed === 'gesture') return 'gesture';
  if (s.deed) return 'span';
  return s.alert ? 'alert' : 'calm';
}

export interface AroundWords { x: number; end: boolean; inside: boolean; free: boolean }

/** Where the words of each mark of a line stand, the latest mark served first: inside it, else just after or just before it and the marks
 *  that touch it, between `a` and `b`; further, they would be read as the words of another mark. `free` false: no room, the bubble alone
 *  says them. */
export function aroundWords(line: AroundSpan[], wide: number[], b: number, a = 0): AroundWords[] {
  const taken: [number, number][] = [];
  const out: AroundWords[] = [];
  const order = line.map((_, i) => i).sort((p, q) => line[q].x - line[p].x);
  for (const i of order) {
    const s = line[i];
    const w = wide[i];
    const inside = s.w > w;
    let from = s.x;
    let end = false;
    let room = true;
    if (!inside) {
      let [lo, hi] = [s.x, s.x + s.w];
      for (let grown = true; grown; ) {
        const near = line.filter((m) => m.x <= hi && m.x + m.w >= lo);
        const [u, v] = [Math.min(...near.map((m) => m.x)), Math.max(...near.map((m) => m.x + m.w))];
        grown = u < lo || v > hi;
        [lo, hi] = [u, v];
      }
      // A hundredth of a pixel is no touch: a width taken off then added back is not always the same number.
      const clear = (u: number) => !line.some((m) => m.x < u + w - 0.01 && m.x + m.w > u + 0.01);
      end = hi + w >= b || !clear(hi);
      from = end ? lo - w : hi;
      room = !end || (from >= a && clear(from));
    }
    const free = room && !taken.some(([u, v]) => from < v && from + w > u);
    if (free) taken.push([from, from + w]);
    out[i] = { x: end ? from + w - 8 : from + 8, end, inside, free };
  }
  return out;
}
