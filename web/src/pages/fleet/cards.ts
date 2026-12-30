// The cards of the fleet: the biggest size that holds the whole fleet, then the sickest read clusters as cards and the others as tiles in
// their environment; what a card of a given size holds. Pure: no DOM, no Svelte; the widths of texts are not measured here.

/** The columns of each environment, so that the tallest one is as low as can be; none has more than it has clusters. */
export function columns(sizes: number[], total: number): number[] {
  const out = sizes.map(() => 1);
  for (let used = out.length; used < total; used++) {
    let k = -1;
    sizes.forEach((n, i) => {
      if (out[i] < n && (k < 0 || Math.ceil(n / out[i]) > Math.ceil(sizes[k] / out[k]))) k = i;
    });
    if (k < 0) break;
    out[k]++;
  }
  return out;
}

/** The names without what they all start with, up to a separator: `kafka-prod-par1` and `kafka-dev` give `prod-par1` and `dev`. */
export function shorten(names: string[]): string[] {
  if (names.length < 2) return names;
  let n = 0;
  while (names.every((s) => n < s.length && s[n] === names[0][n])) n++;
  const cut = Math.max(...['-', '_', '.'].map((c) => names[0].slice(0, n).lastIndexOf(c))) + 1;
  return names.map((s) => s.slice(cut) || s);
}

export type Size = 's' | 'm' | 'l';

/** The gap between cards, and the height and the gap of a tile. */
export const GAP = 8;
export const TILE = { h: 52, gap: 4 };
/** What the head of the tiles of an environment takes: its name and its count. */
const HEAD = 40;
/** The narrowest small card, for its words (`tight` in says.ts), and the highest one. */
const SMALL = 270;
const MOST = 186;
/** The width under which cards are small and the tiles two by two. */
const NARROW = 700;

export interface Layout {
  size: Size;
  /** Cards on a line. */
  per: number;
  /** The height of a card. */
  height: number;
  /** The fleet does not fit in cards of this size: the sickest are cards, the others tiles. */
  tiles: boolean;
}

/** The biggest card that holds `n` clusters in a drawing of `w` px by `h`; one cluster takes a big card, more width than height. For each
 *  size, the number of columns that keeps the card twice as wide as high with the fewest empty places. */
export function layout(n: number, w: number, h: number): Layout {
  const sizes: [Size, number, number, number][] = [['l', 470, 258, 340], ['m', 330, 178, 268], ['s', SMALL, 124, MOST]];
  if (n === 1) return w > 470 ? { size: 'l', per: 1, height: w < NARROW ? 340 : Math.min(h - 16, 380), tiles: false } : { size: 'm', per: 1, height: 230, tiles: false };
  if (w < NARROW) return { size: 's', per: Math.max(1, Math.floor((w + GAP) / (SMALL + GAP))), height: 136, tiles: n > 6 };
  for (const [size, min, least, most] of sizes) {
    let best: { score: number; per: number; height: number } | null = null;
    for (let per = Math.min(n, Math.floor((w + GAP) / (min + GAP))); per >= 1; per--) {
      const lines = Math.ceil(n / per);
      if (lines * (least + GAP) + 8 > h) break;
      const height = Math.min(most, (h - 8) / lines - GAP), width = (w - GAP * (per - 1)) / per;
      const score = Math.abs(Math.log(width / height / 2)) + (lines * per - n) / n;
      if (!best || score < best.score) best = { score, per, height };
    }
    if (best) return { size, per: best.per, height: best.height, tiles: false };
  }
  return { size: 's', per: Math.floor((w + GAP) / (SMALL + GAP)), height: sizes[2][2], tiles: true };
}

/** A cluster as the arrangement sees it. */
export interface Placed {
  id: string;
  /** `production`, `preproduction`, `development`, or anything else for none. */
  environment: string;
  /** Read: it has something to show in a card. */
  read: boolean;
  /** In red: the tiles wait while the cards of a narrow drawing are all red. */
  red: boolean;
}

/** In the order of their priority, as `CLUSTER_ENVIRONMENTS` of lib/api/home. */
const ENVIRONMENTS = ['production', 'backup', 'preproduction', 'qualification', 'integration', 'development', 'none'];

export interface Arrangement<C> {
  layout: Layout;
  cards: C[];
  /** By environment, in the order production, preproduction, development, none; the order received is kept in each. */
  tiles: { environment: string; clusters: C[]; cols: number }[];
  /** The width of a tile, and whether the environments are one above the other, the tiles two by two. */
  unit: number;
  stacked: boolean;
  /** The height of the whole drawing: when it is above `h` the drawing scrolls. */
  needs: number;
}

/** The environments in their order. */
function byEnvironment<C extends Placed>(list: C[]): { environment: string; clusters: C[] }[] {
  const out: { environment: string; clusters: C[] }[] = [];
  for (const c of list) {
    const env = c.environment || 'none';
    const g = out.find((x) => x.environment === env);
    if (g) g.clusters.push(c);
    else out.push({ environment: env, clusters: [c] });
  }
  const rank = (e: string) => (ENVIRONMENTS.includes(e) ? ENVIRONMENTS.indexOf(e) : ENVIRONMENTS.length - 1);
  return out.sort((a, b) => rank(a.environment) - rank(b.environment));
}

