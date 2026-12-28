// The crowd of the drawing of the teams: a tile per team, its surface by what it owns, and a square per object. The squares are as large
// as all of them hold at once; those late come first. Pure.
import { pave, scale } from '../../lib/inventory/surfaces.ts';
import type { Objects } from './bands.ts';

const LARGEST = 16;
const SMALLEST = 3;
const GAP = 2;
/** What an object weighs beside its square, so a team with nothing still has a tile. */
const BASE = 24;

/** « À jour » asks for every lag of the team read, and for a channel. */
export const upToDate = (o: { late?: number; lag_unknown?: number; channels?: string[] } | undefined): boolean => !!o && !o.late && !o.lag_unknown && !!o.channels?.length;

export type Square = 'late' | 'group' | 'topic';

export interface Tile {
  /** Empty for what no team owns. */
  team: string;
  x: number;
  y: number;
  w: number;
  h: number;
  topics: number;
  groups: number;
  /** The oldest delay of its late consumer groups, s; absent when none is late. */
  age?: number;
  /** Where its squares start, and how many by line. */
  sx: number;
  sy: number;
  cols: number;
  /** Those that hold: all of them, unless the smallest squares do not. */
  squares: { kind: Square; name: string }[];
}

export function tiles(o: Objects, x: number, y: number, width: number, height: number): { z: number; tiles: Tile[] } {
  const teams = [...o.teams, ...(o.topics.some((t) => !t.team) || o.groups.some((g) => !g.team) ? [''] : [])];
  const parts = teams.map((team) => {
    const groups = o.groups.filter((g) => (g.team ?? '') === team);
    const topics = o.topics.filter((t) => (t.team ?? '') === team);
    const late = groups.filter((g) => g.late);
    const squares = [
      ...late.map((g) => ({ kind: 'late' as Square, name: g.name })),
      ...groups.filter((g) => !g.late).map((g) => ({ kind: 'group' as Square, name: g.name })),
      ...topics.map((t) => ({ kind: 'topic' as Square, name: t.name })),
    ];
    return { team, topics: topics.length, groups: groups.length, age: late.length ? Math.max(...late.map((g) => g.age_s ?? 0)) : undefined, squares };
  });
  // Nobody's comes first among equals, then the largest.
  parts.sort((a, b) => b.squares.length - a.squares.length || a.team.localeCompare(b.team));
  const scaled = scale(parts, (p) => p.squares.length + (p.age === undefined ? BASE : BASE + 14), { cap: 0.3, least: 0.5 / Math.max(1, parts.length) });
  const laid = pave(scaled.tiles, x, y, width, height).map((q) => {
    const head = q.item.age === undefined ? 0 : 17;
    return { ...q.item, x: q.x + 2.5, y: q.y + 2.5, w: Math.max(0, q.w - 5), h: Math.max(0, q.h - 5), sx: q.x + 9, sy: q.y + 27 + head, bw: q.w - 18, bh: q.h - 35 - head };
  });
  const across = (w: number, z: number) => Math.max(0, Math.floor((w + GAP) / (z + GAP)));
  const holds = (z: number) => laid.every((t) => !t.squares.length || (across(t.bw, z) > 0 && Math.ceil(t.squares.length / across(t.bw, z)) * (z + GAP) - GAP <= t.bh));
  let z = LARGEST;
  while (z > SMALLEST && !holds(z)) z -= 0.25;
  return {
    z,
    tiles: laid.map(({ bw, bh, squares, ...t }) => {
      const cols = across(bw, z);
      return { ...t, cols, squares: squares.slice(0, cols * across(bh, z)) };
    }),
  };
}
