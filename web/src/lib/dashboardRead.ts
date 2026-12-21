// What a small curve of the dashboard reads under the pointer: the point nearest to a fraction of its span in time,
// and the label of a measure as the word of a bubble. Pure.
export type ReadPoint = { t: number; v: number };

/** The point of `points` (sorted by time) nearest to the fraction `f` of their span in time (0 at the first, 1 at the last, clamped), with its index; undefined without a point. */
export function nearest<P extends ReadPoint>(points: P[] | undefined, f: number): (P & { i: number }) | undefined {
  if (!points || points.length === 0) return undefined;
  const t0 = points[0].t;
  const at = t0 + Math.min(Math.max(Number.isFinite(f) ? f : 1, 0), 1) * (points[points.length - 1].t - t0);
  let best = 0;
  for (let i = 1; i < points.length; i++) if (Math.abs(points[i].t - at) < Math.abs(points[best].t - at)) best = i;
  return { ...points[best], i: best };
}

/** The label of a measure as the word of a bubble: no unit in brackets, no capital at its head ("Entrée (octets/s)" → "entrée", "Réplicas hors ISR" → "réplicas hors ISR"). */
export function measureWord(label: string): string {
  const s = label.replace(/\s*\(.*\)$/, '');
  return s.charAt(0).toLowerCase() + s.slice(1);
}
