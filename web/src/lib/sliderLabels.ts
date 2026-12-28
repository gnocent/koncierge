// Which notches of a stepped slider are named: the labels of a narrow track would stand on each other.

/** Past a dozen notches, every other label goes: the notches stay. */
const LABELS = 12;
/** Half the width of a character of a label, in pixels, and the room between two labels. */
const HALF = 3.2;
const GAP = 4;

/**
 * The notches to name on a track `width` pixels wide (0: not measured yet), evenly spaced. The chosen one, the last and the first come before the others.
 */
export function labelsShown(texts: readonly string[], width: number, on: number | null): Set<number> {
  const last = texts.length - 1;
  const every = Math.ceil(texts.length / LABELS);
  const order = [on, last, 0, ...texts.keys()].filter((i): i is number => i !== null && i >= 0);
  const shown = new Set<number>();
  const x = (i: number) => (last > 0 ? (i / last) * width : width / 2);
  for (const i of order) {
    if (i !== on && i !== last && i % every !== 0) continue;
    if (width > 0 && [...shown].some((j) => Math.abs(x(i) - x(j)) < (texts[i].length + texts[j].length) * HALF + GAP)) continue;
    shown.add(i);
  }
  return shown;
}
