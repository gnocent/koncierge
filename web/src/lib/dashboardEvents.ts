// The layout of the form events (the frise of the cluster): five lanes, always the five, over a window of 24 h, 7 days or 15 days. Pure:
// the sizes come in, the shapes come out (what lasts is a segment, an instant is a diamond, marks too close are a numbered pile), and the
// drawing is BlockEvents.svelte. Nothing here reads the clock: the window is the one the server gave, the time zone is a parameter.
import type { DashboardEvents } from './api/dashboard.ts';
import type { ChronicleItem } from './api/chronicle.ts';
import { markKind, PILE_PX, type MarkKind } from './marks.ts';

export type EventsLaneKey = DashboardEvents['lanes'][number]['key'];

/** The five lanes, in the order they are drawn. */
export const EVENTS_LANES: EventsLaneKey[] = ['alerts', 'brokers', 'topics', 'operations', 'notes'];

/** The genre of what has no mark kind (a hole of the collection, an unknown source). */
export type EventsGenre = MarkKind | 'other';

/** `mini` (6x2): pictograms and marks, no label; `default`; `maxi`. */
export type EventsMode = 'mini' | 'default' | 'maxi';

/** A bar `bar`, a stop of a broker (hatched) `stop`, a hole of the collection (hatched) `gap`. */
export type SegmentLook = 'bar' | 'stop' | 'gap';

export interface EventsSize {
  /** Pixels of the body. */
  width: number;
  height: number;
  /** Cells of the grid. */
  cols: number;
  rows: number;
}

export interface EventsSegment {
  item: ChronicleItem;
  genre: EventsGenre;
  look: SegmentLook;
  /** Pixels; x1 >= x0, and the segment is at least MIN_BAR wide. */
  x0: number;
  x1: number;
  /** The sub-row among the segments that overlap, and how many rows the lane has. */
  row: number;
  /** Cut by the window on the left / on the right (an ongoing item runs to the right edge). */
  cutLeft: boolean;
  cutRight: boolean;
  /** Drawn as a real segment: wider than MIN_BAR before the widening. A shorter one is drawn as a pastille, its length is noise. */
  wide: boolean;
}

export interface EventsInstant {
  item: ChronicleItem;
  genre: EventsGenre;
  x: number;
}

/** Marks that lie less than PILE_PX apart: numbered, the list is for the tip. */
export interface EventsPile {
  x: number;
  genre: EventsGenre;
  items: ChronicleItem[];
}

export interface EventsLane {
  key: EventsLaneKey;
  y: number;
  h: number;
  rows: number;
  segments: EventsSegment[];
  instants: EventsInstant[];
  piles: EventsPile[];
}

export interface EventsTick {
  at: number;
  x: number;
  /** `hour` for the window of 24 h, `day` for the others. */
  kind: 'hour' | 'day';
}

export interface EventsLayout {
  mode: EventsMode;
  /** No lane has an item: the five lanes stay, the phrase says it. */
  empty: boolean;
  /** The scale: from x0 to x1, pixels. */
  x0: number;
  x1: number;
  lanes: EventsLane[];
  ticks: EventsTick[];
  /** The graduations have their texts. */
  timed: boolean;
  /** The line of the graduations' texts. */
  axisY: number;
}

export const HOUR = 3_600_000;
export const DAY = 24 * HOUR;
/** The least width of a bar, so that a short one still shows. */
export const MIN_BAR = 8;
/** Half the width of a diamond. */
export const DIAMOND = 7;

const TOP = 2;
const LANE_GAP = 4;
const AXIS = 20;
/** Under this height the line of the graduations is not drawn. */
const AXIS_FROM = 100;
const AXIS_MINI = 0;
const RIGHT = 8;
/** The height of a lane with nothing in it, when others have something. */
const THIN = 22;
const BAR = 18;

const pos = (n: number) => (Number.isFinite(n) && n > 0 ? n : 0);

/** The mode from the cells of the block: 6x2 is mini, 12x4 and more is maxi, the rest is the default. */
export function eventsMode(cols: number, rows: number): EventsMode {
  if (rows < 3 || cols < 7) return 'mini';
  return cols >= 12 && rows >= 4 ? 'maxi' : 'default';
}

/** The genre of an element. */
export const genreOf = (it: ChronicleItem): EventsGenre => markKind(it) ?? 'other';

const fmts = new Map<string, Intl.DateTimeFormat>();

