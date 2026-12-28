// Whether there is something to align between the consumer groups of a topic. Pure.

/** `alone`: fewer than two have a position, so only a transfer is left. `close`: under a minute apart. `unknown`: the gap is not known. */
export type AlignOff = 'alone' | 'close' | 'unknown';

const APART_MS = 60_000;

/** `placed`: the readers with a position; `spread_ms` and `undated_readers` as served with them. null: there is something to align. */
export function alignOff(placed: number, spread_ms: number | undefined, undated_readers: number | undefined): AlignOff | null {
  if (placed < 2) return 'alone';
  if (spread_ms !== undefined && spread_ms >= APART_MS) return null;
  return spread_ms === undefined || undated_readers ? 'unknown' : 'close';
}
