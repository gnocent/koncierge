// The keys of the words of a shipped rule and of a family of them. The Settings tab of a consumer group has words of its own: they speak of one group, this page of
// the whole cluster.
import type { RuleStateName } from '../../../lib/api/alerts.ts';
import { fr } from '../../../lib/i18n/rulesBoard.ts';

type Key = keyof typeof fr | 'rboard.pill.disk_imbalance' | 'rboard.rings.disk_imbalance';

/** A sentence that counts a noun has two forms: `tn(key, n)`; the others are said with `t(key)`. */
export const counted = (key: Key) => `${key}.other` in fr;

// A kind this interface does not know, or a sentence with a number nobody gave, is said in general words.
function keyOf(say: 'pill' | 'good' | 'rings', kind: string, known: boolean): Key {
  const key = `rboard.${say}.${kind}` as Key;
  const text = (fr as Record<string, string>)[counted(key) ? `${key}.other` : key];
  return text && (known || !text.includes('{')) ? key : `rboard.${say}.unknown`;
}

/** The threshold of the rule, on its line. `known`: its number is at hand (the server's `limit`, or the value of a threshold). */
export const pillKey = (kind: string, known = true) => keyOf('pill', kind, known);
/** What goes well: said of a `calm` rule only, and readable on its own. */
export const goodKey = (kind: string, known = true) => keyOf('good', kind, known);
/** « sonne si … », after what goes well. */
export const ringsKey = (kind: string, known = true) => keyOf('rings', kind, known);

/** A rule of a family, as the server says it. */
export interface FamilyRule {
  kind: string;
  state: RuleStateName;
  active: boolean;
}

/** A piece of the sentence of a family: `t(key, vars)`, or `tn(stem, n)`. The pieces are joined with a comma. */
export type FamilyPart = { key: Key; vars?: Record<string, string | number> } | { stem: string; n: number };

/**
 * What a family of shipped rules says: its sentence only when every active rule is `calm` or `idle` and one at least is `calm`; else
 * what keeps it from being said. `brokers` and `worst` (the fullest disk, formatted) are the figures of two of the sentences.
 */
export function familySays(family: string, rules: FamilyRule[], facts: { brokers?: number; worst?: string } = {}): FamilyPart[] {
  const on = rules.filter((r) => r.active);
  if (!on.length) return [{ key: 'rboard.top.cutOrExcluded' }];
  const count = (...states: RuleStateName[]) => on.filter((r) => states.includes(r.state)).length;
  const [ringing, past, unknown, calm] = [count('crossed'), count('past'), count('covered', 'unmeasured', 'unknown'), count('calm')];
  const calms: FamilyPart[] = calm ? [{ stem: 'rboard.family.calm', n: calm }] : [];
  const unknowns: FamilyPart[] = unknown ? [{ stem: 'rboard.family.unknown', n: unknown }] : [];
  if (ringing) return [{ stem: 'rboard.top.ringing', n: ringing }, ...calms];
  if (past) return [{ stem: 'rboard.top.past', n: past }, ...calms, ...unknowns];
  if (unknown) return [...calms, ...unknowns];
  if (!calm) return [{ key: 'rboard.family.idle' }];
  const said = (key: Key, vars?: Record<string, string | number>): FamilyPart[] => [{ key, vars }];
  switch (family) {
    case 'brokers':
      return facts.brokers ? [{ stem: 'rboard.family.brokers', n: facts.brokers }] : calms;
    case 'disk':
      return facts.worst ? said('rboard.family.disk', { v: facts.worst }) : calms;
    case 'ecosystem': {
      // Only what is watched is said to answer.
      const answers = (kind: string) => on.some((r) => r.kind === kind && r.state === 'calm');
      const [connect, registry] = [answers('connect_unreachable'), answers('registry_unreachable')];
      if (connect && registry) return said('rboard.family.ecosystem');
      if (connect) return said('rboard.good.connect_unreachable');
      return registry ? said('rboard.good.registry_unreachable') : calms;
    }
    default: {
      const key = `rboard.family.${family}` as Key;
      return key in fr ? said(key) : calms;
    }
  }
}
