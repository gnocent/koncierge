// The geometry of the drawing of the readers of a topic: columns, the scale, what is produced, then a band for each reader; past five,
// two bands, a line for each other one that is not up to date, and one sheaf for those that are. Nothing overlaps: the drawing grows
// when what it holds does not fit. Pure: no Svelte, no words.
import type { Facts, Reader, Row } from './facts.ts';
import { readScale, type ReadScale } from './scale.ts';

/** `rows`: a named line a partition; `bars`: bars alone; `body`: one shape with its sorted edge; `single`: no position, one bar. */
export type Mode = 'rows' | 'bars' | 'body' | 'single';

export interface Columns {
  w: number;
  /** The names. */
  name: number;
  /** The plot, from the oldest to now. */
  a0: number;
  a1: number;
  /** Reading. */
  read: number;
  /** The lag, to `h1`. */
  lag: number;
  h1: number;
}

interface Box {
  y: number;
  h: number;
}
export interface Band extends Box {
  reader: Reader;
  mode: Mode;
  /** The height of a partition. */
  p: number;
  /** Too low for the long form of its texts. */
  low: boolean;
}
/** One reader in a line, or the `more` of its kind that have no room. */
export interface Line extends Box {
  kind: 'behind' | 'unmeasured';
  reader: Reader | null;
  more: Reader[];
}
export interface Frame {
  h: number;
  cols: Columns;
  scale: ReadScale;
  top: number;
  /** Where what is kept ends below. */
  foot: number;
  /** What is produced, or the zone of a topic nobody reads. */
  head: Box;
  bands: Band[];
  /** The row of the gap between the last one behind and the first one up to date. */
  gap: Box | null;
  lines: Line[];
  sheaf: (Box & { readers: Reader[] }) | null;
}

const TOP = 36, FOOT = 26, NARROW = 1000;
const HEAD_CROWD = 70, HEAD_MIN = 84, BAND_LATE = 64, BAND_CALM = 76, LOW = 100;
const LINE = 15, BAND_GREY = 56, SHEAF = 46, OPENED = 2, LINES_MIN = 10, GREY_MIN = 2;
const MINUTE_MS = 60_000;

export function columns(w: number): Columns {
  const narrow = w < NARROW;
  return { w, name: 14, a0: narrow ? 226 : 252, a1: w - (narrow ? 318 : 348), read: w - (narrow ? 298 : 326), lag: w - (narrow ? 168 : 186), h1: w - 14 };
}

export const modeOf = (p: number): Mode => (p >= 13 ? 'rows' : p >= 3.4 ? 'bars' : 'body');

function bandOf(reader: Reader, y: number, h: number): Band {
  const n = reader.rows?.length;
  const p = n ? h / n : h;
  return { reader, y, h, p, mode: n ? modeOf(p) : 'single', low: h < LOW };
}

// The width of the hatching of a loss that has no limit to reach, px.
const STUB = 12;

/** Where the messages a partition lost are hatched: from its position to the oldest kept, `span` old when `start` is not known. */
export function lostBox(r: Row, x: ReadScale['x'], a1: number, span: number): { x: number; w: number } | null {
  if (!r.lost || r.age === null) return null;
  const here = x(r.age);
  const from = x(r.start ?? span);
  return from - here > 1 ? { x: here, w: from - here } : { x: Math.min(here, a1 - STUB), w: STUB };
}

/** Too many partitions for a line each: one shape, the oldest first, so that its edge says how far apart they are; those without a date
 * apart, below, and what was lost over it. */
