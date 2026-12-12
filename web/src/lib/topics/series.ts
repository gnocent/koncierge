// v34 D1 a14: which tiles of the map ask for their series, and in how many calls, pure. Only the tiles that draw a curve (tier `curve` or
// above) are read; the `grid` route takes 200 keys at most, so more are cut into packets. No DOM, no clock, no network.
import type { Tile } from './map';
import { atLeast } from './map';

/** What `grid` accepts of keys in one call (internal/clusters/grid.go, gridMaxKeys). */
export const GRID_MAX_KEYS = 200;

/** The topics whose tile draws a curve, once each, in the order of the tiles. */
export function visibleKeys(tiles: Tile[]): string[] {
  const seen = new Set<string>();
  for (const t of tiles) if (t.kind === 'topic' && atLeast(t.tier, 'curve')) seen.add(t.name);
  return [...seen];
}

/** The keys cut into packets of at most `size`. */
export function packets(keys: string[], size = GRID_MAX_KEYS): string[][] {
  const out: string[][] = [];
  for (let i = 0; i < keys.length; i += size) out.push(keys.slice(i, i + size));
  return out;
}
