// The colour of the cells of ONE row of a heatmap, from its own measures. Pure, with no import, so that a unit test loads it.

const STEPS = 24;
/** The share of the widest gap that is the neutral green. */
const NEUTRAL = 0.1;

/**
 * A function value -> class of the scale B (`bn`, `bu0`…`bu23`, `bd0`…`bd23`) for a row: the median of its measures is the
 * neutral, and the widest gap from it (up or down) spans the whole palette. A row whose measures are all equal is neutral
 * (never one saturated colour); the cells with no measure (null) are ignored; a row with no measure gives undefined.
 */
export function rowClassifier(cells: (number | null | undefined)[] | null | undefined): ((v: number) => string) | undefined {
  const m = (cells ?? []).filter((v): v is number => v !== null && v !== undefined).sort((x, y) => x - y);
  if (!m.length) return undefined;
  const mid = m.length % 2 ? m[(m.length - 1) / 2] : (m[m.length / 2 - 1] + m[m.length / 2]) / 2;
  const spread = Math.max(m[m.length - 1] - mid, mid - m[0]);
  return (v) => {
    const d = spread > 0 ? (v - mid) / spread : 0;
    if (Math.abs(d) <= NEUTRAL) return 'bn';
    const k = Math.min(STEPS - 1, Math.floor(((Math.abs(d) - NEUTRAL) / (1 - NEUTRAL)) * STEPS));
    return d > 0 ? `bu${k}` : `bd${k}`;
  };
}
