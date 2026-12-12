// v34 D1 a11: the placement of the map of the topics, pure: one zone per family, one surface per topic (area = the measure),
// the small surfaces of a family melt into « N others », and what a tile shows depends on the room it has. No DOM, no clock.
import type { TopicRow } from '../api/topics';

export type MapMeasure = 'size' | 'produced' | 'read' | 'lag';

/** What the placement needs of a topic; `value` is its measure (see `valueOf`). */
export interface MapItem {
  name: string;
  family: string;
  value: number;
  partitions: number;
  bytes: number;
}

/** The layers of colour of the map: the state (the edge of the tiles, no tint) and five tints. */
export const MAP_COLORS = ['throughput', 'lag', 'under_replicated', 'retention', 'unread'] as const;
export type MapColor = 'state' | (typeof MAP_COLORS)[number];

export const valueOf = (r: Pick<TopicRow, 'bytes' | 'rate' | 'read' | 'lag'>, m: MapMeasure): number =>
  Math.max(0, (m === 'size' ? r.bytes : m === 'produced' ? r.rate : m === 'read' ? r.read : r.lag) ?? 0);

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** What a topic tile shows, each tier adding to the one before: the name and a stroke; a curve; the partition pads and the readers; the retention gauge; the meta line and the note. */
export type Tier = 'name' | 'curve' | 'pads' | 'retention' | 'meta';
const TIERS: Tier[] = ['name', 'curve', 'pads', 'retention', 'meta'];
export const atLeast = (t: Tier, min: Tier): boolean => TIERS.indexOf(t) >= TIERS.indexOf(min);

export function tierOf(w: number, h: number): Tier {
  if (!(h >= 84 && w >= 120)) return 'name';
  if (!(h >= 96)) return 'curve';
  if (!(h >= 124 && w >= 150)) return 'pads';
  if (!(h >= 150)) return 'retention';
  return 'meta';
}

/** What the « N others » tile shows: the mini squares, the totals, the first names. */
export interface OthersContent {
  mini: boolean;
  totals: boolean;
  list: number;
}
export function othersContent(w: number, h: number, count: number): OthersContent {
  const room = Math.max(2, Math.floor((h - 70) / 16));
  const listed = h >= 100 && w >= 140;
  return { mini: h > 44, totals: h > 60, list: listed ? Math.min(room, count) : 0 };
}

export interface TopicTile extends Box {
  kind: 'topic';
  name: string;
  tier: Tier;
}
export interface OthersTile extends Box {
  kind: 'others';
  family: string;
  names: string[];
  partitions: number;
  bytes: number;
  content: OthersContent;
}
export type Tile = TopicTile | OthersTile;

export interface Zone extends Box {
  family: string;
  topics: number;
  partitions: number;
  bytes: number;
  /** The room under the family header: the tiles are placed in it, from (0, 0). */
  inner: { w: number; h: number };
  /** Where a click on its topics goes: `tiles` (a tile, or « N others » that filters the family), or `header` when the zone is too small for any tile and the header filters the family. */
  reach: 'tiles' | 'header';
  tiles: Tile[];
}

/** The level of a tile: a silent source says nothing sure (hatch), then trouble, then nobody reads. */
export const tileLevel = (faulty: boolean, unread: boolean, mute: boolean): 'mute' | 'bad' | 'warn' | 'ok' => (mute ? 'mute' : faulty ? 'bad' : unread ? 'warn' : 'ok');

export interface MapOptions {
  width: number;
  height: number;
  /** The family header, in the same unit as the size. */
  header?: number;
  /** A surface narrower than this or lower than that melts into the « N others » of its family. */
  minW?: number;
  minH?: number;
}

interface Cell {
  key: string;
  v: number;
}
interface Placed<T> extends Box {
  it: T;
}

