// The usual range behind a curve (option `usual` of a dashboard block), worked out for the drawing. Pure: the translation and
// the formatting of a value are injected, and the time is formatted with an offset given by the caller (offsetAt of the
// clock chosen), so nothing here reads the clock or the zone of the machine.
import type { ChartBand, ChartPoint } from './chart';
import type { Tr } from './dashboardDescribe';

/** The stretches of the band: runs of consecutive points that have both bounds (a null breaks the band). */
export function bandSegments(points: ChartPoint[], band: Pick<ChartBand, 'lo' | 'hi'>): { t: number; lo: number; hi: number }[][] {
  const out: { t: number; lo: number; hi: number }[][] = [];
  let run: { t: number; lo: number; hi: number }[] = [];
  points.forEach((p, i) => {
    const lo = band.lo[i];
    const hi = band.hi[i];
    if (lo == null || hi == null) {
      if (run.length) out.push(run);
      run = [];
    } else run.push({ t: p.t, lo, hi });
  });
  if (run.length) out.push(run);
  return out;
}

/** The stretches of the curve outside the band: each run of points with `out` ≠ 0, started from the point before it so that a
 *  single point still draws a segment. */
export function outSegments(points: ChartPoint[], out: (-1 | 0 | 1)[]): ChartPoint[][] {
  const runs: ChartPoint[][] = [];
  let run: ChartPoint[] | null = null;
  points.forEach((p, i) => {
    if (out[i]) {
      if (!run) run = i > 0 ? [points[i - 1]] : [];
      run.push(p);
    } else if (run) {
      runs.push(run);
      run = null;
    }
  });
  if (run) runs.push(run);
  return runs.filter((r) => r.length > 1);
}

/** The highest `hi` of the band, to widen the axis of the chart; 0 when none. */
export const bandTop = (band: Pick<ChartBand, 'hi'> | undefined): number => Math.max(0, ...(band?.hi ?? []).map((v) => v ?? 0));

/** `21/12 14:00`: the start of an hour, on the clock `offset` (ms east of UTC) says. */
export function hourText(ms: number, offset: number): string {
  const d = new Date(ms + offset);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getUTCDate())}/${p(d.getUTCMonth() + 1)} ${p(d.getUTCHours())}:${p(d.getUTCMinutes())}`;
}

export type UsualLegend = { kind: 'missing' | 'inside' | 'outside'; text: string };

/** The phrase under the curve. `fmt` formats a value in the unit of the curve; `offset` is in ms east of UTC. */
export function usualLegend(band: ChartBand, tr: Tr, fmt: (v: number) => string, offset: number): UsualLegend {
  if (band.missing) return { kind: 'missing', text: tr.t('dashboard.usual.missing') };
  const w = band.worst;
  if (!w) return { kind: 'inside', text: tr.t('dashboard.usual.inside') };
  const above = w.value > w.bound;
  const at = hourText(w.t, offset);
  if (w.bound === 0) return { kind: 'outside', text: tr.t(above ? 'dashboard.usual.above.abs' : 'dashboard.usual.below.abs', { gap: fmt(Math.abs(w.value - w.bound)), at }) };
  const pct = Math.round((Math.abs(w.value - w.bound) / Math.abs(w.bound)) * 100);
  return { kind: 'outside', text: tr.t(above ? 'dashboard.usual.above' : 'dashboard.usual.below', { pct, at }) };
}