/** Minutes east of UTC of a zone at an instant: a fixed number of minutes, or an IANA zone (`Europe/Paris`) whose rule changes with the date. */
export function zoneOffset(ms: number, zone: number | string): number {
  if (typeof zone === 'number') return Number.isFinite(zone) ? zone : 0;
  let f = fmts.get(zone);
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' });
    fmts.set(zone, f);
  }
  const p: Record<string, number> = {};
  for (const x of f.formatToParts(ms)) if (x.type !== 'literal') p[x.type] = Number(x.value);
  return (Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - Math.floor(ms / 1000) * 1000) / 60_000;
}

/**
 * The round graduations of a window (ms), in a time zone (see zoneOffset): every 6 h over 24 h, each local midnight over 7 days, every 3 days
 * over 15. The local hour is worked out graduation by graduation, so that a change of hour inside the window moves nothing off midnight.
 */
export function eventsTicks(from: number, to: number, zone: number | string): { at: number; kind: 'hour' | 'day' }[] {
  if (!(to > from)) return [];
  const span = to - from;
  const hours = span <= 36 * HOUR;
  const step = hours ? 6 * HOUR : span <= 10 * DAY ? DAY : 3 * DAY;
  const out: { at: number; kind: 'hour' | 'day' }[] = [];
  const first = Math.ceil((from + zoneOffset(from, zone) * 60_000) / step);
  for (let k = first, n = 0; n < 400; k++, n++) {
    const local = k * step;
    // A local time to an instant: the offset is that of the instant found, so one more turn settles it near a change of hour.
    let at = local - zoneOffset(local - zoneOffset(local, zone) * 60_000, zone) * 60_000;
    at = local - zoneOffset(at, zone) * 60_000;
    if (at > to) break;
    if (at >= from) out.push({ at, kind: hours ? 'hour' : 'day' });
  }
  return out;
}

/** The pixels a graduation text needs (a date or an hour, 12 px), a gap included. */
export const TICK_PX = 46;
/** The room kept at the right of the axis for « maint. » (now). */
export const NOW_PX = 60;

/** One graduation in N so that the texts do not touch: those nearer than `minGap` px are dropped, and those that would cover the room right of `limit`. */
export function thinTicks<T extends { x: number }>(ticks: T[], minGap: number, limit: number): T[] {
  const out: T[] = [];
  for (const t of ticks) {
    if (t.x > limit) break;
    if (out.length && t.x - out[out.length - 1].x < minGap) continue;
    out.push(t);
  }
  return out;
}

/** The name of the window for a phrase: `24h`, `7d` or `15d`. */
export const windowOf = (from: number, to: number): '24h' | '7d' | '15d' => (to - from <= 36 * HOUR ? '24h' : to - from <= 10 * DAY ? '7d' : '15d');

/** The rule of an alert episode of the rules of the operators (`rule_crossed:<name>`), or ''. */
export function ruleOf(it: ChronicleItem): string {
  return it.source === 'episode' && it.type?.startsWith('rule_crossed:') ? it.type.slice('rule_crossed:'.length) : '';
}

/** The segment of an item, in ms, bounded to the window; null when it is an instant or outside the window. */
function spanOf(it: ChronicleItem, from: number, to: number): { lo: number; hi: number; look: SegmentLook; cutLeft: boolean; cutRight: boolean } | null {
  const down = it.type === 'broker_restarted' && typeof it.details?.down_ms === 'number' ? it.details.down_ms : 0;
  let lo = 0;
  let hi = it.ts;
  let look: SegmentLook = it.source === 'gap' || it.relation === 'gap' ? 'gap' : 'bar';
  if (down > 0) {
    lo = it.ts - down;
    look = 'stop';
  } else if (it.ts_lo && it.ts_lo > 0 && it.ts_lo < it.ts) lo = it.ts_lo;
  if (it.ongoing) {
    lo = lo || it.ts;
    hi = to;
  }
  if (!lo) return null;
  if (hi < from || lo > to) return null;
  return { lo: Math.max(lo, from), hi: Math.min(hi, to), look, cutLeft: lo < from, cutRight: hi > to || it.ongoing === true };
}

/** The sub-rows of overlapping segments (at most three): a segment goes on the first row where it does not touch the last one. */
function rowsOf(segs: EventsSegment[]): number {
  const ends: number[] = [];
  for (const s of segs) {
    let r = ends.findIndex((e) => s.x0 >= e);
    if (r < 0) r = ends.length < 3 ? ends.length : 2;
    ends[r] = Math.max(ends[r] ?? 0, s.x1);
    s.row = r;
  }
  return Math.max(1, ends.length);
}

