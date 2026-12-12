// v34 P1 a11: the mini-curve of the blades (the tiles of the map) on screen, as pure data (no clock, no store, no rune: the spec plays it outside the browser).
// One read of the series for all the blades that are visible (`grid`, many keys), never one per blade: this module says which keys to ask and how to put the
// answer back by broker. The series is what a broker takes in, estimated from the partitions it leads (`broker_est`), which every cluster has.

/** The kind of series of the mini-curve. */
export const CURVE_KIND = 'broker_est' as const;
/** Most keys of one read of `grid`. */
export const CURVE_KEYS = 200;

/** The key of the series of one broker. */
export const curveKey = (id: number) => `${id}|bytes_in`;

/** The keys to ask for the blades that are visible: once each, in order, cut in reads of at most `CURVE_KEYS`. */
export function curveReads(visible: Iterable<number>): string[][] {
  const keys = [...new Set(visible)].sort((a, b) => a - b).map(curveKey);
  const out: string[][] = [];
  for (let i = 0; i < keys.length; i += CURVE_KEYS) out.push(keys.slice(i, i + CURVE_KEYS));
  return out;
}

/** The answer of the reads, by broker: a broker whose series is absent, or has no measure at all, has no curve (`null`), never an error. */
export function curvesByBroker(ids: Iterable<number>, rows: { key: string; cells: (number | null)[] }[]): Map<number, (number | null)[] | null> {
  const byKey = new Map(rows.map((r) => [r.key, r.cells]));
  const out = new Map<number, (number | null)[] | null>();
  for (const id of ids) {
    const cells = byKey.get(curveKey(id));
    out.set(id, cells && cells.some((v) => v !== null) ? cells : null);
  }
  return out;
}

/** The blades still to read: the visible ones that no read has answered yet for this view (a cluster, a date, a window). */
export const missing = (visible: Iterable<number>, known: { has(id: number): boolean }): number[] => [...new Set(visible)].filter((id) => !known.has(id));
