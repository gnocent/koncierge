// The names written at the end of the curves of a block: their width and their vertical spacing. Pure.

/** The width of a label of `chars` characters at `font` px (an estimate: 0.58 em per character). */
export const labelWidth = (chars: number, font: number): number => Math.ceil(chars * font * 0.58);

/** The text cut to `max` characters, with an ellipsis. */
export const cut = (text: string, max: number): string => (text.length <= max ? text : `${text.slice(0, Math.max(max - 1, 1))}…`);

/**
 * The baselines of labels wanted at `wanted` (in the order of the series): at least `gap` apart, inside [min, max],
 * as near as possible to what they ask. Simple pass: sorted by position, pushed down, then pulled back up from the bottom.
 */
export function spreadLabels(wanted: number[], gap: number, min: number, max: number): number[] {
  const order = wanted.map((_, i) => i).sort((a, b) => wanted[a] - wanted[b] || a - b);
  const out = order.map((i) => Math.min(Math.max(wanted[i], min), max));
  for (let k = 1; k < out.length; k++) out[k] = Math.max(out[k], out[k - 1] + gap);
  if (out.length && out[out.length - 1] > max) {
    out[out.length - 1] = max;
    for (let k = out.length - 2; k >= 0; k--) out[k] = Math.min(out[k], out[k + 1] - gap);
  }
  const res = new Array<number>(wanted.length);
  order.forEach((i, k) => (res[i] = out[k]));
  return res;
}
