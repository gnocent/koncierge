// The mini-map of "Place": the grid of 12 columns with the blocks already there, the one being added (or resized) and the ones that would be shortened to make room.
// Pure: no DOM. `col` and `row` are 0-based, as in the cells of view.layout.
import { COLUMNS, MAX_ROWS } from './dashboardGestures.ts';

export type PlaceCell = { id: string; col: number; row: number; w: number; h: number };
export type PlaceRect = { id: string; x: number; y: number; w: number; h: number; kind: 'current' | 'shortened' | 'other'; label?: string };
export type PlaceMap = { rows: number; cell: number; rects: PlaceRect[]; height: number };

const GAP = 2;
const MAX_CELL = 14; // a cell never grows past this, in px
const MAX_HEIGHT = 120; // 16 rows fit in this: the cell shrinks
const MIN_ROWS = 2;

/** `before`: the height a shortened block had, by id; its label reads "4 → 3". */
export function placeMap(cells: PlaceCell[], current: string, shortened: string[], before: Record<string, number> | undefined, width: number): PlaceMap {
  const rows = Math.min(MAX_ROWS, Math.max(MIN_ROWS, cells.reduce((n, c) => Math.max(n, c.row + c.h), 0)));
  const byWidth = (Math.max(0, width) - GAP * (COLUMNS - 1)) / COLUMNS;
  const byHeight = (MAX_HEIGHT - GAP * (rows - 1)) / rows;
  const cell = Math.max(0, Math.min(MAX_CELL, byWidth, byHeight));
  const step = cell + GAP;
  const rects = cells.map((c): PlaceRect => {
    const kind = c.id === current ? 'current' : shortened.includes(c.id) ? 'shortened' : 'other';
    const r: PlaceRect = { id: c.id, x: c.col * step, y: c.row * step, w: c.w * step - GAP, h: c.h * step - GAP, kind };
    if (kind === 'shortened' && before && before[c.id] !== undefined) r.label = `${before[c.id]} → ${c.h}`;
    return r;
  });
  return { rows, cell, rects, height: rows * step - GAP };
}
