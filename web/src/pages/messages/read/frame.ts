// The geometry of the reader of messages, in px: the rail where each message stands at its true hour, the lines shown, the ribbons
// from one to the other, the places of the partitions and the columns that the width holds. Pure: the text is measured by the caller.

/** The height of a line, and of one that says something under itself. */
export const ROW = 26;
export const TALL = 43;
/** The head of the columns, and where the list begins and ends in the drawing. */
export const TOP = 82;
const FOOT = 40;
/** The line that says where a consumer group stands, between two messages. */
const MARK = 25;
/** Under this width the pieces are tighter; under the least one the list scrolls sideways. */
const NARROW = 1100;
const LEAST = 720;
const LEAST_READERS = 940;
/** A column is never wider; the least room between two names of partitions. */
const COLUMN = 190;
const NAMES = 34;

export type Measure = (text: string) => number;

export interface FrameMessage {
  timestamp: number;
  partition: number;
  offset: number;
  size: number;
  /** A line of two ranks: unreadable, or the chosen message of another form. */
  tall?: boolean;
}

export interface FrameColumn {
  name: string;
  head: string;
  /** What its lines say, « absent » included. */
  texts: string[];
  masked?: boolean;
  number?: boolean;
}

export interface Input {
  width: number;
  height: number;
  /** The newest first. */
  messages: FrameMessage[];
  /** The partitions of the topic, sorted. */
  partitions: number[];
  columns: FrameColumn[];
  /** The longest key. */
  key: string;
  /** How many consumer groups read the topic; null: not told (Données › Messages). At its left, on the tab of a topic, their boxes. */
  groups: number | null;
  /** How far the list is scrolled (px). */
  scroll?: number;
  /** The date (ms) of the bottom of the rail when the reading went further than its oldest message. */
  oldest?: number;
  /** Where a consumer group stands: before the first message of the partition that it has not read. */
  mark?: { partition: number; offset: number };
  /** The values are read as JSON text: one column of chips for the partitions, no bar for the size, no column of fields. */
  json?: boolean;
  /** The message unfolded under its line, and the height its text asks for. */
  open?: { i: number; h: number };
  measure: Measure;
}

export interface Line {
  /** The index of the message. */
  i: number;
  y: number;
  h: number;
  /** The height of what is unfolded under it, counted in `h`; 0: nothing. */
  open: number;
  /** The middle of its first rank. */
  c: number;
  /** Where it stands on the rail. */
  at: number;
  /** The centre of the chip of its partition. */
  lane: number;
}

export interface Frame {
  width: number;
  height: number;
  narrow: boolean;
  x: { rail0: number; rail1: number; time: number; lanes0: number; lanes1: number; read: number | null; size: number; key: number; columns: number; end: number };
  top: number;
  bottom: number;
  keyWidth: number;
  chip: number;
  /** Every message of the reading, by its place on the rail; `length` grows with its size. */
  rail: { y: number; length: number }[];
  /** The part of the rail that the lines shown come from. */
  shown: { y: number; h: number } | null;
  lines: Line[];
  /** The middle of the line of the consumer group. */
  mark: number | null;
  /** The partitions named at the head. */
  names: { partition: number; x: number }[];
  columns: { name: string; x: number; w: number; number: boolean }[];
  /** Where each line begins in the whole list, shown or not. */
  tops: number[];
  /** The height of the whole list, and how many messages are older than the last shown. */
  scrolls: number;
  older: number;
  /** The unfolded message and the height it was given. */
  open?: { i: number; h: number };
}

const r = (n: number) => Math.round(n * 10) / 10;

