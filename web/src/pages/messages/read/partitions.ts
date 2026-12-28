// Which partitions: the choice as the address writes it, and as it is typed. Pure: no Svelte, no DOM.

/** The partitions of the topic that a list of ranges (`5,8-15`) holds; a range is not unrolled. */
export function rangesOf(parts: string, ids: number[]): number[] {
  const ranges = parts.split(',').map((r) => {
    const [a, b] = r.trim().split('-');
    return [Number(a), Number(b ?? a)];
  });
  return ids.filter((p) => ranges.some(([a, b]) => p >= a && p <= b));
}

/** Above this many partitions, one cell each in a grid instead of one box each with its day. */
export const BOXES = 60;
export const PER_ROW = 25;

export type Typed = { chosen: number[] } | { unknown: string };

/** « 5, 8-15, broker 11 » as typed: a broker stands for the partitions that it leads. `unknown` is the first part that names nothing. */
export function typedParts(text: string, partitions: { id: number; leader: number }[]): Typed {
  const out = new Set<number>();
  for (const item of text.split(',').map((s) => s.trim()).filter(Boolean)) {
    const m = /^(?:p\s*)?(\d+)(?:\s*-\s*(?:p\s*)?(\d+))?$/i.exec(item);
    const broker = /^broker\s*(\d+)$/i.exec(item);
    const found = partitions.filter((p) => (broker ? p.leader === Number(broker[1]) : !!m && p.id >= Number(m[1]) && p.id <= Number(m[2] ?? m[1])));
    if (!found.length) return { unknown: item };
    for (const p of found) out.add(p.id);
  }
  return { chosen: [...out].sort((a, b) => a - b) };
}

/** What the address says of a choice: `all`, one number, ranges; null when nothing is chosen, which no reading takes. */
export function paramOf(chosen: Set<number>, ids: number[]): string | null {
  const picked = ids.filter((p) => chosen.has(p)).sort((a, b) => a - b);
  if (!picked.length) return null;
  if (picked.length === ids.length) return 'all';
  if (picked.length === 1) return `${picked[0]}`;
  const ranges: [number, number][] = [];
  for (const p of picked) {
    const last = ranges[ranges.length - 1];
    if (last && p === last[1] + 1) last[1] = p;
    else ranges.push([p, p]);
  }
  return ranges.map(([a, b]) => (a === b ? `${a}` : `${a}-${b}`)).join(',');
}
