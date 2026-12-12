// The map of the lag by partition, grouped by topic: a treemap of two levels. A frame per topic, a cell per partition in it; the area follows
// the weight (the read rate), the rules of the validated mockup bound what is drawn. Pure:
// nothing here reads the page, the component gives the weights and draws the boxes.
import { squarify } from './treemap.ts';

/** The least weight of a frame, as a share of the weight of all the topics: a topic that reads nothing stays a frame one can click. */
export const FRAME_FLOOR = 0.025;
/** The least weight of a cell, as a share of the weight of its topic. */
export const CELL_FLOOR = 0.015;
/** The weight of the cell that gathers the partitions left out, as a share of the weight of its topic, at least. */
export const MORE_FLOOR = 0.03;
/** At most this many frames, the topics left out being gathered in one. */
export const MAX_FRAMES = 30;
/** At most this many cells in a frame, the partitions left out being gathered in one. */
export const MAX_CELLS = 64;

export interface MapPart {
  partition: number;
  weight: number;
}
export interface MapTopic {
  topic: string;
  weight: number;
  parts: MapPart[];
}
export interface Cell {
  /** `more`: the partitions left out, gathered. */
  kind: 'part' | 'more';
  part?: MapPart;
  /** For `more`: how many partitions it gathers, and their weight. */
  n?: number;
  hidden?: MapPart[];
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface Frame {
  /** `rest`: the topics left out, gathered. */
  kind: 'topic' | 'rest';
  topic?: MapTopic;
  /** For `rest`: how many topics it gathers, and which. */
  n?: number;
  left?: MapTopic[];
  x: number;
  y: number;
  w: number;
  h: number;
  /** The height of the title, 0 when it does not fit and is left out. */
  head: number;
  cells: Cell[];
}

const sum = (xs: number[]) => xs.reduce((a, b) => a + b, 0);
const byWeight = <T extends { weight: number }>(a: T, b: T) => b.weight - a.weight;

/** The value of each item with its floor: the floor is a share of the total; when the total is nil, every item counts the same. */
export function floored(weights: number[], share: number): number[] {
  const total = sum(weights);
  return total > 0 ? weights.map((w) => Math.max(w, total * share)) : weights.map(() => 1);
}

/** The height of the title of a frame of this size: three lines at most, the name broken as it wraps; 0 when the frame is too small for it. */
export function headHeight(name: string, w: number, h: number): number {
  const perLine = Math.max(1, Math.floor((w - 14) / 6.9));
  const lines = Math.ceil(name.length / perLine);
  const height = 26 + 16 * lines;
  return w >= 60 && lines <= 3 && height <= h * 0.45 ? height : 0;
}

/** The cells of one topic in the box given: the biggest first, at most MAX_CELLS then one that gathers the others. */
export function layCells(parts: MapPart[], x: number, y: number, w: number, h: number): Cell[] {
  const sorted = [...parts].sort((a, b) => b.weight - a.weight || a.partition - b.partition);
  const shown = sorted.slice(0, MAX_CELLS);
  const hidden = sorted.slice(MAX_CELLS);
  const total = sum(parts.map((p) => p.weight));
  // The floor is a share of the weight of the whole topic, not of the cells drawn.
  const values = shown.map((p) => (total > 0 ? Math.max(p.weight, total * CELL_FLOOR) : 1));
  type Item = { part?: MapPart; hidden?: MapPart[]; v: number };
  const items: Item[] = shown.map((part, i) => ({ part, v: values[i] }));
  if (hidden.length) items.push({ hidden, v: total > 0 ? Math.max(sum(hidden.map((p) => p.weight)), total * MORE_FLOOR) : 1 });
  return squarify(items, (i) => i.v, w, h).map((t) => ({
    kind: t.item.hidden ? 'more' : 'part',
    part: t.item.part,
    n: t.item.hidden?.length,
    hidden: t.item.hidden,
    x: x + t.x,
    y: y + t.y,
    w: t.w,
    h: t.h,
  }));
}

/** The topics drawn as frames (the heaviest, MAX_FRAMES at most) and the ones gathered in the last frame. */
export function splitTopics(topics: MapTopic[]): { shown: MapTopic[]; left: MapTopic[] } {
  const sorted = [...topics].sort((a, b) => b.weight - a.weight || (a.topic < b.topic ? -1 : 1));
  return { shown: sorted.slice(0, MAX_FRAMES), left: sorted.slice(MAX_FRAMES) };
}

/** The whole map in a box of w × h: the frames (30 at most, then one that gathers the others), each with its cells in the room under its title. */
export function layMap(topics: MapTopic[], w: number, h: number): Frame[] {
  const { shown, left } = splitTopics(topics);
  const total = sum(topics.map((x) => x.weight));
  const values = floored([...shown.map((x) => x.weight), ...(left.length ? [sum(left.map((x) => x.weight))] : [])], FRAME_FLOOR);
  type Item = { topic?: MapTopic; left?: MapTopic[]; v: number };
  const items: Item[] = shown.map((topic, i) => ({ topic, v: values[i] }));
  if (left.length) items.push({ left, v: total > 0 ? values[shown.length] : 1 });
  const frames: Frame[] = [];
  for (const t of squarify(items, (i) => i.v, w, h)) {
    const frame: Frame = { kind: t.item.left ? 'rest' : 'topic', topic: t.item.topic, n: t.item.left?.length, left: t.item.left, x: t.x, y: t.y, w: t.w, h: t.h, head: 0, cells: [] };
    if (t.item.topic) {
      frame.head = headHeight(t.item.topic.topic, t.w, t.h);
      const [ix, iy, iw, ih] = [t.x + 3, t.y + (frame.head || 2), t.w - 6, t.h - (frame.head || 2) - 3];
      if (iw >= 4 && ih >= 4 && t.item.topic.parts.length) frame.cells = layCells(t.item.topic.parts, ix, iy, iw, ih);
    }
    frames.push(frame);
  }
  return frames;
}

const meanRead = (siblings: { rate?: number }[]): number | undefined => {
  const read = siblings.map((p) => p.rate ?? 0).filter((r) => r > 0);
  return read.length ? sum(read) / read.length : undefined;
};
const arrivalWith = (row: { rate?: number; lag?: number; net_rate?: number }, mean: () => number | undefined): number | undefined => {
  if ((row.rate ?? 0) > 0 || !((row.lag ?? 0) > 0)) return undefined;
  if ((row.net_rate ?? 0) > 0) return row.net_rate;
  return mean();
};

/** An estimate of what arrives on a partition the group no longer reads (read rate nil, lag waiting): what the crossing measured when it did
 *  (read + produced less read), else what its sibling partitions read on average. Undefined when neither is known. */
export function arrivalOf(row: { rate?: number; lag?: number; net_rate?: number }, siblings: { rate?: number }[]): number | undefined {
  return arrivalWith(row, () => meanRead(siblings));
}

/** The weight of a partition: what it reads; when it reads nothing yet lags, what arrives on it; else nothing (it keeps the floor). */
export const weightOf = (row: { rate?: number; lag?: number; net_rate?: number }, siblings: { rate?: number }[]): number => ((row.rate ?? 0) > 0 ? row.rate! : (arrivalOf(row, siblings) ?? 0));

/** The weights of all the partitions of a topic, in order; the mean of the siblings is computed once (not once per partition). */
export function weightsOf(rows: { rate?: number; lag?: number; net_rate?: number }[]): number[] {
  let mean: number | undefined;
  let done = false;
  const lazy = () => (done ? mean : ((done = true), (mean = meanRead(rows))));
  return rows.map((row) => ((row.rate ?? 0) > 0 ? row.rate! : (arrivalWith(row, lazy) ?? 0)));
}
