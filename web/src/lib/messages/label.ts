/** A long label cut in the middle (the start and the end of a date or an UUID stay readable); the whole text goes in a tooltip. */
export function middle(s: string, max: number): string {
  if (s.length <= max) return s;
  const k = max - 1;
  const a = Math.ceil(k / 2);
  return `${s.slice(0, a)}…${s.slice(s.length - (k - a))}`;
}

/** The name of a field, its path written with dots; the server's `{*}` (names that vary) is told in words. */
export function pathText(path: string[], varying: string): string {
  return path.map((s) => (s === '{*}' ? varying : s)).join('.');
}
