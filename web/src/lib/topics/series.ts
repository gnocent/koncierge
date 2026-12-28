// The keys of a `grid` read, cut into calls: the route takes a bounded number of keys. Pure.

/** What `grid` accepts of keys in one call (internal/clusters/grid.go, gridMaxKeys). */
export const GRID_MAX_KEYS = 200;

/** The keys cut into packets of at most `size`. */
export function packets(keys: string[], size = GRID_MAX_KEYS): string[][] {
  const out: string[][] = [];
  for (let i = 0; i < keys.length; i += size) out.push(keys.slice(i, i + size));
  return out;
}
