// The rule of the gestures on the dashboard grid, ported from internal/dashboard/gestures.go: pure functions,
// the same results as the server (internal/dashboard/testdata/gestes.json is replayed by the unit tests).

export const COLUMNS = 12;
export const MAX_ROWS = 16;
export const MAX_CELLS = 12;

export type Size = { w: number; h: number };
export type Cell = { id: string; form: string; w: number; h: number; col: number; row: number };
export type Bounds = Record<string, { min: Size; max: Size; default: Size }>;
export type Refusal = 'grid' | 'rows' | 'blocks' | 'full';
export type Refused = { refuse: Refusal };
export type Outcome = Cell[] | Refused;
export type Dir = 'left' | 'right' | 'up' | 'down';

const hit = (a: Cell, b: Cell): boolean =>
  a.col < b.col + b.w && b.col < a.col + a.w && a.row < b.row + b.h && b.row < a.row + a.h;

const clone = (cells: Cell[]): Cell[] => cells.map((c) => ({ ...c }));

const byReading = (l: Cell[]): void => {
  l.sort((a, b) => a.row - b.row || a.col - b.col); // stable
};

const indexOf = (l: Cell[], id: string): number => l.findIndex((c) => c.id === id);

/** The height of the layout, in rows. */
export function rows(cells: Cell[]): number {
  return cells.reduce((n, c) => Math.max(n, c.row + c.h), 0);
}

/** Packs the cells: each one, in reading order, rises while it overlaps none of those already placed. Returns a new array in reading order. */
export function settle(cells: Cell[]): Cell[] {
  const l = clone(cells);
  byReading(l);
  for (let i = 0; i < l.length; i++) {
    while (l[i].row > 0) {
      l[i].row--;
      if (l.slice(0, i).some((p) => hit(l[i], p))) {
        l[i].row++;
        break;
      }
    }
  }
  byReading(l);
  return l;
}

/** The first cell (row by row, then column) where a block of w by h overlaps nothing, or undefined. */
export function firstFree(cells: Cell[], w: number, h: number): { col: number; row: number } | undefined {
  for (let r = 0; r + h <= MAX_ROWS; r++) {
    for (let c = 0; c + w <= COLUMNS; c++) {
      const cand = { id: '', form: '', col: c, row: r, w, h };
      if (!cells.some((b) => hit(cand, b))) return { col: c, row: r };
    }
  }
  return undefined;
}

function overlapsAny(l: Cell[], i: number): boolean {
  return l.some((c, j) => j !== i && hit(l[i], c));
}

// Makes room for l[mi], which has just taken its cell: the others only go down (or, for a covered one, above when it fits there).
// Returns false when the loop passes its cap (never reached by a real layout): the gesture is then refused as `full`.
const PUSH_CAP = MAX_CELLS * MAX_ROWS * 12;
function push(l: Cell[], mi: number): boolean {
  const m = l[mi];
  const order = l.map((_, i) => i).filter((i) => i !== mi);
  order.sort((x, y) => l[x].row - l[y].row || l[x].col - l[y].col);
  for (const i of order) {
    if (!hit(l[i], m)) continue;
    const old = l[i].row;
    l[i].row = Math.max(m.row - l[i].h, 0);
    if (overlapsAny(l, i)) l[i].row = old;
  }
  const queue = [mi];
  let turns = 0;
  while (queue.length > 0) {
    if (++turns > PUSH_CAP) return false;
    const a = queue.shift() as number;
    for (const i of order) {
      if (i === a || !hit(l[i], l[a])) continue;
      l[i].row = l[a].row + l[a].h;
      if (hit(l[i], m)) l[i].row = m.row + m.h;
      queue.push(i);
    }
  }
  return true;
}

function finish(l: Cell[]): Outcome {
  const s = settle(l);
  return rows(s) > MAX_ROWS ? { refuse: 'rows' } : s;
}

// A size brought inside the bounds of the form and the right edge of the grid.
function bounded(bounds: Bounds, c: Cell, w: number, h: number): Size {
  w = Math.max(w, 1);
  h = Math.max(h, 1);
  const f = bounds[c.form];
  if (f) {
    w = Math.max(f.min.w, Math.min(f.max.w, w));
    h = Math.max(f.min.h, Math.min(f.max.h, h));
  }
  return { w: Math.min(w, COLUMNS - c.col), h };
}

function must(l: Cell[], id: string): number {
  const i = indexOf(l, id);
  if (i < 0) throw new Error(`unknown block ${id}`);
  return i;
}

/** Puts the block at (col, row); the blocks it covers are pushed down, then the layout is packed. */
export function moveTo(cells: Cell[], id: string, col: number, row: number): Outcome {
  const l = clone(cells);
  const i = must(l, id);
  if (col < 0 || row < 0 || col + l[i].w > COLUMNS || row >= MAX_ROWS) return { refuse: 'grid' };
  l[i].col = col;
  l[i].row = row;
  if (!push(l, i)) return { refuse: 'full' };
  return finish(l);
}

/** Gives the block a size, brought back inside the bounds of its form and the right edge of the grid; the blocks it covers are pushed down. */
export function resizeTo(cells: Cell[], bounds: Bounds, id: string, w: number, h: number): Outcome {
  const l = clone(cells);
  const i = must(l, id);
  const s = bounded(bounds, l[i], w, h);
  l[i].w = s.w;
  l[i].h = s.h;
  if (!push(l, i)) return { refuse: 'full' };
  return finish(l);
}

