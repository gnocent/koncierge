// The geometry of the drawing of up to five channels: the gravities at the left, a ribbon from each to the door of each channel, a block per
// gravity, its reminders, and who receives. Pure, in the units of the drawing; what does not fit the height asked makes it taller.
import type { EventSeverity } from '../../../lib/api/alerts';
import { GRAVITIES, RANK, type Channel } from './read.ts';

/** Under this width the drawing takes its short words; under WIDTH_MIN it no longer shrinks and scrolls. */
export const NARROW = 1050;
export const WIDTH_MIN = 940;
/** A channel needs this to hold its three gates and what is said of its address. */
const ROW_MIN = 112;
const TOP = 34;
const GAP = 10;
const BARE = 30;
const UNDER = 8;
/** The alerts that wait, drawn one by one up to this. */
const WAITING = 6;
export const REMINDERS = [0, 300_000, 900_000, 3_600_000, 14_400_000];

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}
export type Point = [number, number];
/** `w` 0: nothing rang, a thin line. */
export interface Ribbon {
  from: Point;
  to: Point;
  w: number;
  gravity: EventSeverity;
  channel: string;
}
export interface Lane extends Rect {
  id: string;
  mid: number;
  down: boolean;
  /** `pass`: heard by the channel; `least`: its minimum. */
  gates: (Rect & { gravity: EventSeverity; pass: boolean; least: boolean })[];
  reminders: (Rect & { ms: number; on: boolean })[];
  /** Where the address is written. */
  to: Rect;
  /** What the channel carries from its gates on. */
  flat: Rect | null;
  /** The alerts that wait, and the way that is cut. */
  waiting: Rect[];
  cut: { x1: number; x2: number; y: number } | null;
}
export interface Frame {
  width: number;
  height: number;
  narrow: boolean;
  columns: { rings: number; channel: number; to: number };
  rings: (Rect & { gravity: EventSeverity })[];
  lanes: Lane[];
  ribbons: Ribbon[];
  /** The teams without a channel. */
  bare: Rect | null;
}

export const thickness = (n: number): number => (n ? Math.max(2.5, Math.min(30, n * 0.5)) : 0);

export function frame(channels: Channel[], o: { width: number; height: number; bare: boolean }): Frame {
  const width = Math.max(WIDTH_MIN, o.width);
  const narrow = width < NARROW;
  const by = (wide: number, short: number) => (narrow ? short : wide);
  const S0 = 14;
  const S1 = by(150, 140);
  const B0 = by(232, 190);
  const R1 = width - 14;
  const R0 = R1 - by(252, 238);
  const B1 = R0 - by(84, 58);
  const G0 = B0 + 14;
  const G1 = G0 + by(122, 110);
  const K0 = G1 + by(66, 34);
  const n = channels.length;
  const below = (o.bare ? BARE + GAP : 0) + UNDER;
  const h = Math.max(ROW_MIN, (o.height - TOP - below - GAP * (n - 1)) / Math.max(1, n));
  const end = TOP + n * h + GAP * (n - 1);
  const height = end + below;

  const sh = (end - TOP - 2 * GAP) / 3;
  const rings = GRAVITIES.map((gravity, j) => ({ gravity, x: S0, y: TOP + j * (sh + GAP), w: S1 - S0, h: sh }));
  const ribbons: Ribbon[] = [];
  /** By gravity, the doors its box sends a ribbon to. */
  const doors: { channel: string; to: Point; w: number }[][] = GRAVITIES.map(() => []);

  const lanes = channels.map((c, i): Lane => {
    const y = TOP + i * (h + GAP);
    const gy = y + 36;
    const gh = (h - 46) / 3;
    const mid = y + h - 26;
    const down = c.tone === 'bad';
    const hears = RANK[c.setting.min_severity];
    const wide = GRAVITIES.map((g) => thickness(c.alerts?.[g] ?? 0));
    const total = wide.reduce((s, w, j) => (j <= hears ? s + w : s), 0);
    let at = mid - total / 2;
    const gates = GRAVITIES.map((gravity, j) => {
      const top = gy + j * (gh + 2);
      const cy = top + gh / 2;
      const w = wide[j];
      const pass = j <= hears;
      doors[j].push({ channel: c.id, to: [pass ? G0 : B0, cy], w });
      if (w && pass) {
        ribbons.push({ from: [G1, cy], to: [K0 + 30, at + w / 2], w, gravity, channel: c.id });
        at += w;
      }
      return { gravity, pass, least: j === hears, x: G0, y: top, w: G1 - G0, h: gh };
    });
    const every = c.setting.reminder_ms;
    const offered = REMINDERS.includes(every) ? REMINDERS : [...REMINDERS, every].sort((a, b) => a - b);
    // The last block ends 12 px before the edge of the channel, whatever their number, and none covers the next one: the word before them
    // gives its room up when it is short.
    const bw = by(50, 45), pitch = by(54, 47);
    const kx = B1 - 12 - bw - (offered.length - 1) * pitch;
    const reminders = offered.map((ms, j) => ({ ms, on: ms === every, x: kx + j * pitch, y: gy, w: bw, h: 24 }));
    const shown = down ? Math.min(WAITING, c.waiting ?? 0) : 0;
    const till = down ? B1 - 30 - shown * 27 - 68 : R0;
    const thick = Math.max(4, total);
    return {
      id: c.id,
      x: B0,
      y,
      w: B1 - B0,
      h,
      mid,
      down,
      gates,
      reminders,
      to: { x: R0, y, w: R1 - R0, h },
      flat: total ? { x: K0 + 30, y: mid - thick / 2, w: till - K0 - 30, h: thick } : null,
      waiting: Array.from({ length: shown }, (_, q) => ({ x: B1 - 30 - q * 27, y: mid - 11, w: 24, h: 22 })),
      cut: down ? { x1: B1 + 2, x2: R0, y: mid } : null,
    };
  });

  // The ribbons of a gravity share the height of its box, one by one in the order of the channels.
  rings.forEach((box, j) => {
    const l = doors[j];
    const all = l.reduce((s, q) => s + Math.max(q.w, 6), 0) + 6 * (l.length - 1);
    let at = box.y + box.h / 2 - all / 2;
    for (const q of l) {
      ribbons.push({ from: [S1, at + Math.max(q.w, 6) / 2], to: q.to, w: q.w, gravity: box.gravity, channel: q.channel });
      at += Math.max(q.w, 6) + 6;
    }
  });

  return {
    width,
    height,
    narrow,
    columns: { rings: S0, channel: B0, to: R0 },
    rings,
    lanes,
    ribbons,
    bare: o.bare ? { x: B0, y: end + GAP, w: R1 - B0, h: BARE } : null,
  };
}