export function bodyPaths(list: Row[], scale: ReadScale, a1: number, y: number, h: number): { read: string; left: string; edge: string; unknown: string; lost: string } {
  const rows = list.filter((r) => r.age !== null && !r.pastEnd).sort((a, b) => b.age! - a.age!);
  const p = h / list.length;
  const at = (i: number) => (y + i * p).toFixed(1);
  const x0 = (r: Row | undefined) => scale.x(r?.start ?? scale.span);
  const none = list.find((r) => r.age === null || r.pastEnd);
  const unknown = rows.length < list.length ? `M${x0(none)} ${at(rows.length)}H${a1}V${at(list.length)}H${x0(none)}Z` : '';
  const lost = rows
    .map((r, i) => {
      const box = lostBox(r, scale.x, a1, scale.span);
      return box ? `M${box.x.toFixed(1)} ${at(i)}h${box.w.toFixed(1)}V${at(i + 1)}h${(-box.w).toFixed(1)}Z` : '';
    })
    .join('');
  if (!rows.length) return { read: '', left: '', edge: '', unknown, lost };
  const px = (r: Row) => scale.x(r.age!).toFixed(1);
  const edge = rows.map((r, i) => `V${at(i)}H${px(r)}V${at(i + 1)}`).join('');
  return { read: `M${x0(rows[0])} ${y}H${px(rows[0])}${edge}H${x0(rows[0])}Z`, left: `M${a1} ${y}H${px(rows[0])}${edge}H${a1}Z`, edge: `M${px(rows[0])} ${y}${edge}`, unknown, lost };
}

/** The ages between which the gap is drawn: the oldest of those behind or stopped, the youngest up to date; share groups apart, as in
 * the figure served. */
export function gapEnds(readers: Reader[]): { from: number; to: number } | null {
  const own = readers.filter((g) => g.from.type !== 'share' && g.age !== null);
  const behind = own.filter((g) => g.kind === 'late' || g.kind === 'stopped').map((g) => g.age!);
  const fine = own.filter((g) => g.kind === 'ok').map((g) => g.age!);
  return behind.length && fine.length ? { from: Math.max(...behind), to: Math.min(...fine) } : null;
}

/** As many lines as there is room for; the last one then stands for the rest, never for a stopped reader. */
function fit(list: Reader[], room: number, kind: Line['kind']): Omit<Line, 'y' | 'h'>[] {
  const all = list.length <= room;
  let others = all ? list.length : room - 1 - list.filter((g) => g.kind === 'stopped').length;
  const named = new Set(list.filter((g) => g.kind === 'stopped' || others-- > 0));
  const out: Omit<Line, 'y' | 'h'>[] = [...named].map((reader) => ({ kind, reader, more: [] }));
  if (!all) out.push({ kind, reader: null, more: list.filter((g) => !named.has(g)) });
  return out;
}

