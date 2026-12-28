// The geometry of the drawing of the Flow tab of a connector, on one topic: the chain of a sink, the line of a source. Pure: no Svelte, no
// DOM. The card is `width` × `height` px; the heads stand above TOP and the legend under `foot`.

export interface Box { x: number; y: number; w: number; h: number }

export const TOP = 36, GAP = 14, EDGE = 14;
const LEGEND = 46, NARROW = 1131, FOLD_H = 22, OUTER_H = 164;
/** The other readers that have a box of their own; the rest is one line. */
export const OTHERS_SHOWN = 3;
/** Under it, a reader says its name and how it is, without its two bars. */
export const FULL_H = 104;

function measures(width: number) {
  const spare = Math.max(0, width - NARROW);
  return { spare, of: (wide: number, narrow: number) => (width < NARROW ? narrow : wide) };
}

const column = (x: number, to: number, y: number, h: number): Box => ({ x, y, w: to - x, h });

/** `count` boxes of equal height, one over the other. */
function stack(x: number, to: number, y: number, h: number, count: number): Box[] {
  const each = (h - GAP * (count - 1)) / count;
  return Array.from({ length: count }, (_, i) => column(x, to, y + i * (each + GAP), each));
}

export interface ChainFrame {
  foot: number;
  writers: Box;
  topic: Box;
  /** The system outside, beside its own reader. */
  outer: Box;
  /** Its own first, then the others shown. */
  readers: Box[];
  /** Where each reader stands in the topic, in the order of `readers`. */
  lanes: Box[];
  /** The box that says nobody else reads; absent when another does. */
  alone?: Box;
  /** The line of the readers without a box; `hidden` counts them. */
  fold?: Box;
  hidden: number;
  /** The line of the dates of the topic. */
  axis: number;
}

/** A sink on one topic; `others` is how many other consumer groups read it. */
export function chainFrame(width: number, height: number, others: number): ChainFrame {
  const { spare, of } = measures(width);
  const p1 = EDGE + of(118, 108) + spare * 0.04, t0 = p1 + of(44, 28) + spare * 0.12, z1 = width - EDGE;
  const z0 = z1 - of(170, 146) - spare * 0.05, r1 = z0 - of(52, 32) - spare * 0.13, r0 = r1 - of(258, 232) - spare * 0.1;
  const t1 = r0 - of(78, 50) - spare * 0.16;
  const foot = height - LEGEND, axis = foot - 24;
  const shown = Math.min(others, OTHERS_SHOWN), hidden = others - shown;
  const first = (foot - TOP - GAP) * (others ? 0.56 : 0.6);
  const under = TOP + first + GAP;
  const rest = foot - under - (hidden ? FOLD_H + GAP : 0);
  const boxes = stack(r0, r1, under, rest, Math.max(1, shown));
  const readers = [column(r0, r1, TOP, first), ...(shown ? boxes : [])];
  const bx = t0 + 16, bw = t1 - t0 - 32;
  // Its own lane leaves the name of the topic above it, the last one the dates under it.
  const lanes = readers.map((b, i) => {
    const y = i ? b.y : TOP + 62;
    return column(bx, bx + bw, y, Math.min(b.y + b.h, axis - 10) - y);
  });
  return {
    foot, axis, readers, lanes, hidden,
    writers: column(EDGE, p1, TOP, foot - TOP),
    topic: column(t0, t1, TOP, foot - TOP),
    outer: column(z0, z1, TOP + Math.max(0, first - OUTER_H) / 2, Math.min(first, OUTER_H)),
    ...(shown ? {} : { alone: boxes[0] }),
    ...(hidden ? { fold: column(r0, r1, foot - FOLD_H, FOLD_H) } : {}),
  };
}

export interface SourceFrame {
  foot: number;
  outer: Box;
  connector: Box;
  topic: Box;
  /** One box a reader shown; a single one, to say that nobody reads, without any. */
  readers: Box[];
  fold?: Box;
  hidden: number;
}

