// The notes by subject or by keyword: what groups them, the sheets, and where each stands. Few: shelves at the left, sheets at the
// right, a ribbon from one to the other. Many: a tile per group, a small sheet per note. Pure: no DOM.
import type { BoardNote } from '../../lib/api/flow';
import { pave, scale } from '../../lib/inventory/surfaces.ts';
import { keywordGroups, subjectGroups } from '../../lib/notesGroups.ts';

/** More notes than this are tiles. */
export const LINES = 14;
/** And more groups: their lines would be too low to be read. */
const SHELVES = 20;

export interface Shelf {
  kind: 'general' | 'team' | 'cluster' | 'keyword' | 'none';
  /** The team, the cluster or the keyword; empty for the general notes and for those with no keyword. */
  name: string;
  notes: BoardNote[];
}

/** The groups, the largest first; in each, the notes to read again first. */
export function shelves(notes: BoardNote[], by: 'subject' | 'keyword'): Shelf[] {
  let out: Shelf[];
  if (by === 'keyword') {
    out = keywordGroups(notes).map((g): Shelf => ({ kind: g.keyword ? 'keyword' : 'none', name: g.keyword, notes: g.notes as BoardNote[] }));
  } else {
    const s = subjectGroups(notes);
    out = [
      { kind: 'general', name: '', notes: s.general as BoardNote[] },
      ...s.teams.map((x): Shelf => ({ kind: 'team', name: x.team, notes: x.notes as BoardNote[] })),
      ...s.clusters.map((x): Shelf => ({ kind: 'cluster', name: x.cluster, notes: x.notes as BoardNote[] })),
    ].filter((x): x is Shelf => x.notes.length > 0);
  }
  for (const g of out) g.notes = [...g.notes].sort((a, b) => Number(!!b.stale) - Number(!!a.stale));
  return out.sort((a, b) => b.notes.length - a.notes.length || a.name.localeCompare(b.name));
}

export const crowded = (groups: Shelf[]): boolean => groups.length > SHELVES || new Set(groups.flatMap((g) => g.notes.map((n) => n.id))).size > LINES;

/** The code of a shelf in the address: `about` by subject, `kw` by keyword (`-`: no keyword). */
export const shelfCode = (s: Shelf): string => (s.kind === 'general' ? 'general' : s.kind === 'keyword' ? s.name : s.kind === 'none' ? '-' : `${s.kind}:${s.name}`);

/** The notes of one shelf, or all of them with an empty code. */
export function onShelf(notes: BoardNote[], by: 'subject' | 'keyword', code: string): BoardNote[] {
  if (!code) return notes;
  const ids = new Set(shelves(notes, by).find((s) => shelfCode(s) === code)?.notes.map((n) => n.id));
  return notes.filter((n) => ids.has(n.id));
}

const TOP = 38;

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Lines {
  groups: (Box & { shelf: Shelf })[];
  /** Each note once, in the order of its first group. */
  notes: (Box & { note: BoardNote })[];
  ribbons: { from: [number, number]; to: [number, number]; note: number }[];
}

/** `width` of the drawing at the left of the sheet opened, `height` of the card. */
export function lines(groups: Shelf[], { width, height, narrow }: { width: number; height: number; narrow: boolean }): Lines {
  const room = height - 46 - TOP;
  const lw = narrow ? 158 : 178;
  const rx = 14 + lw + (narrow ? 56 : 80);
  const rw = 14 + width - rx;
  const order = [...new Map(groups.flatMap((g) => g.notes).map((n) => [n.id, n])).values()];
  const ph = Math.min(60, room / (groups.length || 1));
  const pn = Math.min(66, room / (order.length || 1));
  const middle = (i: number, pitch: number, n: number) => TOP + (room - pitch * n) / 2 + (i + 0.5) * pitch;
  const gh = Math.min(34, ph - 5);
  const nh = Math.min(48, pn - 6);
  return {
    groups: groups.map((shelf, i) => ({ shelf, x: 14, y: middle(i, ph, groups.length) - gh / 2, w: lw, h: gh })),
    notes: order.map((note, i) => ({ note, x: rx, y: middle(i, pn, order.length) - nh / 2, w: rw, h: nh })),
    ribbons: groups.flatMap((g, i) => g.notes.map((n) => ({ from: [14 + lw, middle(i, ph, groups.length)] as [number, number], to: [rx, middle(order.findIndex((o) => o.id === n.id), pn, order.length)] as [number, number], note: n.id }))),
  };
}

export interface Tiles {
  /** The width of a small sheet; its height is a quarter more. */
  side: number;
  tiles: (Box & { shelf: Shelf; sheets: { note: BoardNote; x: number; y: number }[]; hidden: number })[];
}

export function tiles(groups: Shelf[], { width, height }: { width: number; height: number }): Tiles {
  const laid = pave(scale(groups, (g) => g.notes.length + 5, { cap: 0.3, least: 0.001 }).tiles, 11.5, TOP - 2.5, width + 5, height - 46 - TOP + 5);
  const inner = (q: Box) => ({ x: q.x + 9, y: q.y + 27, w: q.w - 18, h: q.h - 35 });
  const columns = (w: number, z: number) => Math.max(0, Math.floor((w + 2) / (z + 2)));
  const holds = (z: number) => laid.every((q) => {
    const b = inner(q);
    const c = columns(b.w, z);
    return c > 0 && Math.ceil(q.item.notes.length / c) * (z * 1.25 + 2) - 2 <= b.h;
  });
  let side = 20;
  while (side > 4 && !holds(side)) side -= 0.25;
  return {
    side,
    tiles: laid.map((q) => {
      const b = inner(q);
      const c = columns(b.w, side);
      const most = c * Math.max(0, Math.floor((b.h + 2) / (side * 1.25 + 2)));
      const shown = q.item.notes.slice(0, most);
      return {
        shelf: q.item,
        x: q.x + 2.5,
        y: q.y + 2.5,
        w: q.w - 5,
        h: q.h - 5,
        sheets: shown.map((note, i) => ({ note, x: b.x + (i % c) * (side + 2), y: b.y + Math.floor(i / c) * (side * 1.25 + 2) })),
        hidden: q.item.notes.length - shown.length,
      };
    }),
  };
}
