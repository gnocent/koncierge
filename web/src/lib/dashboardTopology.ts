// The drawing of a block of the form topology (0.46), from the measured size of its body and the number of brokers of each rack:
// the frames of the racks side by side, and in each the grid of its brokers and the detail a tile can carry. Pure: no DOM, no clock.

const BLOCK_GAP = 12; // between two frames
const BLOCK_GAP_NARROW = 8; // when the block is under NARROW_BLOCK wide
const NARROW_BLOCK = 500;
const MARGIN = 12; // inside a frame
const MARGIN_NARROW = 8; // when the frame is under NARROW_FRAME wide
const NARROW_FRAME = 190;
const FOOTER_FRAME_W = 120; // a frame at least this wide has a footer (the text is cut in the middle)
const HEADER = 28;
const FOOTER = 16;
const FOOTER_BLOCK_H = 280; // the block is at least this tall for a footer
const TILE_GAP = 8;
const RATIO = 1.3; // a tile is worth its height times this, at most, when it is narrower than tall
const CASE_W = 84;
const CASE_H = 96;
const TANK_W = 64;
const TANK_H = 50;
const CURVE_W = 120; // the curve of a broker is drawn in a case at least this wide

/** What a tile carries: the case (box), the tank (a tank with its figure) or the dot. */
export type TopologyDetail = 'case' | 'tank' | 'dot';

/** The grid of the tiles of a rack: `cols` × `rows`, each `tileW` × `tileH`; `curve` says that a tile is wide enough for its curve. */
export type TopologyTiles = { cols: number; rows: number; tileW: number; tileH: number; detail: TopologyDetail; curve: boolean };

/** The frame of a rack in the body of the block, `inner` being the area of its tiles (below the header, above the footer). */
export type TopologyFrame = {
  x: number;
  w: number;
  h: number;
  margin: number;
  header: number;
  /** The foot of the frame (the machine, the count) shows. */
  footer: boolean;
  inner: { x: number; y: number; w: number; h: number };
  tiles: TopologyTiles;
};

/** The detail of a tile of this size. */
export function tileDetail(w: number, h: number): TopologyDetail {
  if (w >= CASE_W && h >= CASE_H) return 'case';
  if (w >= TANK_W && h >= TANK_H) return 'tank';
  return 'dot';
}

/** The grid of `n` tiles in `w` × `h`: the number of columns that makes the biggest tile, a tile being worth the smaller of its width and its height × 1,3 (the first on a tie). */
export function tileGrid(n: number, w: number, h: number): TopologyTiles {
  const count = Math.max(0, Math.floor(n));
  let best = { cols: 1, rows: Math.max(1, count), tileW: 0, tileH: 0, score: -Infinity };
  for (let c = 1; c <= Math.max(1, count); c++) {
    const r = Math.max(1, Math.ceil(count / c));
    const tw = Math.max(0, (w - TILE_GAP * (c - 1)) / c);
    const th = Math.max(0, (h - TILE_GAP * (r - 1)) / r);
    const score = Math.min(tw, th * RATIO);
    if (score > best.score) best = { cols: c, rows: r, tileW: tw, tileH: th, score };
  }
  const detail = tileDetail(best.tileW, best.tileH);
  return { cols: best.cols, rows: best.rows, tileW: Math.max(0, best.tileW), tileH: Math.max(0, best.tileH), detail, curve: detail === 'case' && best.tileW >= CURVE_W };
}

/** The frames of the racks (`counts`: the brokers of each, in the order of the drawing) in a body of `w` × `h`. */
export function layoutTopology(w: number, h: number, counts: number[]): TopologyFrame[] {
  const n = counts.length;
  if (n === 0) return [];
  const gap = w < NARROW_BLOCK ? BLOCK_GAP_NARROW : BLOCK_GAP;
  const fw = Math.max(0, (w - gap * (n - 1)) / n);
  const margin = fw < NARROW_FRAME ? MARGIN_NARROW : MARGIN;
  const footer = fw >= FOOTER_FRAME_W && h >= FOOTER_BLOCK_H;
  const ih = Math.max(0, h - HEADER - margin - (footer ? FOOTER : 0));
  const iw = Math.max(0, fw - 2 * margin);
  return counts.map((count, i) => {
    const x = i * (fw + gap);
    return { x, w: fw, h, margin, header: HEADER, footer, inner: { x: x + margin, y: HEADER, w: iw, h: ih }, tiles: tileGrid(count, iw, ih) };
  });
}

/** The top-left corner of the tile `i` (from 0, row by row) of a frame. */
export function tileOrigin(f: TopologyFrame, i: number): { x: number; y: number } {
  const t = f.tiles;
  return { x: f.inner.x + (i % t.cols) * (t.tileW + TILE_GAP), y: f.inner.y + Math.floor(i / t.cols) * (t.tileH + TILE_GAP) };
}

/** What the curve of a tile needs of its broker to find its scale. */
export type CurveSource = { value?: number; share?: number; points?: { v: number }[] | null };

/**
 * The top of the scale of the curve of a tile, the foot being 0: a curve is never zoomed on its own minimum and maximum, which would
 * turn a disk that moves by a thousandth into a cliff. For the disk it is the capacity of the broker (its bytes used over its part
 * used: the curve runs from 0 to 100 %); otherwise, and for a disk whose capacity is unknown, the strongest point of the block,
 * so that every tile is read on the same scale. 0 when there is nothing to scale.
 */
export function curveTop(o: CurveSource, disk: boolean, blockMax: number): number {
  if (disk && o.value !== undefined && o.share !== undefined && o.share > 0 && o.value > 0) return o.value / o.share;
  return Math.max(0, blockMax);
}

/** The strongest point of the curves of a block. */
export function blockMax(objects: CurveSource[]): number {
  let m = 0;
  for (const o of objects) for (const q of o.points ?? []) if (q.v > m) m = q.v;
  return m;
}