/** A source on one topic; `count` is how many consumer groups read it. */
export function sourceFrame(width: number, height: number, count: number): SourceFrame {
  const { spare, of } = measures(width);
  const z1 = EDGE + of(172, 150) + spare * 0.05, c0 = z1 + of(56, 34) + spare * 0.15, c1 = c0 + of(236, 214) + spare * 0.1;
  const t0 = c1 + of(56, 34) + spare * 0.15, r1 = width - EDGE, r0 = r1 - of(220, 190) - spare * 0.08, t1 = r0 - of(84, 54) - spare * 0.15;
  const foot = height - LEGEND;
  const middle = (x: number, to: number) => column(x, to, (TOP + foot - OUTER_H) / 2, OUTER_H);
  const shown = Math.min(count, OTHERS_SHOWN), hidden = count - shown;
  return {
    foot, hidden,
    outer: middle(EDGE, z1),
    connector: middle(c0, c1),
    topic: column(t0, t1, TOP, foot - TOP),
    readers: shown > 1 ? stack(r0, r1, TOP, foot - TOP - (hidden ? FOLD_H + GAP : 0), shown) : [middle(r0, r1)],
    ...(hidden ? { fold: column(r0, r1, foot - FOLD_H, FOLD_H) } : {}),
  };
}

/** The topics that have a line of their own, and the other readers that have a box; the rest of each is one more. */
export const CROWD_TOPICS = 9, CROWD_OTHERS = 5;

export interface CrowdFrame {
  foot: number;
  writers: Box;
  topic: Box;
  outer: Box;
  /** A line a topic shown, then that of the folded ones. */
  rows: Box[];
  /** Its own reader. */
  own: Box;
  /** The boxes of the other readers shown. */
  others: Box[];
  fold?: Box;
  hidden: number;
}

/** A sink on several topics; `others` counts the other consumer groups that read them. */
export function crowdFrame(width: number, height: number, topics: number, others: number): CrowdFrame {
  const chain = chainFrame(width, height, 0);
  const { foot, writers, topic } = chain;
  const { x, w } = chain.readers[0];
  const lines = Math.min(topics, CROWD_TOPICS) + (topics > CROWD_TOPICS ? 1 : 0);
  const first = TOP + 56, each = (foot - 8 - first) / Math.max(1, lines);
  const rows = Array.from({ length: lines }, (_, i) => column(topic.x + 7, topic.x + topic.w - 7, first + i * each + 1, each - 2));
  const shown = Math.min(others, CROWD_OTHERS), hidden = others - shown;
  const own = column(x, x + w, TOP, Math.max(120, (foot - TOP) * 0.34));
  // The line that counts the others stands between its own reader and their boxes.
  const under = own.y + own.h + 26;
  const rest = foot - under - (hidden ? FOLD_H + 6 : 0);
  const tall = (rest - 6 * (shown - 1)) / Math.max(1, shown);
  return {
    foot, writers, topic, rows, own, hidden,
    outer: column(chain.outer.x, chain.outer.x + chain.outer.w, TOP + Math.max(0, own.h - OUTER_H) / 2, Math.min(own.h, OUTER_H)),
    others: Array.from({ length: shown }, (_, i) => column(x, x + w, under + i * (tall + 6), tall)),
    ...(hidden ? { fold: column(x, x + w, foot - FOLD_H, FOLD_H) } : {}),
  };
}

const HOUR = 3_600_000, DAY = 24 * HOUR;
const STEPS = [5 * 60_000, 15 * 60_000, HOUR / 2, HOUR, 2 * HOUR, 3 * HOUR, 6 * HOUR, 12 * HOUR, DAY, 2 * DAY, 5 * DAY, 7 * DAY, 14 * DAY, 30 * DAY, 90 * DAY, 365 * DAY];

/** Where the marks of the axis of a topic stand, as shares of its width from the oldest kept to now: seven days have one a day. */
export function axisMarks(retention: number): number[] {
  const step = retention === 7 * DAY ? DAY : (STEPS.find((s) => retention / s <= 8) ?? retention / 8);
  const marks = [0];
  for (let back = Math.floor((retention - 1) / step) * step; back >= 0; back -= step) marks.push(1 - back / retention);
  return marks;
}

/** A source on several topics: its lines say who reads each, so they take the room of the readers. */
export function sourceCrowdFrame(width: number, height: number, topics: number) {
  const { foot, outer, connector, topic } = sourceFrame(width, height, 0);
  const card = column(topic.x, width - EDGE, topic.y, topic.h);
  const lines = Math.min(topics, CROWD_TOPICS) + (topics > CROWD_TOPICS ? 1 : 0);
  const first = TOP + 56, each = (foot - 8 - first) / Math.max(1, lines);
  return { foot, outer, connector, topic: card, rows: Array.from({ length: lines }, (_, i) => column(card.x + 7, card.x + card.w - 7, first + i * each + 1, each - 2)) };
}
