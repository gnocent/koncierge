// The place of the rows of the forms that draw time (heat, partitions, deviation, horizon): the name at the left, the time in the middle,
// the value of today at the right in its own column, the hours at the bottom. Pure: the widths of the texts are given.

export type RowsBox = { x0: number; x1: number; nameW: number; valueW: number; showValue: boolean; showMore: boolean };

const GAP_TEXT = 8;

/** `name`, `value`, `more`: the widest of each, in px. The name is cut beyond 30 % of the block, the addition to the value goes first. */
export function rowColumns(w: number, name: number, value: number, more: number, small: boolean): RowsBox {
  const nameW = Math.max(0, Math.min(Math.ceil(name), Math.round(w * (small ? 0.25 : 0.3)), 240));
  const showValue = value > 0 && w >= 220;
  const showMore = showValue && more > 0 && value + more + GAP_TEXT <= w * 0.3;
  const valueW = showValue ? Math.ceil(value + (showMore ? more : 0)) : 0;
  const x0 = nameW + GAP_TEXT;
  return { x0, x1: Math.max(x0 + 1, w - (valueW ? valueW + GAP_TEXT : 1)), nameW, valueW, showValue, showMore };
}

export const medianOf = (values: (number | null | undefined)[]): number | undefined => {
  const a = values.filter((v): v is number => v !== null && v !== undefined).sort((x, y) => x - y);
  if (!a.length) return undefined;
  return a.length % 2 ? a[(a.length - 1) / 2] : (a[a.length / 2 - 1] + a[a.length / 2]) / 2;
};

export const lastKnown = (values: (number | null | undefined)[]): { i: number; v: number } | undefined => {
  for (let i = values.length - 1; i >= 0; i--) {
    const v = values[i];
    if (v !== null && v !== undefined) return { i, v };
  }
  return undefined;
};

/** The last measure when it still stands for « now »: none behind more than two empty columns. */
export const current = (values: (number | null | undefined)[]): { i: number; v: number } | undefined => {
  const at = lastKnown(values);
  return at && values.length - 1 - at.i <= 2 ? at : undefined;
};

/** Twice the reference or more; without a positive reference there is no ratio. */
export const twice = (v: number, ref: number | undefined): boolean => ref !== undefined && ref > 0 && v >= 2 * ref;

/** A value against the usual of its row: within 10 % of it, «n times» from twice, else the share above or below. Without a usual to
 *  divide by there is nothing to say. */
export type Shift = { kind: 'same' } | { kind: 'times' | 'above' | 'below'; n: number };

export function usualShift(v: number, habit: number | undefined): Shift | undefined {
  if (habit === undefined) return undefined;
  if (habit === 0) return v === 0 ? { kind: 'same' } : undefined;
  const gap = (v - habit) / Math.abs(habit);
  if (Math.abs(gap) < 0.1) return { kind: 'same' };
  if (habit > 0 && v >= 2 * habit) return { kind: 'times', n: Math.round((v / habit) * 10) / 10 };
  return { kind: gap > 0 ? 'above' : 'below', n: Math.round(Math.abs(gap) * 100) };
}

export type Gap = {
  /** 1: the bar goes up, -1: down, 0: within the usual, nothing is drawn. */
  side: -1 | 0 | 1;
  /** The distance to the usual (the middle of its range), as a share of it. */
  share: number;
  /** Twice the usual, or half of it. */
  far: boolean;
};

/** What a cell of the deviation can say: no measure, a measure with no usual range to hold it against, or both. */
export const cellKind = (c: { v: number | null; lo: number | null; hi: number | null }): 'unmeasured' | 'nousual' | 'known' =>
  c.v == null ? 'unmeasured' : c.lo == null || c.hi == null ? 'nousual' : 'known';

export function usualGap(c: { v: number | null; lo: number | null; hi: number | null; s: string }): Gap {
  if (c.v == null || c.lo == null || c.hi == null || (c.s !== 'above' && c.s !== 'below')) return { side: 0, share: 0, far: false };
  const usual = (c.lo + c.hi) / 2;
  const side = c.s === 'above' ? 1 : -1;
  // From a usual of nothing, anything above is past twice.
  if (!(usual > 0)) return { side, share: 1, far: side > 0 && usual === 0 };
  return { side, share: Math.abs(c.v - usual) / usual, far: c.v >= 2 * usual || c.v <= usual / 2 };
}

/** The rows of the deviation from the widest gap to the usual to the narrowest; equals keep their order. */
export function widestFirst(gaps: Gap[][]): number[] {
  const widest = gaps.map((g) => Math.max(0, ...g.map((c) => c.share)));
  return widest.map((_, i) => i).sort((a, b) => widest[b] - widest[a] || a - b);
}

export type Weights = {
  n: number;
  min: number;
  max: number;
  median: number;
  /** The heaviest when it is twice the median or more, and how many others are too. */
  heavy?: { i: number; times: number; others: number };
};

/** What the foot of the partitions says of their values of today. */
export function weigh(values: (number | undefined)[]): Weights | undefined {
  const known = values.flatMap((v, i) => (v === undefined ? [] : [{ v, i }]));
  if (!known.length) return undefined;
  const median = medianOf(known.map((k) => k.v)) as number;
  const sorted = [...known].sort((a, b) => b.v - a.v);
  const min = sorted[sorted.length - 1].v;
  const max = sorted[0].v;
  const over = sorted.filter((k) => twice(k.v, median));
  return {
    n: known.length,
    min,
    max,
    median,
    heavy: over.length ? { i: over[0].i, times: over[0].v / median, others: over.length - 1 } : undefined,
  };
}

/** When a range groups several partitions, its value is theirs together: the size of the ranges, and the bounds of the ranges
 * of today among those given, the last one, shorter, left out of the minimum. Undefined when each range is one partition. */
export function grouped(ranges: { first: number; last: number }[], now: (number | undefined)[], among = ranges.map((_, i) => i)): { k: number; min: number; max: number } | undefined {
  const len = (i: number) => ranges[i].last - ranges[i].first + 1;
  const k = Math.max(0, ...ranges.map((_, i) => len(i)));
  if (k < 2) return undefined;
  const known = among.filter((i) => now[i] !== undefined);
  if (!known.length) return undefined;
  const whole = known.filter((i) => len(i) === k);
  return { k, min: Math.min(...(whole.length ? whole : known).map((i) => now[i]!)), max: Math.max(...known.map((i) => now[i]!)) };
}
