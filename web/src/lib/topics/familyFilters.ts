// v34 D1 a21: the filters of the Families list as groups of toggle options, pure (no DOM, no router, no clock).
// The parameters of the address are those of v33 (`health`, `min_lag`, `min_bytes`, see `listFilters`). A threshold typed in an address
// The thresholds are chosen on the sliders of the drawer (notches and an exact value): their group holds only the value the address has, as a
// token that one click removes.
import { filterPatch, type FilterFormat, type FilterGroup } from './filters';
import type { Say } from './state';

export { filterPatch };

const MIB = 1024 * 1024;

interface Spec {
  param: 'health' | 'min_lag' | 'min_bytes';
  name: string;
  title: string;
  values: (string | number)[];
}
const SPECS: Spec[] = [
  { param: 'health', name: 'org-health', title: 'filter.status', values: ['ok', 'warn', 'bad'] },
  { param: 'min_lag', name: 'org-min-lag', title: 'filter.lag', values: [] },
  { param: 'min_bytes', name: 'org-min-bytes', title: 'filter.size', values: [] },
];

/** What the address holds of these filters, as text; a value the server would refuse is not a filter. */
export function familyValues(q: URLSearchParams): Record<string, string> {
  const out: Record<string, string> = {};
  for (const s of SPECS) {
    const v = q.get(s.param);
    if (!v) continue;
    if (s.param !== 'health') {
      const n = Number(v);
      if (Number.isFinite(n) && n > 0) out[s.param] = String(n);
    } else if (s.values.includes(v)) out[s.param] = v;
  }
  return out;
}

/** The options that are on, written `group:option` (the form `FilterLine` takes). */
export const familyActive = (q: URLSearchParams): string[] => Object.entries(familyValues(q)).map(([p, v]) => `${p}:${v}`);

/** The groups of the list, in the order of the line: health, minimal lag, minimal size. */
export function familyGroups(q: URLSearchParams, say: Say, fmt: FilterFormat): FilterGroup[] {
  const held = familyValues(q);
  return SPECS.flatMap((s) => {
    let ids = [...s.values];
    const have = held[s.param];
    if (have !== undefined && !ids.map(String).includes(have)) ids = [...ids, s.param === 'health' ? have : Number(have)];
    const titre = (v: string | number) =>
      s.param === 'health' ? say(v === 'ok' ? 'donnees.filter.healthOk' : `filter.status.${v}`) : s.param === 'min_lag' ? say('donnees.filter.min.lag', { n: fmt.num(Number(v)) }) : say('donnees.filter.min.bytes', { n: fmt.bytes(Number(v)) });
    return ids.length ? [{ id: s.param, titre: say(s.title), options: ids.map((v) => ({ id: String(v), titre: titre(v) })) }] : [];
  });
}

/** The `data-testid` of each option: `${name}-${option}`, the names v33 gave its blocks (`org-health-ok`). */
export function familyTestids(groups: FilterGroup[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const g of groups) {
    const name = SPECS.find((s) => s.param === g.id)?.name ?? `org-${g.id}`;
    for (const o of g.options) out[`${g.id}:${o.id}`] = `${name}-${o.id}`;
  }
  return out;
}