/**
 * Adds a block, at `pos` when given (the blocks it covers are pushed down), else where there is room.
 * Without `pos`, a block that arrives with a size keeps it; one without a size tries every size from the default one
 * down to the minimum of its form (largest surface first, the wider first on a tie).
 * For each size the first free cell is taken; if none fits, the other blocks are shortened by one row more (never
 * below the minimum height of their form, never narrower) and the sizes are tried again.
 * A block that arrives with a size keeps it as long as shortening the others makes room for it; when it does not, the
 * smaller sizes are tried the same way, down to the minimum of its form.
 * Refused as 'full' when every other block is at its minimum height and the block still does not fit.
 */
export function insert(cells: Cell[], bounds: Bounds, cell: Cell, pos?: { col: number; row: number }): Outcome {
  if (indexOf(cells, cell.id) >= 0) throw new Error(`block ${cell.id} already exists`);
  if (cells.length >= MAX_CELLS) return { refuse: 'blocks' };
  const b = { ...cell };
  const asked = b.w !== 0 || b.h !== 0;
  const d = bounds[b.form]?.default; // a dimension left out is the default one of the form
  if (d) {
    if (b.w === 0) b.w = d.w;
    if (b.h === 0) b.h = d.h;
  }
  b.col = Math.min(Math.max(b.col, 0), COLUMNS - 1);
  const s = bounded(bounds, b, b.w, b.h);
  b.w = s.w;
  b.h = s.h;
  if (!pos) {
    let passes: Size[][] = [[{ w: b.w, h: b.h }]];
    const f = bounds[b.form];
    if (f) {
      const all: Size[] = [];
      for (let w = b.w; w >= f.min.w; w--) for (let h = b.h; h >= f.min.h; h--) all.push({ w, h });
      all.sort((x, y) => y.w * y.h - x.w * x.h || y.w - x.w); // stable
      // The size asked first, with the others shortened; then the smaller ones.
      if (asked && all.length > 1) passes.push(all.slice(1));
      else if (!asked && all.length > 0) passes = [all];
    }
    for (const cands of passes) {
      for (let k = 0; ; k++) {
        let l = clone(cells);
        let shortened = false;
        if (k > 0) {
          for (const c of l) {
            const mh = bounds[c.form]?.min.h ?? 1;
            const h = Math.min(c.h, Math.max(mh, c.h - k));
            if (h !== Math.min(c.h, Math.max(mh, c.h - k + 1))) shortened = true;
            c.h = h;
          }
          l = settle(l);
        }
        for (const c of cands) {
          const p = firstFree(l, c.w, c.h);
          if (p) return finish([...l, { ...b, w: c.w, h: c.h, col: p.col, row: p.row }]);
        }
        if (k > 0 && !shortened) break;
      }
    }
    return { refuse: 'full' };
  }
  b.col = pos.col;
  b.row = pos.row;
  return moveTo([...clone(cells), b], b.id, pos.col, pos.row);
}

/** Takes the block out and packs the layout. */
export function remove(cells: Cell[], id: string): Cell[] {
  const i = must(cells, id);
  return settle(cells.filter((_, j) => j !== i));
}

export const isRefused = (o: Outcome): o is Refused => !Array.isArray(o);

/** Whether two layouts are the same, block by block (id, cell and size). */
export const same = (a: Cell[], b: Cell[]): boolean => {
  const norm = (l: Cell[]) => [...l].sort((x, y) => (x.id < y.id ? -1 : x.id > y.id ? 1 : 0));
  const x = norm(a);
  const y = norm(b);
  return x.length === y.length && x.every((c, i) => c.id === y[i].id && c.col === y[i].col && c.row === y[i].row && c.w === y[i].w && c.h === y[i].h);
};

const STEP: Record<Dir, { dc: number; dr: number }> = {
  left: { dc: -1, dr: 0 },
  right: { dc: 1, dr: 0 },
  up: { dc: 0, dr: -1 },
  down: { dc: 0, dr: 1 },
};

/**
 * The cell to send for an arrow key: the neighbour cell, then the next one in the same direction, up to the first
 * `moveTo` accepted whose result differs from the starting layout; a refused cell is skipped, the edge of the grid
 * stops. Null when there is nothing to do (edge of the grid), `{refuse}` when cells were tried and all refused.
 */
export function stepMove(cells: Cell[], id: string, dir: Dir): { col: number; row: number } | Refused | null {
  const c = cells[must(cells, id)];
  const { dc, dr } = STEP[dir];
  let refused: Refused | null = null;
  for (let col = c.col + dc, row = c.row + dr; col >= 0 && row >= 0 && col + c.w <= COLUMNS && row < MAX_ROWS; col += dc, row += dr) {
    const out = moveTo(cells, id, col, row);
    if (isRefused(out)) refused = out;
    else if (!same(out, cells)) return { col, row };
  }
  return refused;
}

/** The size to send for Shift + arrow: right and down grow by one cell, left and up shrink by one; null at a bound of the form or the edge of the grid (nothing to do), `{refuse}` when `resizeTo` refuses. */
export function stepResize(cells: Cell[], bounds: Bounds, id: string, dir: Dir): { w: number; h: number } | Refused | null {
  const c = cells[must(cells, id)];
  const { dc, dr } = STEP[dir];
  const w = c.w + dc;
  const h = c.h + dr;
  const f = bounds[c.form];
  if (w < 1 || h < 1 || c.col + w > COLUMNS) return null;
  if (f && (w < f.min.w || w > f.max.w || h < f.min.h || h > f.max.h)) return null;
  const out = resizeTo(cells, bounds, id, w, h);
  return isRefused(out) ? out : { w, h };
}
