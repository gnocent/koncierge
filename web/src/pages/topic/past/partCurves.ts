// The two small curves of a partition chosen in the History: the last measure and the gain over the window. Pure: no Svelte.

/** The last measure of the cells and what it gained since the first one; null where none is measured, no gain under two measures. */
export function lastGain(cells: (number | null)[]): { last: number; gain: number | null } | null {
  const known = cells.filter((v): v is number => v !== null);
  if (!known.length) return null;
  return { last: known[known.length - 1], gain: known.length > 1 ? known[known.length - 1] - known[0] : null };
}