/** The whole layout of the frise. Sizes never go negative, whatever the room. */
export function layoutEvents(ev: DashboardEvents, size: EventsSize, zone: number | string = 0): EventsLayout {
  const mode = eventsMode(size.cols, size.rows);
  const width = pos(size.width);
  const height = pos(size.height);
  const x0 = Math.min(width < 360 ? 34 : 112, width);
  const x1 = Math.max(x0, width - RIGHT);
  const span = ev.to - ev.from;
  const xOf = (ms: number) => (span > 0 ? x0 + Math.min(1, Math.max(0, (ms - ev.from) / span)) * (x1 - x0) : x0);
  // The hours are written whenever the block can spare their line, the small one included.
  const timed = height >= AXIS_FROM;
  const axis = timed ? AXIS : AXIS_MINI;
  const lh = Math.max(0, (height - TOP - axis - LANE_GAP * (EVENTS_LANES.length - 1)) / EVENTS_LANES.length);
  const byKey = new Map(ev.lanes.map((l) => [l.key, l.items]));

  const lanes = EVENTS_LANES.map((key, i): EventsLane => {
    const items = byKey.get(key) ?? [];
    const segments: EventsSegment[] = [];
    const marks: { item: ChronicleItem; at: number; key: string }[] = [];
    items.forEach((it, n) => {
      if (it.ts < ev.from && !it.ts_lo && !it.ongoing) return;
      const s = spanOf(it, ev.from, ev.to);
      if (s) {
        // A short segment keeps MIN_BAR to be seen and clicked: it grows to the right, and to the left against the right edge.
        const b = Math.max(xOf(s.hi), Math.min(xOf(s.lo) + MIN_BAR, x1));
        const a = Math.max(x0, Math.min(xOf(s.lo), b - MIN_BAR));
        segments.push({ item: it, genre: genreOf(it), look: s.look, x0: a, x1: Math.max(a, b), row: 0, cutLeft: s.cutLeft, cutRight: s.cutRight, wide: xOf(s.hi) - xOf(s.lo) > MIN_BAR });
      } else if (it.ts >= ev.from && it.ts <= ev.to) {
        marks.push({ item: it, at: it.ts, key: it.key ?? `${key}:${n}` });
      }
    });
    segments.sort((a, b) => a.x0 - b.x0 || a.x1 - b.x1);
    const rows = rowsOf(segments);
    // The marks are in time order for the layout; a pile of one is a diamond.
    marks.sort((a, b) => a.at - b.at || (a.key < b.key ? -1 : 1));
    const piles = pilesOf(marks, xOf);
    const instants: EventsInstant[] = [];
    const heaps: EventsPile[] = [];
    for (const p of piles) {
      if (p.items.length === 1) instants.push({ item: p.items[0], genre: genreOf(p.items[0]), x: p.x });
      else heaps.push({ x: p.x, genre: sameGenre(p.items.map(genreOf)), items: p.items });
    }
    // Several short facts at one time are one mark with their number, not one bar a row.
    const short = segments.filter((s) => s.x1 - s.x0 <= 3 * MIN_BAR && s.look === 'bar');
    for (const p of pilesOf(short.map((s) => ({ item: s.item, at: s.x0 })), (x) => x)) {
      if (p.items.length < 2) continue;
      heaps.push({ x: Math.max(x0 + 13, Math.min(x1 - 13, p.x)), genre: sameGenre(p.items.map(genreOf)), items: p.items });
      for (const it of p.items) segments.splice(segments.findIndex((s) => s.item === it), 1);
    }
    return { key, y: TOP + i * (lh + LANE_GAP), h: lh, rows: rowsOf(segments), segments, instants, piles: heaps };
  });
  // An empty lane stays thin and gives its room to the others.
  const bare = (l: EventsLane) => !l.segments.length && !l.instants.length && !l.piles.length;
  const thin = lanes.filter(bare).length;
  if (thin && thin < lanes.length) {
    const slim = Math.min(THIN, lh);
    const tall = lh + (thin * (lh - slim)) / (lanes.length - thin);
    let y = TOP;
    for (const l of lanes) {
      l.h = bare(l) ? slim : tall;
      l.y = y;
      y += l.h + LANE_GAP;
    }
  }

  return {
    mode,
    empty: lanes.every((l) => !l.segments.length && !l.instants.length && !l.piles.length),
    x0,
    x1,
    lanes,
    ticks: thinTicks(
      eventsTicks(ev.from, ev.to, zone).map((t) => ({ ...t, x: xOf(t.at) })),
      TICK_PX,
      timed ? x1 - NOW_PX : Infinity,
    ),
    timed,
    axisY: Math.max(0, height - (timed ? 6 : 0)),
  };
}

