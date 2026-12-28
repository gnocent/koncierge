// The shipped rules by family: a square each, and what the family says. Pure.
import type { ClusterRulesView, ShippedFamily, ShippedRule, ShippedThreshold } from '../../../lib/api/alerts.ts';
import { familySays, type FamilyPart } from './words.ts';

/** `hot`: does not alert, and is over now. */
export type Mark = 'bad' | 'warn' | 'past' | 'calm' | 'covered' | 'unmeasured' | 'unknown' | 'idle' | 'hot' | 'off';

export interface Square {
  kind: string;
  tone: Mark;
  coveredBy?: string;
}

export interface Family {
  id: ShippedFamily;
  squares: Square[];
  says: FamilyPart[];
  /** The sign before the sentence: `tick` for a sentence that is all good. */
  head: 'bad' | 'warn' | 'tick' | 'dash' | 'idle' | 'hush';
}

const ORDER: Mark[] = ['bad', 'warn', 'past', 'calm', 'covered', 'unmeasured', 'unknown', 'idle', 'hot', 'off'];
const FAMILIES: ShippedFamily[] = ['brokers', 'replication', 'disk', 'consumers', 'topics', 'operations', 'ecosystem', 'koncierge'];

const isThreshold = (r: ShippedRule | ShippedThreshold): r is ShippedThreshold => r.kind === 'threshold';
export const kindOf = (r: ShippedRule | ShippedThreshold) => (isThreshold(r) ? r.name : r.kind);

function mark(r: ShippedRule | ShippedThreshold): Mark {
  if (!r.active) return r.state === 'crossed' ? 'hot' : 'off';
  if (r.state === 'crossed') return r.severity === 'severe' ? 'bad' : 'warn';
  return r.state;
}

function headOf(squares: Square[]): Family['head'] {
  const has = (...tones: Mark[]) => squares.some((s) => tones.includes(s.tone));
  if (has('bad')) return 'bad';
  if (has('warn', 'past')) return 'warn';
  if (has('covered', 'unmeasured', 'unknown')) return 'dash';
  if (has('calm')) return 'tick';
  return has('idle') ? 'idle' : 'hush';
}

/** The families that have a rule, in the order of the screen. `worst` writes the share of the fullest disk. */
export function families(view: ClusterRulesView, worst: (ratio: number) => string): Family[] {
  const all = [...view.shipped, ...view.thresholds];
  const brokers = view.thresholds[0]?.brokers;
  return FAMILIES.flatMap((id) => {
    const rules = all.filter((r) => r.family === id);
    if (!rules.length) return [];
    const squares = rules
      .map((r): Square => ({ kind: kindOf(r), tone: mark(r), coveredBy: isThreshold(r) ? undefined : r.covered_by }))
      .sort((a, b) => ORDER.indexOf(a.tone) - ORDER.indexOf(b.tone));
    const fullest = rules.flatMap((r) => ((kindOf(r) === 'disk_full' || kindOf(r) === 'host_disk_full') && r.worst ? [r.worst.value] : []));
    const says = familySays(id, rules.map((r) => ({ kind: kindOf(r), state: r.state, active: r.active })), { brokers, worst: fullest.length ? worst(Math.max(...fullest)) : undefined });
    return [{ id, squares, says, head: headOf(squares) }];
  });
}
