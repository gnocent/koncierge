// The numbers behind the bars of a plan (v34, lot G): pure functions, no instant read.

/** A written value as a number: an integer or a decimal, `-1` for "unlimited"; anything else (a word, a unit, a list) is not a quantity. */
export function numeric(text: string | number | null | undefined): number | null {
  if (typeof text === 'number') return Number.isFinite(text) ? text : null;
  if (typeof text !== 'string') return null;
  const s = text.trim();
  return /^-?\d+(\.\d+)?$/.test(s) ? Number(s) : null;
}

/** The scale of a plan whose rows share one unit: its largest value. `-1` (unlimited) and the absent values do not count. */
export function shared(values: ReadonlyArray<number | null | undefined>): number {
  let max = 0;
  for (const v of values) if (typeof v === 'number' && v > max) max = v;
  return max;
}

/** The widths of the two bars of a row, from 0 to 1. The scale is the row's own (its larger value) unless the plan gives its common one. `-1` (unlimited) is a full bar; an absent value and any other negative one (`-2`, « as the retention ») an empty one. */
export function pair(before: number | null, after: number | null, scale?: number): { before: number; after: number } {
  const own = shared([before, after]);
  const s = scale !== undefined && scale > 0 ? Math.max(scale, own) : own;
  const width = (v: number | null) => (v === null ? 0 : v === -1 ? 1 : v < 0 ? 0 : s > 0 ? Math.min(1, Math.max(0, v / s)) : 0);
  return { before: width(before), after: width(after) };
}

/** Nothing changes in a row: the same value, or the same text. */
export function same(before: string | number | null | undefined, after: string | number | null | undefined): boolean {
  const norm = (v: string | number | null | undefined) => (v === null || v === undefined ? null : String(v).trim());
  return norm(before) === norm(after);
}
