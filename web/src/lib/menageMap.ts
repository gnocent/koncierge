// The placement of the map of the cleanup screen (0.50), pure: one tile per topic whose size is above 0, its area the bytes, placed by the
// squarified treemap of `lib/treemap.ts`; what a tile shows depends on the room it has. No DOM, no clock, no text (the texts come from the catalogue).
import type { CleanupReason } from './api/cleanup';
import type { Cell, Menage } from './menage';
import { squarify } from './treemap.ts';

export const MAP_W = 780;
export const MAP_H = 330;
/** The gap between two tiles, so that their edges do not touch. */
const GAP = 1;
/** The width of a character of the name (bold, 11 px) and the margins of a tile, in px. */
const CHAR = 6.4;
const PAD = 16;

/** What an object is selected by: topics and consumer groups can share a name. */
export const selKey = (kind: 'topic' | 'group', name: string): string => `${kind}:${name}`;

export interface Placed {
  cell: Cell;
  x: number;
  y: number;
  w: number;
  h: number;
  /** The characters of the name that fit (the page cuts the name in the middle to this, `middleCut`); 0 when the tile is too small for any name. */
  fit: number;
  /** The characters of the name that fit when it is written downwards, in a tile too narrow for it across; 0 when the name is written across or not at all. */
  vfit: number;
  /** The line « size · partitions » fits. */
  showSize: boolean;
  /** The lines of the reason and of the last write fit (candidates only). */
  showReason: boolean;
  showSince: boolean;
}

/** The characters that fit in a tile of this width. */
export const fitChars = (w: number): number => Math.floor((w - PAD) / CHAR);

/** The width a vertical name needs, and the room kept at its end for the box of the tile. */
const VERT_W = 18;
const VERT_END = 14 + 8;

/** How a tile writes its name: across, downwards (too narrow for it across but high enough), or not at all (its `title` and its label name it). */
export type NameMode = 'across' | 'down' | 'none';
export function nameMode(w: number, h: number): { mode: NameMode; chars: number } {
  const fit = fitChars(w);
  if (fit >= 5 && h >= 22) return { mode: 'across', chars: fit };
  const down = Math.floor((h - PAD - VERT_END) / CHAR);
  if (w >= VERT_W && down >= 5) return { mode: 'down', chars: down };
  return { mode: 'none', chars: 0 };
}

/** The tiles of the map: the biggest first, each inside its cell of the treemap. */
export function placeCells(cells: Cell[], width = MAP_W, height = MAP_H): Placed[] {
  return squarify(cells.filter((c) => c.bytes > 0), (c) => c.bytes, width, height)
    .map(({ item, x, y, w, h }) => {
      const [tw, th] = [w - 2 * GAP, h - 2 * GAP];
      const { mode, chars } = nameMode(tw, th);
      const fit = mode === 'across' ? chars : 0;
      const named = mode === 'across';
      return {
        cell: item,
        x: x + GAP,
        y: y + GAP,
        w: tw,
        h: th,
        fit,
        vfit: mode === 'down' ? chars : 0,
        showSize: named && fit >= 10 && th >= 36,
        showReason: named && item.candidate && fit >= 10 && th >= 50,
        showSince: named && item.candidate && fit >= 10 && th >= 64,
      };
    })
    .filter((p) => p.w > 0 && p.h > 0);
}

/** The partitions of the candidate topics by reason (on the map, « Sans octets » and « Taille non lue » alike). */
export function partitionsByReason(m: Pick<Menage, 'cells' | 'noBytes' | 'unread'>): Partial<Record<CleanupReason, number>> {
  const out: Partial<Record<CleanupReason, number>> = {};
  for (const c of [...m.cells, ...m.noBytes, ...m.unread]) if (c.candidate && c.reason) out[c.reason] = (out[c.reason] ?? 0) + c.partitions;
  return out;
}

/** The bytes of the candidate topics by reason. */
export function bytesByReason(m: Pick<Menage, 'cells'>): Partial<Record<CleanupReason, number>> {
  const out: Partial<Record<CleanupReason, number>> = {};
  for (const c of m.cells) if (c.candidate && c.reason) out[c.reason] = (out[c.reason] ?? 0) + c.bytes;
  return out;
}

/**
 * `total` things drawn as at most `cap` marks: each part keeps its share (at least one mark when it has any), the rest is `keep`.
 * Under the cap, one mark per thing.
 */
export function proportion<K extends string>(total: number, cap: number, parts: [K, number][]): (K | 'keep')[] {
  const marks = Math.max(0, Math.min(total, cap));
  if (marks === 0) return [];
  const scale = marks / total;
  const out: (K | 'keep')[] = [];
  for (const [key, n] of parts) {
    if (n <= 0) continue;
    const k = Math.max(1, Math.round(n * scale));
    for (let i = 0; i < k && out.length < marks; i++) out.push(key);
  }
  while (out.length < marks) out.push('keep');
  return out;
}

const DAY = 86_400_000;

/** Whole days between the last sign of life and the reading; absent when no date is known. Never negative. */
export function daysSince(at: number, since: number | undefined): number | undefined {
  return since === undefined ? undefined : Math.max(0, Math.floor((at - since) / DAY));
}

/** The family of colours of a reason (the classes `mg-*-<key>` of `MenageDefs`); a topic kept is `sert`. */
export const REASON_KEY: Record<CleanupReason, string> = { never_written: 'never', empty: 'empty', idle: 'idle', no_reader: 'noreader', no_members: 'nomembers' };
export const colorKey = (reason: CleanupReason | undefined): string => (reason ? REASON_KEY[reason] : 'sert');