/** Beyond five channels, a line each. */
export const CROWD = 5;
const LINE_MIN = 24;
const LINE_MAX = 34;
const LINE_BARE = 26;
const PART = 2.5;

const fine = (n: number, h: number): number => (n ? Math.max(1.4, Math.min(h - 6, n * 0.12)) : 0);

/** Many channels: the door as three small blocks, the reminder under the hours written once above; what waits is told in words. */
export function crowd(channels: Channel[], o: { width: number; height: number; bare: boolean }): Frame {
  const width = Math.max(WIDTH_MIN, o.width);
  const narrow = width < NARROW;
  const by = (wide: number, short: number) => (narrow ? short : wide);
  const S0 = 14;
  const S1 = by(150, 140);
  const B0 = by(226, 186);
  const R1 = width - 14;
  const R0 = R1 - by(270, 236);
  const B1 = R0 - by(54, 34);
  const D = by(25, 23);
  const G0 = B0 + by(210, 142);
  const G1 = G0 + 3 * D;
  const n = channels.length;
  // One column per reminder in use anywhere: they are named once above all the lines.
  const offered = [...new Set([...REMINDERS, ...channels.map((c) => c.setting.reminder_ms)])].sort((a, b) => a - b);
  // A reminder of one's own adds a column: they all narrow rather than cover the door.
  const c5 = Math.min(by(45, 44), (B1 - 10 - G1) / offered.length);
  const K0 = B1 - 6 - offered.length * c5;
  const below = (o.bare ? LINE_BARE + 8 : 0) + UNDER;
  const pitch = Math.max(LINE_MIN, (o.height - TOP - below) / Math.max(1, n));
  const h = Math.min(LINE_MAX, pitch - 4);
  const end = TOP + n * pitch;
  const sh = (end - TOP - 2 * GAP) / 3;
  const rings = GRAVITIES.map((gravity, j) => ({ gravity, x: S0, y: TOP + j * (sh + GAP), w: S1 - S0, h: sh }));
  const ribbons: Ribbon[] = [];
  const doors: { channel: string; y: number; w: number }[][] = GRAVITIES.map(() => []);

  const lanes = channels.map((c, i): Lane => {
    const y = TOP + i * pitch + (pitch - h) / 2;
    const mid = y + h / 2;
    const down = c.tone === 'bad';
    const hears = RANK[c.setting.min_severity];
    const wide = GRAVITIES.map((g, j) => (j <= hears ? fine(c.alerts?.[g] ?? 0, h) : 0));
    const total = wide.reduce((s, w) => s + w, 0);
    let at = mid - total / 2;
    const gates = GRAVITIES.map((gravity, j) => {
      if (wide[j]) {
        doors[j].push({ channel: c.id, y: at + wide[j] / 2, w: wide[j] });
        at += wide[j];
      }
      return { gravity, pass: j <= hears, least: j === hears, x: G0 + j * D, y: mid - 10, w: D - 3, h: 20 };
    });
    const every = c.setting.reminder_ms;
    return {
      id: c.id,
      x: B0,
      y,
      w: B1 - B0,
      h,
      mid,
      down,
      gates,
      reminders: offered.map((ms, j) => ({ ms, on: ms === every, x: K0 + j * c5 + 1.5, y: mid - 9, w: c5 - 3, h: 18 })),
      to: { x: R0, y, w: R1 - R0, h },
      flat: total && K0 > G1 + 12 ? { x: G1 + 4, y: mid - total / 2, w: K0 - G1 - 8, h: total } : null,
      waiting: [],
      cut: down ? { x1: B1 + 2, x2: R0, y: mid } : null,
    };
  });

  rings.forEach((box, j) => {
    const l = doors[j];
    const all = l.reduce((s, q) => s + q.w + PART, -PART);
    // Too many to hold in the box: they all thin down alike.
    const k = Math.min(1, (box.h - 4) / Math.max(1, all));
    let at = box.y + box.h / 2 - (all * k) / 2;
    for (const q of l) {
      ribbons.push({ from: [S1, at + (q.w * k) / 2], to: [B0, q.y], w: q.w, gravity: box.gravity, channel: q.channel });
      at += (q.w + PART) * k;
    }
  });

  const height = end + below;
  return { width, height, narrow, columns: { rings: S0, channel: B0, to: R0 }, rings, lanes, ribbons, bare: o.bare ? { x: B0, y: end + 4, w: R1 - B0, h: LINE_BARE } : null };
}