/** `spread`: the gap between the readers as served, ms; `height`: what the screen leaves. */
export function readFrame({ facts, width, height, spread }: { facts: Facts; width: number; height: number; spread?: number }): Frame {
  const cols = columns(width);
  const scale = readScale({ keep: facts.limit?.age ?? null, worst: facts.worst, crowd: facts.crowd, x0: cols.a0, x1: cols.a1 });
  const tall = Math.min(1.5, height / 568);
  const room = height - FOOT - TOP - 12;
  const { readers, crowd } = facts;
  const behind = (g: Reader) => g.kind === 'late' || g.kind === 'stopped';
  const bands: Band[] = [];
  const lines: Line[] = [];
  let gap: Frame['gap'] = null;
  let sheaf: Frame['sheaf'] = null;
  let head: number;
  let y: number;

  if (!crowd) {
    const n1 = readers.filter(behind).length;
    const space = n1 ? 18 : 14;
    const dim = spread !== undefined && spread >= MINUTE_MS && n1 && readers.some((g) => g.kind === 'ok') ? 22 : 0;
    const share = readers.length === 1 ? 0.38 : n1 ? 0.24 : 0.34;
    head = readers.length ? Math.min((readers.length === 1 ? 190 : 150) * tall, Math.max(HEAD_MIN, room * share)) : Math.max(HEAD_MIN, room * 0.45);
    const left = room - head - space * readers.length - dim;
    const late = n1 ? (left * 1.75) / (n1 * 1.75 + readers.length - n1) : 0;
    const calm = readers.length > n1 ? (left - late * n1) / (readers.length - n1) : 0;
    y = TOP + head + space;
    let marked = false;
    for (const g of readers) {
      if (dim && !marked && g.kind === 'ok') {
        gap = { y, h: dim };
        y += dim;
        marked = true;
      }
      const h = behind(g) ? Math.max(BAND_LATE, late) : Math.max(BAND_CALM, calm);
      bands.push(bandOf(g, y, h));
      y += h + space;
    }
    // Nobody: the empty place of a reader, down to the foot.
    y = readers.length ? y - space : Math.max(y, height - FOOT - 14);
  } else {
    const space = 14;
    const late = readers.filter(behind);
    const opened = late.slice(0, OPENED);
    const rest = late.slice(OPENED);
    const unmeasured = readers.filter((g) => g.kind === 'unmeasured');
    const calm = readers.filter((g) => g.kind === 'ok');
    const lineH = Math.max(LINE, LINE * Math.min(1.45, Math.max(0, tall) ** 1.4));
    // The grey lines take their room from the bands and the sheaf, so that the axis stays in sight.
    const low = unmeasured.length ? BAND_GREY : BAND_LATE;
    const beam = calm.length ? Math.max(SHEAF, unmeasured.length ? 0 : 62 * tall) : 0;
    head = Math.max(HEAD_CROWD, 72 * tall);
    const free = room - head - opened.length * (space + low) - (beam ? beam + 14 : 0) - space;
    const wanted = rest.length + unmeasured.length;
    const count = Math.min(wanted, Math.max(LINES_MIN + Math.min(GREY_MIN, unmeasured.length), Math.floor(free / lineH)));
    const grey = unmeasured.length ? Math.min(unmeasured.length, Math.max(1, count - rest.length)) : 0;
    const listed = [...fit(rest, count - grey, 'behind'), ...fit(unmeasured, grey, 'unmeasured')];
    const below = (listed.length ? listed.length * lineH + 8 : 0) + (beam ? beam + 6 : 0);
    const big = opened.length ? Math.max(low, (room - head - space * opened.length - below) / opened.length) : 0;
    y = TOP + head + space;
    for (const g of opened) {
      bands.push(bandOf(g, y, big));
      y += big + space;
    }
    if (opened.length) y += 8 - space;
    for (const l of listed) {
      lines.push({ ...l, y, h: lineH });
      y += lineH;
    }
    if (beam) {
      y += 6;
      sheaf = { y, h: beam, readers: calm };
      y += beam;
    }
  }
  const h = Math.max(height, y + 12 + FOOT);
  return { h, cols, scale, top: TOP, foot: h - FOOT, head: { y: TOP, h: head }, bands, gap, lines, sheaf };
}

// The width of a character of the labels, px.
const CHAR = 7.2;

/** The box of the label of a mark at `x`: to its right if it fits before now, else to its left, never over the names. */
export function flagBox(x: number, text: string, cols: Columns): { x: number; w: number } {
  const w = text.length * CHAR + 18;
  return { x: x + w + 8 < cols.a1 ? x : Math.max(cols.a0, x - w), w };
}

/** The box of the words of the gap, in the middle of it, kept within the plot. */
export function gapBox(from: number, to: number, text: string, cols: Columns): { x: number; w: number } {
  const w = text.length * CHAR + 14;
  return { x: Math.min(cols.a1 - w, Math.max(cols.a0, (from + to - w) / 2)), w };
}

/** The measure drawn nearest to column `col` of `cols` between `x0` and `x1`, and the interval it is of: a point is dated by the end
 * of its interval. Unix seconds; `x` places an age on the drawing. */
export function madeAt(points: { t: number; v: number }[], col: number, cols: number, x0: number, x1: number, now: number, x: (age: number) => number): { from: number; step: number; v: number } | null {
  const at = x0 + ((col + 0.5) / cols) * (x1 - x0);
  let i = -1;
  points.forEach((p, j) => {
    if (i < 0 || Math.abs(x(now - p.t) - at) < Math.abs(x(now - points[i].t) - at)) i = j;
  });
  if (i < 0) return null;
  const step = points.length > 1 ? (i ? points[i].t - points[i - 1].t : points[1].t - points[0].t) : 0;
  return { from: points[i].t - step, step, v: points[i].v };
}
