// The piles of a principal (v34, O1.29): one pile per pattern of resource it is allowed or denied something on, and the split of its
// patterns by type of resource. Pure: nothing read here, no clock, no language.
import type { PatternAccess, ResourceType } from './api';

// The order the screens give the types of resource (as `TYPES` of `security.ts`, which reads the language and so is not imported here).
const TYPES: ResourceType[] = ['topic', 'group', 'cluster', 'transactional_id', 'delegation_token', 'user'];

export interface Pile {
  /** What `pattern-row` of the table calls it: the type, the pattern and the name. */
  id: string;
  type: ResourceType;
  pattern: 'literal' | 'prefixed';
  name: string;
  /** The operations allowed, from at least one host (the order of the rights). */
  allowed: string[];
  /** The operations denied, from at least one host. */
  denied: string[];
  /** What the pattern covers (topics or groups that exist); null when it is not told. */
  covers: number | null;
  /** A pattern wider than one name: a prefix or the wildcard. */
  wide: boolean;
  /** The denials of other patterns that decide or cut into its rights, all of them (not only the first ones told). */
  deniedElsewhere: number;
}

export interface TypeShare {
  type: ResourceType;
  piles: number;
  /** Their share of all the piles, 0 to 100. */
  share: number;
  denied: number;
}

export interface Piles {
  piles: Pile[];
  byType: TypeShare[];
}

export const pileOf = (p: PatternAccess): Pile => {
  const allowed: string[] = [];
  const denied: string[] = [];
  for (const r of p.rights) {
    const effects = [r.effect, ...(r.hosts ?? []).map((h) => h.effect)];
    if (effects.includes('allow')) allowed.push(r.operation);
    if (effects.includes('deny')) denied.push(r.operation);
  }
  return {
    id: `${p.resource_type}:${p.pattern}:${p.name}`,
    type: p.resource_type,
    pattern: p.pattern,
    name: p.name,
    allowed,
    denied,
    covers: p.covers ? p.covers.count : null,
    wide: p.pattern === 'prefixed' || p.name === '*',
    deniedElsewhere: p.denied_total ?? p.denied_by?.length ?? 0,
  };
};

/** The most refused first, then the most allowed; ties keep the order given. */
export function principalPiles(patterns: PatternAccess[]): Piles {
  const piles = patterns.map(pileOf).map((p, i) => ({ p, i }));
  piles.sort((a, b) => b.p.denied.length + b.p.deniedElsewhere - (a.p.denied.length + a.p.deniedElsewhere) || b.p.allowed.length - a.p.allowed.length || a.i - b.i);
  const out = piles.map((x) => x.p);
  const byType: TypeShare[] = TYPES.map((type) => {
    const of = out.filter((p) => p.type === type);
    return { type, piles: of.length, share: out.length ? Math.round((100 * of.length) / out.length) : 0, denied: of.filter((p) => p.denied.length > 0 || p.deniedElsewhere > 0).length };
  }).filter((s) => s.piles > 0);
  return { piles: out, byType };
}