/**
 * Marks sorted by time in piles: a mark joins the pile of the one before it when it lies less than PILE_PX from it. This is `layout` of
 * lib/ribbon.ts for instants; it is not imported because ribbon.ts is not loadable by the unit tests (its imports have no extension).
 */
function pilesOf(marks: { item: ChronicleItem; at: number }[], xOf: (ms: number) => number): { x: number; items: ChronicleItem[] }[] {
  const piles: { x: number; items: ChronicleItem[] }[] = [];
  let last = -Infinity;
  for (const m of marks) {
    const x = xOf(m.at);
    const top = piles[piles.length - 1];
    if (top && x - last < PILE_PX) top.items.push(m.item);
    else piles.push({ x, items: [m.item] });
    last = x;
  }
  return piles;
}

/** The genre of a pile: the one all its marks share, otherwise neutral. */
function sameGenre(g: EventsGenre[]): EventsGenre {
  return g.every((x) => x === g[0]) ? g[0] : 'other';
}

/** The height and the top (relative to the lane) of a segment on its row. */
export function barBox(lane: Pick<EventsLane, 'h' | 'rows'>, row: number): { y: number; h: number } {
  const h = Math.max(0, Math.min(BAR, lane.rows > 1 ? (lane.h - 8) / lane.rows : BAR, lane.h));
  const total = h * lane.rows + (lane.rows - 1) * 2;
  return { y: Math.max(0, (lane.h - total) / 2) + row * (h + 2), h };
}

export type LabelSide = 'inside' | 'right' | 'left' | 'none';

export interface LabelShape {
  x0: number;
  x1: number;
  /** The width of the text, px. */
  w: number;
  /** A bar may hold its label; a diamond or a pile may not. */
  bar: boolean;
}

const LABEL_PAD = 6;

/** A label cut to fit is kept only from this width: below it, the label is left out. */
const LABEL_MIN = 80;

export interface LabelRoom {
  side: LabelSide;
  /** The width the text may take, px: the text's own `w` when it fits whole, less when it is to be cut. */
  room: number;
}

/**
 * The place of the labels of a lane, in the order of the shapes: inside a bar if the text fits, else to its right, else to its left, else cut to
 * the room on the right or on the left (at least LABEL_MIN px), else none. A label never leaves [minX, maxX]. A label placed outside takes the
 * room it needs: a later one may not overlap it nor any shape of the lane.
 */
export function placeLabelsRoom(shapes: LabelShape[], minX: number, maxX: number): LabelRoom[] {
  const taken: [number, number][] = shapes.map((s) => [s.x0, s.x1]);
  const free = (a: number, b: number, self: number) => a >= minX && b <= maxX && taken.every(([p, q], k) => k === self || b <= p || a >= q);
  // The widest free stretch next to a shape, on one side: from its edge to the nearest other shape or to the limit.
  const roomRight = (s: LabelShape, i: number) => Math.min(maxX, ...taken.filter(([p], k) => k !== i && p >= s.x1).map(([p]) => p)) - (s.x1 + LABEL_PAD);
  const roomLeft = (s: LabelShape, i: number) => s.x0 - LABEL_PAD - Math.max(minX, ...taken.filter(([, q], k) => k !== i && q <= s.x0).map(([, q]) => q));
  const out: LabelRoom[] = [];
  shapes.forEach((s, i) => {
    const w = pos(s.w);
    if (w <= 0) return out.push({ side: 'none', room: 0 });
    if (s.bar && s.x1 - s.x0 - 2 * LABEL_PAD >= w) return out.push({ side: 'inside', room: w });
    const right: [number, number] = [s.x1 + LABEL_PAD, s.x1 + LABEL_PAD + w];
    if (free(right[0], right[1], i)) {
      taken.push(right);
      return out.push({ side: 'right', room: w });
    }
    const left: [number, number] = [s.x0 - LABEL_PAD - w, s.x0 - LABEL_PAD];
    if (free(left[0], left[1], i)) {
      taken.push(left);
      return out.push({ side: 'left', room: w });
    }
    const rr = roomRight(s, i);
    const rl = roomLeft(s, i);
    if (rr >= LABEL_MIN && rr >= rl) {
      taken.push([s.x1 + LABEL_PAD, s.x1 + LABEL_PAD + rr]);
      return out.push({ side: 'right', room: rr });
    }
    if (rl >= LABEL_MIN) {
      taken.push([s.x0 - LABEL_PAD - rl, s.x0 - LABEL_PAD]);
      return out.push({ side: 'left', room: rl });
    }
    out.push({ side: 'none', room: 0 });
  });
  return out;
}

