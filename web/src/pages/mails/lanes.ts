// The geometry of the lanes of the mails: a row per recipient or genre on the line of time; beyond a crowd, those with something to look at
// keep their row and the others become a small cell each, with a box a day. Pure, in the units of the drawing. Every line is drawn once and
// inside the frame: what does not fit the height asked makes it taller.
import type { Item, Line } from './read.ts';

const DAY = 86_400_000;
const HOUR = 3_600_000;
/** Above the rows: the dates. */
export const TOP = 26;
export const ROW_MIN = 27;
const ROW_MAX = 74;
const CELL_MIN = 18;
const CELL_MAX = 30;
/** Beyond this many recipients, those with nothing to look at are folded into cells. */
export const FOLD = 14;
/** Beyond this many alerts on a row, they are counted in columns. */
const TOLD = 60;
const COLUMNS = 28;

export interface Box {
  x: number;
  w: number;
}
export interface Row {
  line: Line;
  y: number;
  h: number;
  /** The alerts: from the first to the last send; `late`: from the first to now. */
  bars: (Box & { item: Item; kind: 'sent' | 'late' | 'held' })[];
  /** The mails, at their centre; and the messages given up (approval, event), which no alert keeps. */
  mails: { x: number; item: Item }[];
  /** In place of the bars of the alerts sent, when they are too many to be told apart. */
  columns?: (Box & { n: number; share: number; at?: number })[];
}
export interface Cell extends Box {
  line: Line;
  y: number;
  h: number;
  /** `n: null`: not counted that day, which is not zero. */
  days: (Box & { at: number; n: number | null })[];
}
export interface Lanes {
  height: number;
  x0: number;
  x1: number;
  ticks: { x: number; at: number }[];
  /** The part of the line of time before the alerts were counted. */
  uncounted?: Box;
  rows: Row[];
  cells: Cell[];
}

export interface Input {
  lines: Line[];
  by: 'to' | 'genre';
  width: number;
  height: number;
  from: number;
  to: number;
  /** The offset of the zone of the reader at a moment (ms). */
  offset: (ms: number) => number;
  counted?: number;
  /** The alerts are not listed: each row then says what left day by day. */
  unlisted?: boolean;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

export function lanes({ lines, by, width, height, from, to, offset, counted, unlisted }: Input): Lanes {
  const wide = width >= 1300;
  const x0 = 14 + (wide ? 270 : 214) + 16;
  const x1 = width - 14 - (wide ? 136 : 112) - 12;
  const xOf = (at: number) => x0 + clamp((at - from) / (to - from), 0, 1) * (x1 - x0);

  const step = to - from <= DAY ? 3 * HOUR : to - from <= 7 * DAY ? DAY : 5 * DAY;
  const ticks: Lanes['ticks'] = [];
  for (let at = Math.ceil((from + offset(from)) / step) * step - offset(from); at < to; at += step) ticks.push({ x: xOf(at), at });

  const crowd = by === 'to' && lines.length > FOLD;
  // A cell says "everything left": what is held back or waits keeps its row.
  const look = (l: Line) => l.state !== 'ok' || l.held > 0 || l.waiting > 0;
  const named = crowd ? lines.filter(look) : lines;
  const folded = crowd ? lines.filter((l) => !look(l)) : [];

  const share = (height - TOP) / Math.max(1, named.length);
  const h = crowd ? clamp((height - TOP) * 0.075, ROW_MIN, 40) : clamp(share, ROW_MIN, ROW_MAX);
  const rows = named.map((line, i): Row => {
    const alerts = line.items.filter((it) => it.alert);
    const told = alerts.filter((it) => it.state === 'sent');
    const many = told.length > TOLD;
    const bars = alerts.filter((it) => !(many && it.state === 'sent')).map((item): Row['bars'][number] => {
      const kind = item.state === 'late' ? 'late' : item.state === 'held' ? 'held' : 'sent';
      const a = Math.min(x1 - 9, xOf(item.at));
      const b = kind === 'late' ? x1 : Math.max(a + 7, xOf(item.last));
      return { item, kind, x: a, w: b - a };
    });
    const row: Row = { line, y: TOP + i * h, h, bars, mails: line.items.filter((it) => it.mail || it.message).map((item) => ({ item, x: clamp(xOf(item.at), x0 + 11, x1 - 12) })) };
    if (many) {
      const n = new Array<number>(COLUMNS).fill(0);
      for (const it of told) n[clamp(Math.floor(((it.at - from) / (to - from)) * COLUMNS), 0, COLUMNS - 1)] += it.sent;
      const top = Math.max(1, ...n);
      const z = (x1 - x0) / COLUMNS;
      row.columns = n.map((v, k) => ({ x: x0 + k * z + 1, w: z - 2.5, n: v, share: v / top }));
    }
    if (unlisted && line.channel) {
      // The days of the channel count the messages written too, which have their envelope.
      const days = line.channel.days.map(([at, v]) => ({ at, n: v - line.items.filter((it) => it.mail && it.sent && it.at >= at && it.at < at + DAY).length })).filter((d) => d.n > 0);
      const top = Math.max(1, ...days.map((d) => d.n));
      row.columns = days.map((d) => ({ x: xOf(d.at) + 1, w: Math.max(2, xOf(d.at + DAY) - xOf(d.at) - 2.5), n: d.n, share: d.n / top, at: d.at }));
    }
    return row;
  });
  let bottom = TOP + named.length * h;

  const cells: Cell[] = [];
  if (folded.length) {
    const midnight = (ms: number) => Math.floor((ms + offset(ms)) / DAY) * DAY - offset(ms);
    const days: number[] = [];
    for (let at = midnight(from); at < to; at = midnight(at + 1.5 * DAY)) days.push(at);
    const cols = wide ? 4 : 5;
    const gap = wide ? 18 : 14;
    const cw = (width - 28 - gap * (cols - 1)) / cols;
    const per = Math.ceil(folded.length / cols);
    const top = bottom + 8 + 24; // the words over the cells
    const ch = clamp((height - top) / per, CELL_MIN, CELL_MAX);
    // Many days take room from the name, which the bubble says whole.
    const nw = cw * (days.length > 8 ? 0.35 : 0.52);
    const z = Math.min(26, (cw - nw - 34) / days.length);
    folded.forEach((line, i) => {
      const x = 14 + Math.floor(i / per) * (cw + gap);
      const n = days.map(() => 0);
      const sends: [number, number][] = line.channel?.days ?? line.items.map((it) => [it.at, it.sent]);
      // The last day that has started; what is older than the first one stands on it.
      for (const [at, v] of sends) n[Math.max(0, days.filter((d) => d <= at).length - 1)] += v;
      cells.push({
        line,
        x,
        w: cw,
        y: top + (i % per) * ch,
        h: ch,
        days: days.map((at, k) => ({ at, x: x + nw + k * z, w: z > 3 ? z - 1.5 : z, n: !n[k] && counted !== undefined && (days[k + 1] ?? to) <= counted ? null : n[k] })),
      });
    });
    bottom = top + per * ch;
  }

  const uncounted = counted !== undefined && counted > from ? { x: x0, w: xOf(counted) - x0 } : undefined;
  return { height: Math.max(height, bottom), x0, x1, ticks, uncounted, rows, cells };
}
