// The names of the objects of a dashboard block without the prefix they all share, when the title already says it:
// under « Débit entrant — topics orders », orders.created.v1 is written created.v1 (the whole name stays in the bubble).

const SEP = /[._-]/;

/** The prefix shared by every name, cut after its last separator (`.`, `-`, `_`); "" when there is none worth cutting. */
export function commonPrefix(names: string[], title: string): string {
  if (names.length < 2) return '';
  let p = names[0];
  for (const n of names) while (!n.startsWith(p)) p = p.slice(0, -1);
  let cut = -1;
  for (let i = p.length - 1; i >= 0; i--) if (SEP.test(p[i])) { cut = i; break; }
  if (cut < 2) return '';
  const prefix = p.slice(0, cut + 1);
  // A name equal to the prefix would be left empty; the title must carry the prefix (without its separator).
  if (names.some((n) => n.length <= prefix.length)) return '';
  return title.toLowerCase().includes(prefix.slice(0, -1).toLowerCase()) ? prefix : '';
}

/** The short name of `name` once `prefix` (from commonPrefix) is taken away. */
export const shortName = (name: string, prefix: string): string => (prefix && name.startsWith(prefix) ? name.slice(prefix.length) : name);

/** The short names of the clusters of a block: the last segment after `-`, `.` or `_` ("par1" for "kafka-prod-par1"). Computed for the whole
 * list: a name with no separator, a segment under two characters, or a short name two clusters would share gets none (absent from the map). */
export function clusterShortNames(names: string[]): Map<string, string> {
  const cand = new Map<string, string>();
  const count = new Map<string, number>();
  for (const n of new Set(names)) {
    const seg = n.split(/[._-]/).pop() ?? '';
    if (seg.length < 2 || seg.length >= n.length) continue;
    cand.set(n, seg);
    count.set(seg, (count.get(seg) ?? 0) + 1);
  }
  const out = new Map<string, string>();
  for (const [n, s] of cand) if (count.get(s) === 1) out.set(n, s);
  return out;
}
