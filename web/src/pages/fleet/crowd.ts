// Six clusters and more: up to nine, one card each; from ten on, the sickest as cards and the others as tiles in their environment.
// Pure: no DOM, the list comes in the order of the server, the sickest first.

export interface Member {
  id: string;
  environment: string;
  ill: boolean;
}

export interface Crowd<C> {
  cards: C[];
  /** The others, by environment in the order they first come; empty below ten. */
  tiles: { environment: string; clusters: C[] }[];
}

/** `per` is the cards of one line: `lines` lines of the sick ones at most, one line at least. */
export function split<C extends Member>(list: C[], per: number, lines = 2): Crowd<C> {
  const cards = list.length <= 9 ? list : list.slice(0, Math.min(per * lines, Math.max(per, list.filter((c) => c.ill).length)));
  const tiles: Crowd<C>['tiles'] = [];
  for (const c of list.slice(cards.length)) {
    const group = tiles.find((g) => g.environment === c.environment);
    if (group) group.clusters.push(c);
    else tiles.push({ environment: c.environment, clusters: [c] });
  }
  return { cards, tiles };
}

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

export const GAP = 9;
const TOP = 8, HEAD = 30, BETWEEN = 4, BOTTOM = 6;
const CARD = { min: 122, max: 190 }, TILE = { min: 56, max: 74, widest: 200 };
const LINE = 17;

/** The cards of one line in a drawing of `w` px. */
export const perLine = (w: number): number => (w > 1300 ? 4 : w >= 760 ? 3 : 2);

export interface Grid {
  cardW: number;
  cardH: number;
  /** Where the environments start, their columns, the width of a column, the rows of the tallest and the height of a tile. */
  top: number;
  cols: number[];
  unit: number;
  deep: number;
  tileH: number;
  /** The least height of the drawing: the card scrolls past its own. */
  needs: number;
}

/** The cards and the tiles share the height `h`: the cards first, then the tiles. `sizes`: the clusters of each environment, none below ten. */
export function grid(cards: number, sizes: number[], w: number, h: number): Grid {
  const per = perLine(w);
  const lines = Math.ceil(cards / per);
  const cardW = (w - 28 - GAP * (per - 1)) / per;
  const clamp = (v: number, { min, max }: { min: number; max: number }) => Math.max(min, Math.min(max, v));
  if (!sizes.length) {
    const cardH = clamp((h - TOP - GAP * (lines - 1) - BOTTOM) / lines, CARD);
    return { cardW, cardH, top: 0, cols: [], unit: 0, deep: 0, tileH: 0, needs: TOP + lines * (CARD.min + GAP) };
  }
  const unitOf = (cols: number[]) => (w - 28 - GAP * (cols.length - 1) - 14 * cols.length) / cols.reduce((a, b) => a + b, 0);
  const deepOf = (cols: number[]) => Math.max(...sizes.map((n, i) => Math.ceil(n / cols[i])));
  const total = Math.max(w > 1300 ? 12 : w >= 760 ? 9 : 4, sizes.length);
  let cols = columns(sizes, total);
  const fixed = TOP + BETWEEN + HEAD + BOTTOM;
  const needs = fixed + lines * (CARD.min + GAP) + deepOf(cols) * TILE.min;
  // Room left under tall cards: fewer and wider columns, so that the tiles take it.
  for (let n = total - 1; n >= sizes.length; n--) {
    const fewer = columns(sizes, n);
    if (unitOf(fewer) > TILE.widest || fixed + lines * (CARD.max + GAP) + deepOf(fewer) * TILE.min > h) continue;
    if (deepOf(fewer) > deepOf(cols)) cols = fewer;
  }
  const deep = deepOf(cols);
  const cardH = clamp((h - fixed - deep * TILE.min) / lines - GAP, CARD);
  const tileH = clamp((h - fixed - lines * (cardH + GAP)) / deep, TILE);
  return { cardW, cardH, top: TOP + lines * (cardH + GAP) + BETWEEN, cols, unit: Math.min(TILE.widest, unitOf(cols)), deep, tileH, needs };
}

/** The lines of sick clusters in cards: two, more on a drawing so tall that every card is at its full height and the tiles still hold. */
export function rows<C extends Member>(list: C[], w: number, h: number): number {
  const per = perLine(w);
  for (let n = 2; ; n++) {
    const { cards, tiles } = split(list, per, n + 1);
    if (cards.length <= per * n || grid(cards.length, tiles.map((g) => g.clusters.length), w, h).cardH < CARD.max) return n;
  }
}

/** Inside a card: the drawing of the cluster on the left with its two ribbons, the words on its right, between the name and the band.
 * A narrow card gives its words a larger part. */
export function inside(x: number, y: number, w: number, h: number) {
  const flow = Math.min(34, w * 0.09), topo = w * (w < 340 ? 0.32 : 0.36), height = h - 56;
  const xIn = x + 8, xTopo = xIn + flow, xOut = xTopo + topo, xEnd = xOut + flow * 0.8;
  const textX = xEnd + 8;
  return { xIn, xTopo, xOut, xEnd, mid: y + 34 + height / 2, height, textX, textW: x + w - 8 - textX, textY: y + 45, room: h - 52, line: LINE };
}

/** A phrase on `lines` lines of `avail` px at most, the last one cut with « … » when the rest does not fit. */
export function fold(text: string, avail: number, lines: number, wide: (s: string) => number): string[] {
  const words = text.split(/\s+/);
  const out: string[] = [];
  let i = 0;
  while (i < words.length && out.length < lines) {
    let line = words[i++];
    while (i < words.length && wide(`${line} ${words[i]}`) <= avail) line = `${line} ${words[i++]}`;
    if (out.length === lines - 1 && i < words.length) line = `${line} ${words.slice(i).join(' ')}`;
    if (wide(line) > avail) {
      while (line.length > 1 && wide(`${line}…`) > avail) line = line.slice(0, -1).trimEnd();
      line = `${line}…`;
    }
    out.push(line);
  }
  return out;
}

/** The space between two points. */
export const APART = 3;

/** How many of the entries, `sizes` in lines, are written whole in the `room` px left under the first point. The last line is kept for
 * the rate, or for « + n » when not all of them fit. */
export function told(room: number, sizes: number[], rate: boolean): number {
  const height = (n: number) => n * LINE + APART;
  const count = (free: number) => {
    let n = 0;
    for (let used = 0; n < sizes.length && (used += height(sizes[n])) <= free; n++);
    return n;
  };
  const all = count(room - (rate ? LINE : 0));
  return rate || all === sizes.length ? all : count(room - LINE);
}