export function frameOf(input: Input): Frame {
  const { messages, partitions, groups, measure, scroll = 0 } = input;
  const panel = groups !== null && groups > 0;
  const width = Math.max(input.width, panel ? LEAST_READERS : LEAST);
  const height = input.height;
  const narrow = width < NARROW;
  const json = !!input.json;
  const brief = <T>(wide: T, tight: T) => (narrow ? tight : wide);
  const wide = Math.max(0, width - 1131);
  const boxes = panel ? brief(174, 160) : 0;
  const dx = panel ? boxes + brief(46, 34) : 0;
  const rail0 = 14 + dx;
  const rail1 = 54 + dx - (panel ? 8 : 0);
  const time = dx + (panel ? brief(134, 108) : brief(152, 122));
  const chip = partitions.length > 100 ? 38 : 30;
  const lanes0 = json ? time + brief(108, 90) : dx + (panel ? brief(238, 198) : brief(262, 212)) + wide * 0.04;
  const lanes1 = lanes0 + (json ? chip + 6 : (panel ? brief(168, 150) : brief(236, 190)) + wide * (panel ? 0.15 : 0.3));
  const read = groups ? lanes1 + 10 : null;
  const size = lanes1 + brief(64, 62) + (groups ? (groups > 9 ? 72 : 58) : 0);
  const key = size + (panel || json ? 14 : brief(64, 14));
  const keyWidth = Math.min(brief(140, 112), measure(input.key) + 18);
  const columns = key + keyWidth;
  const end = width - 14;
  const bottom = height - FOOT;

  const times = messages.map((m) => m.timestamp);
  const newest = times.length ? Math.max(...times) : 0;
  const last = input.oldest ?? (times.length ? Math.min(...times) : 0);
  const span = Math.max(1, newest - last);
  const body = bottom - TOP;
  const hourY = (t: number) => r(TOP + 8 + ((newest - t) / span) * (body - 16));
  const most = Math.max(1, ...messages.map((m) => m.size));

  const count = partitions.length;
  const each = (lanes1 - lanes0) / Math.max(1, count);
  const rank = new Map(partitions.map((p, i) => [p, i]));
  const place = (i: number) => r(json ? lanes0 + chip / 2 + 3 : Math.min(lanes1 - chip / 2, Math.max(lanes0 + chip / 2, lanes0 + (i + 0.5) * each)));

  // What is unfolded never takes more than half of what the list shows.
  const open = input.open && input.open.i >= 0 && input.open.i < messages.length ? { i: input.open.i, h: Math.min(input.open.h, Math.floor((bottom - TOP) / 2)) } : undefined;

  // The list from its head: a line is shown when it stands whole in the room, once scrolled; the unfolded one as soon as
  // a part of it is in the room.
  const lines: Line[] = [];
  let y = TOP;
  const tops: number[] = [];
  let mark: number | null = null;
  let marked = false;
  messages.forEach((m, i) => {
    if (input.mark && !marked && m.partition === input.mark.partition && m.offset < input.mark.offset) {
      marked = true;
      const c = y - scroll + MARK / 2;
      if (c - MARK / 2 >= TOP && c + MARK / 2 <= bottom) mark = r(c);
      y += MARK;
    }
    const under = open?.i === i ? open.h : 0;
    const h = (m.tall ? TALL : ROW) + under;
    const at = y - scroll;
    tops.push(y - TOP);
    if (under ? at < bottom && at + h > TOP : at >= TOP && at + h <= bottom) lines.push({ i, y: at, h, open: under, c: at + ROW / 2, at: hourY(m.timestamp), lane: place(rank.get(m.partition) ?? 0) });
    y += h;
  });

  // Names every so many partitions, far enough from each other.
  const every = Math.max(count > 100 ? 100 : count > 30 ? 8 : count > 12 ? brief(6, 8) : 3, 1);
  const names: Frame['names'] = [];
  for (let i = 0; !json && i < count; i += every) {
    // Not held off the edge as a chip is: the first name would push the next one out.
    const x = r(Math.min(lanes1 - 8, Math.max(lanes0 + 8, lanes0 + (i + 0.5) * each)));
    if (!names.length || x - names[names.length - 1].x >= NAMES) names.push({ partition: partitions[i], x });
  }

  // As many columns as the width holds, then what is left is shared between them.
  const cols: Frame['columns'] = [];
  let cx = columns;
  for (const c of json ? [] : input.columns) {
    const long = Math.max(measure(c.head), ...c.texts.map(measure));
    const w = Math.min(COLUMN, long + 15 + (c.masked ? 14 : 0));
    if (cx + w > end + 12) break;
    cols.push({ name: c.name, x: cx, w, number: !!c.number });
    cx += w;
  }
  const spare = cols.length ? Math.max(0, (end + 10 - cx) / cols.length) : 0;

  const first = lines[0];
  const bottomLine = lines[lines.length - 1];
  return {
    width, height, narrow,
    x: { rail0, rail1, time, lanes0: r(lanes0), lanes1: r(lanes1), read: read === null ? null : r(read), size: r(size), key: r(key), columns: r(columns), end },
    top: TOP, bottom, keyWidth, chip,
    rail: messages.map((m) => ({ y: hourY(m.timestamp), length: r(6 + 24 * Math.sqrt(m.size / most)) })),
    shown: first ? { y: r(first.at - 4), h: r(Math.max(12, bottomLine.at - first.at + 8)) } : null,
    lines, mark, names,
    columns: cols.map((c, i) => ({ ...c, x: r(c.x + i * spare), w: r(c.w + spare) })),
    tops,
    scrolls: y - TOP,
    older: bottomLine ? messages.length - 1 - bottomLine.i : 0,
    open,
  };
}

/** How far to scroll for a line to show whole: a few lines above it, fewer when the list is short. */
export function scrollOf(frame: Pick<Frame, 'tops' | 'top' | 'bottom' | 'open'>, i: number): number {
  const y = frame.tops[i] ?? 0;
  const h = TALL + (frame.open?.i === i ? frame.open.h : 0);
  return Math.max(0, y - 3 * ROW, y + h - (frame.bottom - frame.top));
}

/** The least move of the list, from `scroll`, that shows the unfolded line whole. */
export function revealOf(frame: Pick<Frame, 'tops' | 'top' | 'bottom' | 'open'>, i: number, scroll: number): number {
  const y = frame.tops[i] ?? 0;
  const h = TALL + (frame.open?.i === i ? frame.open.h : 0);
  return Math.min(y, Math.max(scroll, y + h - (frame.bottom - frame.top)));
}
