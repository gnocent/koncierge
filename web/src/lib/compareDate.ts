// The comparison of a whole drawing with an older date (`vs` in the address, ms): an hour ago, the day before, the week before, or a free
// date. The newer side is the last slice of 5 minutes that is finished, so that both sides are read alike.
import { COMPARES, type Compare } from './curveCompare.ts';

const HOUR = 3_600_000;
export const SLICE_MS = 300_000;
const BACK: Record<Compare, number> = { '1h': HOUR, '1d': 24 * HOUR, '1w': 7 * 24 * HOUR };

export type Dated = Compare | 'none' | 'other';

/** The start of the slice of an instant: the last one that is finished, when the instant is now. */
export const sliceOf = (ms: number): number => Math.floor(ms / SLICE_MS) * SLICE_MS;

/** Which block says the older date: one of the three when it is that far from the newer side, to a slice. */
export function datedOf(vs: number | undefined, recent: number): Dated {
  if (vs === undefined) return 'none';
  return COMPARES.find((c) => Math.abs(recent - vs - BACK[c]) <= SLICE_MS) ?? 'other';
}

/** The older date that a block writes; the free one opens on a date that no block says. */
export function dateOf(choice: Dated, recent: number): number | undefined {
  if (choice === 'none') return undefined;
  return choice === 'other' ? recent - BACK['1d'] - HOUR / 2 : recent - BACK[choice];
}

/** The older date once the newer side is read again at `recent`: a block stays an hour, a day or a week before it, a free date stays itself. */
export function again(vs: number, was: number, recent: number): number {
  const choice = datedOf(vs, was);
  return choice === 'other' ? vs : dateOf(choice, recent)!;
}
