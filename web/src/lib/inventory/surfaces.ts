// The surfaces of the maps of Topics and Families: true, but for two exceptions that the drawing says. The one that takes more than
// half is cut to `cap` of the drawing, the smallest are enlarged to `least`, enough to be read. Pure: no Svelte, no DOM.
import { squarify } from '../treemap.ts';

export interface Scaled<T> {
  item: T;
  /** The share of the drawing, relative to the other tiles. */
  v: number;
  cut: boolean;
  small: boolean;
}

export interface Scale<T> {
  tiles: Scaled<T>[];
  /** How many times its drawn surface the cut one would take if it were true; 1 without a cut. */
  times: number;
  /** How many were enlarged. */
  small: number;
}

export interface ScaleOptions {
  /** null: nothing is cut. */
  cap?: number | null;
  least?: number;
}

export function scale<T>(items: T[], value: (t: T) => number, options: ScaleOptions = {}): Scale<T> {
  // With many tiles 3.5 % each would not leave room: they would all be equal.
  const { cap = 0.4, least = Math.min(0.035, 0.5 / Math.max(1, items.length)) } = options;
  const sum = (l: T[]) => l.reduce((a, x) => a + value(x), 0);
  const total = sum(items) || 1;
  const top = items.reduce<T | undefined>((a, x) => (a === undefined || value(x) > value(a) ? x : a), undefined);
  const cut = cap !== null && items.length > 2 && value(top!) / total > 0.5 ? top : undefined;
  const others = items.filter((x) => x !== cut);
  const room = cut === undefined ? 1 : 1 - cap!;
  const small = new Set<T>();
  let k = 0;
  for (;;) {
    const free = others.filter((x) => !small.has(x));
    k = (room - small.size * least) / (sum(free) || 1);
    const more = free.filter((x) => value(x) * k < least);
    if (!more.length) break;
    more.forEach((x) => small.add(x));
  }
  return {
    tiles: items.map((item) => (item === cut ? { item, v: cap!, cut: true, small: false } : { item, v: small.has(item) ? least : value(item) * k, cut: false, small: small.has(item) })),
    times: cut === undefined ? 1 : (value(cut) * k) / cap!,
    small: small.size,
  };
}

export type Placed<T> = Scaled<T> & { x: number; y: number; w: number; h: number };

/** The tiles in a rectangle. The cut one comes first, on the left or on top, whatever the others weigh. */
export function pave<T>(tiles: Scaled<T>[], x: number, y: number, width: number, height: number): Placed<T>[] {
  const cut = tiles.find((t) => t.cut);
  const total = tiles.reduce((a, t) => a + t.v, 0);
  const out: Placed<T>[] = [];
  if (cut && total > 0) {
    const wide = width >= height;
    const side = (wide ? width : height) * (cut.v / total);
    out.push({ ...cut, x, y, w: wide ? side : width, h: wide ? height : side });
    if (wide) [x, width] = [x + side, width - side];
    else [y, height] = [y + side, height - side];
  }
  for (const q of squarify(tiles.filter((t) => t !== cut), (t) => t.v, width, height)) out.push({ ...q.item, x: x + q.x, y: y + q.y, w: q.w, h: q.h });
  return out;
}
