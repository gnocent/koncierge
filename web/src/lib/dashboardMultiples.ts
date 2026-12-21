// The grid of the form multiples (one small curve per object) in a dashboard block, from the measured size of the body alone:
// flat grid, or one frame per rack. Pure: no DOM, no clock.
import type { CurvePoint } from './api/flow.ts';

export const TILE_MIN_W = 64; // a tile of the flat grid
export const TILE_MIN_H = 48;
export const TILE_GAP = 6;
export const LEGEND_H = 16; // the line of the legend, on top
export const FRAME_GAP = 10; // between two frames side by side
export const FRAME_TITLE_H = 24;
export const FRAME_PAD = 4; // inside a frame, on each side
export const FRAME_TILE_MIN_W = 88; // a tile in a frame
export const FRAME_MIN_COLS = 6; // the block is at least 6 columns of the page to draw frames
export const FRAME_SMALL = 6; // a frame of at most 6 objects has 2 columns
export const VALUE_MIN_W = 88; // the value shows in a tile at least that wide…
export const VALUE_MIN_H = 56; // …and that high

export type Size = { w: number; h: number };

/** The grid of one set of tiles: the number drawn, the cell taken by « + N autres » and its size. */
export type TileGrid = {
  cols: number;
  rows: number;
  tile: Size;
  /** Objects drawn (the « + N autres » cell is not counted). */
  shown: number;
  /** Objects not drawn, the `more` of the answer included: « + N autres » takes the last cell when it is above 0. */
  hidden: number;
  /** The value shows in each tile. */
  value: boolean;
};

export type MultiplesFrame = TileGrid & {
  /** Index of the group (the rack) in the `groups` given. */
  group: number;
  /** Objects of the group, those the form kept (not the hidden). */
  count: number;
  /** Width of the frame. */
  w: number;
};

export type MultiplesLayout =
  | (TileGrid & { mode: 'flat' })
  | { mode: 'frames'; frames: MultiplesFrame[]; shown: number; hidden: number; value: boolean; frameH: number };

function tileSize(w: number, h: number, cols: number, rows: number): Size {
  return { w: Math.max(0, (w - TILE_GAP * (cols - 1)) / cols), h: Math.max(0, (h - TILE_GAP * (rows - 1)) / rows) };
}

/** `n` objects (and `more` more kept out by the server) in a room `w` × `h`, tiles of at least `minW` × TILE_MIN_H, fixed `cols` or the best. */
function fitTiles(n: number, more: number, w: number, h: number, minW: number, fixedCols?: number): TileGrid {
  const maxCols = Math.max(1, Math.floor((w + TILE_GAP) / (minW + TILE_GAP)));
  const maxRows = Math.max(1, Math.floor((h + TILE_GAP) / (TILE_MIN_H + TILE_GAP)));
  const need = n + (more > 0 ? 1 : 0);
  let best: TileGrid | null = null;
  const from = fixedCols ?? 1;
  const to = fixedCols ?? maxCols;
  for (let c = from; c <= to; c++) {
    const rows = Math.max(1, Math.min(Math.ceil(need / c), maxRows));
    const capacity = c * rows;
    const shown = need > capacity ? capacity - 1 : n;
    const tile = tileSize(w, h, c, rows);
    const g: TileGrid = { cols: c, rows, tile, shown, hidden: n - shown + more, value: tile.h >= VALUE_MIN_H && tile.w >= VALUE_MIN_W };
    if (!best || g.shown > best.shown || (g.shown === best.shown && g.tile.w * g.tile.h > best.tile.w * best.tile.h)) best = g;
  }
  return best as TileGrid;
}

/**
 * The layout of a body `width` × `height` (the legend line included). `groups` is the number of objects of each group in the order
 * of the answer (one group for the topics, a rack each for the brokers); `cols` the width of the block in columns of the page and
 * `more` the objects the server kept out of the answer.
 * Frames (one per rack) when there are several groups, the block is at least 6 columns wide and each frame is wide enough for a tile;
 * the flat grid otherwise.
 */
export function layout(width: number, height: number, groups: number[], cols: number, more = 0): MultiplesLayout {
  const total = groups.reduce((a, b) => a + b, 0);
  const room = Math.max(0, height - LEGEND_H - TILE_GAP);
  const g = groups.length;
  const frameW = g > 0 ? (width - FRAME_GAP * (g - 1)) / g : 0;
  if (g > 1 && cols >= FRAME_MIN_COLS && frameW - 2 * FRAME_PAD >= FRAME_TILE_MIN_W) {
    const inner = Math.max(0, room - FRAME_TITLE_H - 2 * FRAME_PAD);
    const frames = groups.map((n, i): MultiplesFrame => {
      const own = i === g - 1 ? more : 0; // the server's rest is told in the last frame
      const t = fitTiles(n, own, frameW - 2 * FRAME_PAD, inner, FRAME_TILE_MIN_W, n <= FRAME_SMALL ? 2 : undefined);
      return { ...t, group: i, count: n, w: frameW };
    });
    return {
      mode: 'frames',
      frames,
      shown: frames.reduce((a, f) => a + f.shown, 0),
      hidden: frames.reduce((a, f) => a + f.hidden, 0),
      value: frames.every((f) => f.value),
      frameH: room,
    };
  }
  return { mode: 'flat', ...fitTiles(total, more, width, room, TILE_MIN_W) };
}

export type ScaleOf = {
  /** One maximum for every tile (the legend says it), or each tile its own. */
  shared: boolean;
  /** The maximum of the whole set (0 when no point). */
  max: number;
  /** The maximum each tile draws against, in the order of the objects. */
  of: number[];
};

/** The scale of the tiles: `shared` (default) takes the maximum of all the series, `own` that of each. */
export function scaleOf(objects: { points?: CurvePoint[] }[], scale?: 'shared' | 'own'): ScaleOf {
  const own = objects.map((o) => (o.points ?? []).reduce((m, p) => Math.max(m, p.v), 0));
  const max = own.reduce((m, v) => Math.max(m, v), 0);
  const shared = scale !== 'own';
  return { shared, max, of: shared ? own.map(() => max) : own };
}
