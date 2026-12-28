// The list of consumer groups seen by size, in px: a tile a group, its surface the partitions; past what can be named, a tile a family with
// a square for each of its groups. Pure: no Svelte, no DOM, no clock. No sentence and no colour.
import type { BoardRow } from '../../lib/api/groups';
import { squarify } from '../../lib/treemap.ts';
import { isLate } from './plan.ts';

/** The groups that have a tile each. */
export const TILES = 48;

interface Box { x: number; y: number; w: number; h: number }
export type Tile = Box & { row: BoardRow };
export type Family = Box & {
  name: string;
  /** The late ones first, the oldest first. */
  rows: BoardRow[];
  partitions: number;
  late: number;
  /** The age of the oldest late one, ms; 0 when none is late. */
  worst: number;
  squares: { row: BoardRow; x: number; y: number; size: number }[];
};
export type Sizes = { kind: 'tiles'; tiles: Tile[] } | { kind: 'families'; families: Family[] };

/** What a group that has no partition, or whose count is unknown, still takes. */
const weight = (r: BoardRow) => Math.max(1, r.partitions ?? 0);
export const familyOf = (r: BoardRow) => r.family ?? r.name.split(/[.-]/)[0];

/** The margin around the drawing, what a tile gives up around itself to its neighbours, the head of a family above its squares. */
export const GAP = 2;
const EDGE = 14, HEAD = 72, SIDE = 14, MIN = 3, MAX = 34;

export function sizes({ rows, width, height }: { rows: BoardRow[]; width: number; height: number }): Sizes {
  const [w, h] = [width - 2 * EDGE, height - 2 * EDGE];
  const tiled = <T>(items: T[], value: (t: T) => number) =>
    squarify(items, value, w, h).map((t) => ({ item: t.item, x: EDGE + t.x, y: EDGE + t.y, w: t.w, h: t.h }));
  if (rows.length <= TILES) return { kind: 'tiles', tiles: tiled(rows, weight).map(({ item, ...box }) => ({ row: item, ...box })) };

  const by = new Map<string, BoardRow[]>();
  for (const r of rows) {
    const name = familyOf(r);
    by.has(name) ? by.get(name)!.push(r) : by.set(name, [r]);
  }
  const families = tiled([...by], ([, l]) => l.reduce((a, r) => a + weight(r), 0)).map(({ item: [name, list], ...box }): Family => {
    const late = list.filter(isLate);
    const order = [...list].sort((a, b) => Number(isLate(b)) - Number(isLate(a)) || (b.behind?.age ?? 0) - (a.behind?.age ?? 0));
    const room = [Math.max(1, box.w - 2 * SIDE), Math.max(1, box.h - HEAD - GAP * 4)];
    let size = MAX;
    while (size > MIN && Math.ceil(order.length / Math.max(1, Math.floor(room[0] / size))) * size > room[1]) size--;
    // Past the smallest square, a family keeps inside its tile: the last groups are not drawn smaller than that, but over one another.
    const cols = Math.max(1, Math.floor(room[0] / size)), lines = Math.ceil(order.length / cols);
    const pitch = Math.min(size, room[1] / lines);
    return {
      ...box,
      name,
      rows: order,
      partitions: list.reduce((a, r) => a + (r.partitions ?? 0), 0),
      late: late.length,
      worst: Math.max(0, ...late.map((r) => r.behind!.age!)),
      squares: order.map((row, i) => ({ row, x: box.x + SIDE + (i % cols) * size, y: box.y + HEAD + Math.floor(i / cols) * pitch, size: Math.max(1, Math.min(size - 2, pitch)) })),
    };
  });
  return { kind: 'families', families };
}
