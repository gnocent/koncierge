// A crate: the room of one batch, a square for each message it could hold (six by six at most), those it holds lit from the bottom left.
// Pure. One calculation for the two screens that draw a crate (the write path of a broker, the axis Lots of Topics).
export interface Cell {
  x: number;
  y: number;
  on: boolean;
}
export interface CrateShape {
  /** Side of one square and of the lot's drawing, the squares of the lot. */
  g: number;
  cells: Cell[];
  /** Messages one square stands for. */
  per: number;
}

/** A crate of side `c`: one square per message the batch could carry (`plein`), lit for those it carries (`n`). */
export function crateShape(c: number, n: number, plein: number): CrateShape {
  const cols = Math.min(6, Math.ceil(Math.sqrt(plein)));
  const rows = Math.min(6, Math.ceil(plein / cols));
  const places = Math.min(plein, cols * rows);
  const pad = c * 0.09;
  const g = (c - 2 * pad) / Math.max(cols, rows);
  const x0 = (c - cols * g) / 2;
  const seen = Math.min(places, Math.max(1, Math.round(plein > places ? (n / plein) * places : n)));
  const cells: Cell[] = [];
  for (let i = 0; i < places; i++) cells.push({ x: x0 + (i % cols) * g, y: c - pad - (Math.floor(i / cols) + 1) * g, on: i < seen });
  return { g, cells, per: Math.max(1, Math.ceil(plein / places)) };
}