/** The height of a line of label, px, and the margin kept between a label and the edge of its lane. */
export const LABEL_H = 14;
export const LABEL_MARGIN = 2;
/** The least gap, px, between two labels of a lane that share a line. */
const LABEL_GAP = 4;

export interface LabelSpot {
  /** The stretch the text covers, px. */
  a: number;
  b: number;
  /** The middle of its line, px, from the shape it names. */
  y: number;
  /** False when the label has no side (not drawn). */
  shown: boolean;
}

/**
 * The line of each label of a lane (laneY, laneH: its top and height), in priority order: the middle of the line is kept within the lane,
 * LABEL_MARGIN from each edge; a label that would touch an earlier one moves up or down by one line if the lane has the room, else it is left out
 * (its mark and its tip stay).
 */
export function settleLabels(spots: LabelSpot[], laneY: number, laneH: number): { y: number; shown: boolean }[] {
  const lo = laneY + LABEL_MARGIN + LABEL_H / 2;
  const hi = laneY + laneH - LABEL_MARGIN - LABEL_H / 2;
  const placed: { a: number; b: number; y: number }[] = [];
  return spots.map((s) => {
    if (!s.shown) return { y: s.y, shown: false };
    const base = hi < lo ? laneY + laneH / 2 : Math.min(hi, Math.max(lo, s.y));
    const cands = hi < lo ? [base] : [base, base + LABEL_H, base - LABEL_H].filter((y) => y >= lo && y <= hi);
    const y = cands.find((c) => placed.every((p) => s.b + LABEL_GAP <= p.a || s.a >= p.b + LABEL_GAP || Math.abs(p.y - c) >= LABEL_H));
    if (y === undefined) return { y: base, shown: false };
    placed.push({ a: s.a, b: s.b, y });
    return { y, shown: true };
  });
}

/** The side of each label (see placeLabelsRoom); a label that is to be cut still says `right` or `left`. */
export const placeLabels = (shapes: LabelShape[], minX: number, maxX: number): LabelSide[] => placeLabelsRoom(shapes, minX, maxX).map((r) => r.side);

/** The words of a tip: the screen gives them (the dictionaries and the formats are not loadable by the unit tests). */
export interface TipWords {
  /** The name in clear of an element: its object and what happened to it. */
  name: (it: ChronicleItem) => string;
  /** A date, ms. */
  time: (ms: number) => string;
  /** A length, ms. */
  dur: (ms: number) => string;
  /** The word for what is not over. */
  ongoing: string;
  /** « and N others ». */
  more: (n: number) => string;
}

/** What lasts: the start of an element and its length in ms (0 for an instant); the stop of a broker lasts `down_ms` before its date. */
export function itemSpanOf(it: ChronicleItem): { start: number; ms: number } {
  const down = it.type === 'broker_restarted' && typeof it.details?.down_ms === 'number' ? it.details.down_ms : 0;
  const start = down > 0 ? it.ts - down : it.ts_lo && it.ts_lo > 0 && it.ts_lo < it.ts ? it.ts_lo : it.ts;
  return { start, ms: it.ongoing ? 0 : Math.max(0, it.ts - start) };
}

/** The tip of a segment or of a diamond: its name, its start, and its length (« ongoing » when it is not over). */
export function tipOf(it: ChronicleItem, w: TipWords): string {
  const { start, ms } = itemSpanOf(it);
  const parts = [w.name(it), w.time(start)];
  if (it.ongoing) parts.push(w.ongoing);
  else if (ms > 0) parts.push(w.dur(ms));
  return parts.join(' · ');
}

/** What a label of a bar adds to its name: the length of the episode (« 1 d 2 h »), « ongoing » when it is not over, nothing for an instant. */
export function lengthWord(it: ChronicleItem, w: Pick<TipWords, 'dur' | 'ongoing'>): string {
  if (it.ongoing) return w.ongoing;
  const { ms } = itemSpanOf(it);
  return ms > 0 ? w.dur(ms) : '';
}

/** How many lines of a pile a tip lists before « and N others ». */
export const PILE_TIP_LINES = 6;

/** The tip of a pile: one line per element (date, name), at most `max`, then « and N others ». */
export function pileTipOf(items: ChronicleItem[], w: TipWords, max = PILE_TIP_LINES): string {
  const lines = items.slice(0, max).map((it) => `${w.time(itemSpanOf(it).start)} · ${w.name(it)}`);
  if (items.length > max) lines.push(w.more(items.length - max));
  return lines.join('\n');
}

/** The date a click on a mark asks Activity for (`before`): that of the earliest of its elements. */
export const markDate = (items: ChronicleItem[]): number => Math.min(...items.map((it) => it.ts));
