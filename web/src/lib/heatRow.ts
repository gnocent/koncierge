// The colour of the cells of ONE row of a heatmap, from its own measures, and the value of the moment of the rows. Pure, with no import, so that a unit test loads it.

const STEPS = 24;
/** The share of the scale that is the neutral. */
const NEUTRAL = 0.1;
/** The least gap, in share of the median, that the whole palette stands for. */
const LEAST = 0.5;

/**
 * A function value -> class of the scale B (`bn`, `bu0`…`bu23`, `bd0`…`bd23`) for a row: the median of its measures is the
 * neutral, and the widest gap from it (up or down) spans the whole palette, half of the median at least: a row that drifts by a
 * few percent stays pale, and never turns to full colours at once. The cells with no measure (null) are ignored; a row with no
 * measure gives undefined.
 */
export function rowClassifier(cells: (number | null | undefined)[] | null | undefined): ((v: number) => string) | undefined {
  const m = (cells ?? []).filter((v): v is number => v !== null && v !== undefined).sort((x, y) => x - y);
  if (!m.length) return undefined;
  const mid = m.length % 2 ? m[(m.length - 1) / 2] : (m[m.length / 2 - 1] + m[m.length / 2]) / 2;
  const scale = Math.max(m[m.length - 1] - mid, mid - m[0], LEAST * Math.abs(mid));
  return (v) => {
    const d = scale > 0 ? (v - mid) / scale : 0;
    if (Math.abs(d) <= NEUTRAL) return 'bn';
    const k = Math.min(STEPS - 1, Math.floor(((Math.abs(d) - NEUTRAL) / (1 - NEUTRAL)) * STEPS));
    return d > 0 ? `bu${k}` : `bd${k}`;
  };
}

/** The value of the moment of the objects of a block, by name: an object that is gone or has no value has none. */
export function presentOf(objects: { name: string; value?: number; gone?: boolean }[]): Map<string, number> {
  return new Map(objects.flatMap((o) => (o.gone || o.value === undefined ? [] : [[o.name, o.value] as const])));
}

/** A delay in time as the server measured it (seconds), written by `span` (of ms); a dash when it was not measured. */
export function delaySaid(seconds: number | null | undefined, span: (ms: number) => string): string {
  return seconds === null || seconds === undefined ? '—' : seconds < 1 ? '< 1 s' : span(seconds * 1000);
}