export interface Nothing {
  width: number;
  height: number;
  narrow: boolean;
  rings: Rect[];
  /** `gravity`: its place among the gravities. */
  ribbons: { from: Point; to: Point; w: number; gravity: number }[];
  /** Where all of them stop. */
  stop: { x: number; y1: number; y2: number };
  places: Rect[];
  /** Left of what is to be had at hand, and its width. */
  fields: number;
  fieldWidth: number;
  seen: { x: number; w: number };
}

// What a place holds is 104 high.
const PLACE_MIN = 116;
const PLACE_MAX = 150;

/** No channel: the gravities at the left, what rings by each ribbon stopped, and three free places. `open`: the alerts going on, by gravity. */
export function nothing(open: number[], wanted: number, height = 0): Nothing {
  const width = Math.max(WIDTH_MIN, wanted);
  const narrow = width < NARROW;
  const by = (wide: number, short: number) => (narrow ? short : wide);
  const x = by(232, 190);
  const PLACE = Math.max(PLACE_MIN, Math.min(PLACE_MAX, (height - TOP - 2 * GAP - UNDER) / 3));
  const places = [0, 1, 2].map((i) => ({ x, y: TOP + i * (PLACE + GAP), w: width - 14 - x, h: PLACE }));
  const end = TOP + 3 * PLACE + 2 * GAP;
  const rings = [0, 1, 2].map((j) => ({ x: 14, y: places[j].y, w: by(136, 126), h: PLACE }));
  const stop = by(205, 172);
  const ribbons = open.flatMap((n, j) => {
    const from: Point = [rings[j].x + rings[j].w, rings[j].y + PLACE / 2];
    return n ? [{ from, to: [stop, (TOP + end) / 2 + (j - 1) * 18] as Point, w: Math.max(4, Math.min(30, n * 5)), gravity: j }] : [];
  });
  const fields = x + by(290, 246);
  const fieldWidth = by(236, 186);
  const seen = fields + fieldWidth + by(28, 18);
  return { width, height: end + UNDER, narrow, rings, ribbons, stop: { x: stop + 3, y1: TOP + 6, y2: end - 6 }, places, fields, fieldWidth, seen: { x: seen, w: width - 27 - seen } };
}
