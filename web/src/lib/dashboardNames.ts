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
