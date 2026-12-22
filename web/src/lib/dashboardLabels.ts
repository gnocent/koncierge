// Placement of labels inside the body of a block: none leaves it, none touches another.

/** A label centred on `x`, `width` wide, kept inside [pad, total - pad]: it is anchored towards the inside when it would go over an edge. */
export function insideAnchor(x: number, width: number, total: number, pad = 2): { x: number; anchor: 'start' | 'middle' | 'end' } {
  if (width >= total - 2 * pad) return { x: pad, anchor: 'start' };
  if (x + width / 2 > total - pad) return { x: total - pad, anchor: 'end' };
  if (x - width / 2 < pad) return { x: pad, anchor: 'start' };
  return { x, anchor: 'middle' };
}

/** The vertical centres of labels spread at least `gap` apart inside [top, bottom], in the order given: pushed down from the top, then
 * pulled up if the last one passes the bottom. When they cannot all fit, `fit` is false and the caller drops some. */
export function spreadLabels(ys: number[], gap: number, top: number, bottom: number): { ys: number[]; fit: boolean } {
  const order = ys.map((y, i) => i).sort((a, b) => ys[a] - ys[b]);
  const out = [...ys];
  let last = top - gap;
  for (const i of order) {
    out[i] = Math.max(ys[i], top, last + gap);
    last = out[i];
  }
  const over = last - bottom;
  if (over > 0) {
    let next = Infinity;
    for (const i of [...order].reverse()) {
      out[i] = Math.min(out[i], next - gap, bottom);
      next = out[i];
    }
  }
  return { ys: out, fit: order.length === 0 || out[order[0]] >= top - 1e-9 };
}

/** Which labels of a column are written, from the position of each (in the order given, increasing or not): the first and the last
 * are kept, and between them only those at least `gap` after the last kept one, so no two touch. The drawing keeps all its lines. */
export function thinLabels(pos: number[], gap: number): boolean[] {
  const n = pos.length;
  const keep = pos.map((_, i) => i === 0);
  if (n < 2) return keep;
  let last = 0;
  for (let i = 1; i < n - 1; i++) {
    if (Math.abs(pos[i] - pos[last]) >= gap) {
      keep[i] = true;
      last = i;
    }
  }
  // the last one stays: if it is too near the last kept one, that one gives way (the first never does)
  if (Math.abs(pos[n - 1] - pos[last]) < gap) {
    if (last === 0) return keep; // only the first and the last are left to choose from: the first wins
    keep[last] = false;
  }
  keep[n - 1] = true;
  return keep;
}

/** Whether two boxes [x0, x1] x [y0, y1] share some area. */
export function boxesOverlap(a: { x0: number; x1: number; y0: number; y1: number }, b: { x0: number; x1: number; y0: number; y1: number }): boolean {
  return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;
}
