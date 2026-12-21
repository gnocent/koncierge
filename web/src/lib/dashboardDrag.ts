// Pure geometry of the dashboard drag and resize gestures: pointer position (px) to grid cell or size.
// No DOM, no Svelte: the page reads the grid rectangle and passes it in.

const COLS = 12;
const LAST_ROW = 15;

/** The grid on screen (px): `width` spans the 12 columns, gaps included. */
export type GridBox = { left: number; top: number; width: number; gap: number };
type Pt = { x: number; y: number };

/** Pointer travel (px) from which a press becomes a drag. */
export const DRAG_PX = 5;

export function passed(x0: number, y0: number, x: number, y: number): boolean {
  return Math.hypot(x - x0, y - y0) >= DRAG_PX;
}

/** Pitch of one cell: its side plus the gap. */
function step(box: GridBox): number {
  return (box.width - (COLS - 1) * box.gap) / COLS + box.gap;
}

const clamp = (v: number, lo: number, hi: number): number => Math.min(Math.max(v, lo), hi);

/** Where a block of `from` starts on screen: the top left corner of its cell (px). */
const origin = (box: GridBox, col: number, row: number): Pt => ({ x: box.left + col * step(box), y: box.top + row * step(box) });

/** The pointer's offset (px) from the top left corner of the block's cell, noted at the press. */
export function moveOffset(box: GridBox, p: Pt, from: { col: number; row: number }): Pt {
  const o = origin(box, from.col, from.row);
  return { x: p.x - o.x, y: p.y - o.y };
}

/** The pointer's offset (px) from the bottom right corner of the block's cell, noted at the press on the handle. */
export function sizeOffset(box: GridBox, p: Pt, from: { col: number; row: number; w: number; h: number }): Pt {
  const o = origin(box, from.col + from.w, from.row + from.h);
  return { x: p.x - (o.x - box.gap), y: p.y - (o.y - box.gap) };
}

/** Cell of the block's top left corner: where the pointer is in the grid as it is now (`box` is read again at each move, so a scroll counts), less the offset noted at the press. */
export function dragCell(box: GridBox, now: Pt, off: Pt, size: { w: number }): { col: number; row: number } {
  const s = step(box);
  return {
    col: clamp(Math.round((now.x - off.x - box.left) / s), 0, COLS - size.w),
    row: clamp(Math.round((now.y - off.y - box.top) / s), 0, LAST_ROW),
  };
}

/** Where the dragged block is drawn (px): its offset from its own cell, so that it follows the pointer through a scroll. */
export function liftShift(box: GridBox, now: Pt, off: Pt, from: { col: number; row: number }): Pt {
  const o = origin(box, from.col, from.row);
  return { x: now.x - off.x - o.x, y: now.y - off.y - o.y };
}

/** Size whose bottom right corner is under the pointer (the grid as it is now, less the offset noted at the press), within the form bounds and the grid's right edge. */
export function dragSize(
  box: GridBox,
  now: Pt,
  off: Pt,
  col: number,
  row: number,
  bounds: { min: { w: number; h: number }; max: { w: number; h: number } },
): { w: number; h: number } {
  const s = step(box);
  const w = Math.round((now.x - off.x - box.left + box.gap) / s) - col;
  const h = Math.round((now.y - off.y - box.top + box.gap) / s) - row;
  return {
    w: clamp(w, bounds.min.w, Math.min(bounds.max.w, COLS - col)),
    h: clamp(h, bounds.min.h, bounds.max.h),
  };
}