/** What the frames and the gaps of `k` environments take, in width. */
const frames = (k: number): number => GAP * (k - 1) + 8 * k;
/** The columns the tiles may take in all: twice the environments in a narrow drawing, else as many as leave 148 px to a tile, for its words. */
const totalColumns = (k: number, w: number): number => (w < NARROW ? k * 2 : Math.max(k, Math.floor((w - frames(k)) / 148)));

/** The height of the tiles of these environments. */
function tilesHeight(groups: { clusters: unknown[] }[], w: number): number {
  if (!groups.length) return 0;
  if (w < NARROW) return groups.reduce((a, g) => a + HEAD + Math.ceil(g.clusters.length / 2) * (TILE.h + TILE.gap), 0);
  const cols = columns(groups.map((g) => g.clusters.length), totalColumns(groups.length, w));
  return HEAD + Math.max(...groups.map((g, i) => Math.ceil(g.clusters.length / cols[i]))) * (TILE.h + TILE.gap);
}

/** The cards and the tiles of `list` (in the order received) in a drawing of `w` px by `h`. Cards go to the sickest of the clusters read,
 *  in the order received, as many lines as the tiles still fit under (a narrow drawing: as long as the lines are red); the others, the
 *  clusters not read among them, are tiles. */
export function arrange<C extends Placed>(list: C[], w: number, h: number): Arrangement<C> {
  const lay = layout(list.length || 1, w, h);
  const line = lay.height + GAP;
  const done = (cards: C[], rest: C[]): Arrangement<C> => {
    const groups = byEnvironment(rest);
    const under = tilesHeight(groups, w), lines = Math.ceil(cards.length / lay.per);
    // What the tiles leave goes to the cards: a second subject holds in them.
    const height = rest.length && w >= NARROW ? Math.max(lay.height, Math.min(MOST, (h - 4 - under) / lines - GAP)) : lay.height;
    const stacked = w < NARROW;
    const cols = stacked ? groups.map(() => 2) : columns(groups.map((g) => g.clusters.length), totalColumns(groups.length, w));
    const unit = stacked ? (w - 12) / 2 : Math.min(200, (w - frames(groups.length)) / (cols.reduce((a, b) => a + b, 0) || 1));
    return {
      layout: { ...lay, height },
      cards,
      tiles: groups.map((g, i) => ({ ...g, cols: cols[i] })),
      unit,
      stacked,
      needs: lines * (height + GAP) + under,
    };
  };
  if (!lay.tiles) return done(list, []);
  const first = [...list.filter((c) => c.read), ...list.filter((c) => !c.read)];
  const low = (lines: number) => list.filter((c) => !first.slice(0, lines * lay.per).includes(c));
  let lines = 1;
  while (lines * lay.per < list.length && (w < NARROW ? first.slice(0, (lines + 1) * lay.per).every((c) => c.red) : lines * line + line + tilesHeight(byEnvironment(low(lines + 1)), w) <= h - 4)) lines++;
  const cards = first.slice(0, lines * lay.per);
  return done(cards, list.filter((c) => !cards.includes(c)));
}

/** What a card of `w` by `h` holds, for its size. */
export interface Content {
  /** The diameter of the ring. */
  ring: number;
  /** The lines of points, their columns (two on a wide big card), and so the points written whole. */
  lines: number;
  columns: number;
  shown: number;
  /** The height of the curve of the day. */
  curve: number;
  /** The height left to the middle row, of ring and racks. */
  middle: number;
  low: boolean;
}

/** Under this height a small card is `low`: its margin and its lines are tighter. */
const LOW = 132;
/** What is fixed in a card, in height: the rest goes to the ring, the racks and the points. */
const FIXE: Record<Size | 'low', number> = { s: 71, m: 107, l: 151, low: 67 };
const CURVE: Record<Size, number> = { s: 20, m: 38, l: 46 };
const ROOM: Record<Size, number> = { s: 40, m: 58, l: 84 };
const RING: Record<Size, number> = { s: 56, m: 78, l: 112 };
/** The height of a line of points. */
export const LINE = 17;

/** `points` is the count of points the cluster has to say (none counts as one: the line that says there are none). */
export function content(size: Size, w: number, h: number, points: number): Content {
  const curve = size === 'l' ? Math.max(46, Math.min(104, 46 + (h - 300) * 0.55)) : CURVE[size];
  const grown = size === 'l' ? curve - 46 : 0;
  const cols = size === 'l' && w > 900 ? 2 : 1;
  const low = size === 's' && h < LOW, fixed = FIXE[low ? 'low' : size];
  const most = { s: 2, m: 3, l: cols > 1 ? 4 : 3 }[size];
  const lines = Math.max(1, Math.min(most, Math.ceil((points || 1) / cols), Math.floor((h - fixed - grown - ROOM[size]) / LINE)));
  const middle = h - fixed - grown - LINE * lines;
  return { ring: Math.min(RING[size], middle), lines, columns: cols, shown: lines * cols, curve, middle, low };
}