/** Squarified treemap (Bruls et al.): the cells fill the box, area proportional to `v`, ties by key so the same input gives the same map. */
export function squarify<T extends Cell>(items: T[], W: number, H: number): Placed<T>[] {
  const out: Placed<T>[] = [];
  if (!items.length || W <= 0 || H <= 0) return out;
  const tot = items.reduce((a, b) => a + b.v, 0) || 1;
  const k = (W * H) / tot;
  const its = items.map((it) => ({ it, a: it.v * k })).sort((a, b) => b.a - a.a || (a.it.key < b.it.key ? -1 : 1));
  let x = 0, y = 0, w = W, h = H, row: typeof its = [];
  const worst = (r: typeof its, s: number) => {
    const sum = r.reduce((a, b) => a + b.a, 0);
    const mx = Math.max(...r.map((i) => i.a)), mn = Math.min(...r.map((i) => i.a));
    return Math.max((s * s * mx) / (sum * sum), (sum * sum) / (s * s * (mn || 1e-9)));
  };
  const lay = (r: typeof its) => {
    const sum = r.reduce((a, b) => a + b.a, 0);
    if (w >= h) {
      const rw = sum / h;
      let yy = y;
      for (const i of r) { out.push({ it: i.it, x, y: yy, w: rw, h: i.a / rw }); yy += i.a / rw; }
      x += rw; w -= rw;
    } else {
      const rh = sum / w;
      let xx = x;
      for (const i of r) { out.push({ it: i.it, x: xx, y, w: i.a / rh, h: rh }); xx += i.a / rh; }
      y += rh; h -= rh;
    }
  };
  for (const i of its) {
    const s = Math.min(w, h);
    if (!row.length || worst([...row, i], s) <= worst(row, s)) row.push(i);
    else { lay(row); row = [i]; }
  }
  if (row.length) lay(row);
  return out;
}

/** The map: families by the sum of their topics, topics by their measure (floored at 0.4 % of the total so a silent topic keeps a surface). Up to 3 passes melt the small surfaces of a family. */
/** The smallest side of a tile that can still be clicked, in pixels. */
const CLICK = 12;

export function placeMap(items: MapItem[], o: MapOptions): Zone[] {
  const HD = o.header ?? 22, minW = o.minW ?? 84, minH = o.minH ?? 30;
  if (!items.length) return [];
  const total = items.reduce((a, t) => a + t.value, 0) || 1;
  const floor = total * 0.004;
  const vv = (t: MapItem) => Math.max(t.value, floor);
  const byFamily = new Map<string, MapItem[]>();
  // Sorted by name first: the sums then do not depend on the order the rows came in.
  for (const t of [...items].sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))) byFamily.set(t.family, [...(byFamily.get(t.family) ?? []), t]);
  const fams = [...byFamily].map(([key, ts]) => ({ key, ts, v: ts.reduce((a, t) => a + vv(t), 0) }));
  return squarify(fams, o.width, o.height).map(({ it, ...z }) => {
    const iw = Math.max(0, z.w - 4), ih = Math.max(0, z.h - HD - 3);
    type Cellule = Cell & { topic?: MapItem; others?: MapItem[] };
    let cells: Cellule[] = it.ts.map((t) => ({ key: t.name, v: vv(t), topic: t }));
    let pos = squarify(cells, iw, ih);
    for (let pass = 0; pass < 3; pass++) {
      const small = pos.filter((r) => !r.it.others && (r.w < minW || r.h < minH));
      if (small.length < 2) break;
      const gone = new Set(small.map((r) => r.it.key));
      // One « others » tile per family: the one already made takes the new small tiles.
      const before = cells.find((c) => c.others)?.others ?? [];
      const rest = [...before, ...cells.filter((c) => gone.has(c.key)).map((c) => c.topic as MapItem)];
      cells = cells.filter((c) => !gone.has(c.key) && !c.others).concat([{ key: `￿${it.key}`, v: rest.reduce((a, t) => a + vv(t), 0), others: rest }]);
      pos = squarify(cells, iw, ih);
    }
    const tiles: Tile[] = pos.map(({ it: c, x, y, w, h }) => {
      if (c.others) {
        const names = c.others.map((t) => t.name).sort();
        return { kind: 'others', x, y, w, h, family: it.key, names, partitions: c.others.reduce((a, t) => a + t.partitions, 0), bytes: c.others.reduce((a, t) => a + t.bytes, 0), content: othersContent(w, h, names.length) };
      }
      return { kind: 'topic', x, y, w, h, name: c.key, tier: tierOf(w, h) };
    });
    // No tile big enough to be clicked (or none at all): the header is the way in, and the tiles are not drawn.
    // A small tile that can still be clicked stays: its name is in its bubble.
    const reach = tiles.some((t) => t.w >= CLICK && t.h >= CLICK) ? 'tiles' : 'header';
    return { family: it.key, x: z.x, y: z.y, w: z.w, h: z.h, topics: it.ts.length, partitions: it.ts.reduce((a, t) => a + t.partitions, 0), bytes: it.ts.reduce((a, t) => a + t.bytes, 0), inner: { w: iw, h: ih }, reach, tiles: reach === 'tiles' ? tiles : [] };
  });
}
