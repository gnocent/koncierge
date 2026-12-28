// The table of the Partitions tab of a topic and the filters of the tab: which partitions stay, their state in one word, their order.
// Pure: no Svelte, no DOM. A figure that is not measured stays null and sorts last, whatever the direction.
import type { PartsFacts, PartsPartition, WeightKey } from './facts.ts';

export type Only = 'off' | 'behind' | 'heavy' | 'late' | 'away' | 'moving';
export const ONLY: readonly Only[] = ['off', 'behind', 'heavy', 'late', 'away', 'moving'];
/** Past this many lines the others are said in one. */
export const LINES = 60;

/** Those of a filter; « heavy » is of the axis shown. */
export function matching(facts: PartsFacts, only: Only, weight: WeightKey): PartsPartition[] {
  if (only === 'heavy') return facts.heavy[weight];
  if (only === 'late') return facts.late ?? [];
  return facts[only];
}

/** `only=` of the address; an unknown word is ignored. */
export const readOnly = (value: string | null | undefined): Only[] => ONLY.filter((o) => value?.split(',').includes(o));

/** `p4` names a partition, `b4` or `broker 4` a broker, a number either; anything else matches nothing. */
function asked(p: PartsPartition, q: string): boolean {
  const m = /^\s*(p|partition|b|broker)?\s*(\d+)\s*$/i.exec(q);
  if (!m) return false;
  const n = Number(m[2]);
  const word = (m[1] ?? '').toLowerCase();
  return (!word.startsWith('b') && p.id === n) || (!word.startsWith('p') && p.replicas.includes(n));
}

/** The partitions that the field and the filters keep: those of any filter that is on, and that the field names. */
export function kept(facts: PartsFacts, { q, only, weight }: { q: string; only: readonly Only[]; weight: WeightKey }): PartsPartition[] {
  const on = only.length ? new Set(only.flatMap((o) => matching(facts, o, weight).map((p) => p.id))) : null;
  return facts.partitions.filter((p) => (!on || on.has(p.id)) && (!q.trim() || asked(p, q)));
}

export type State = 'off' | 'behind' | 'heavy' | 'late' | 'away' | 'coming' | 'healthy';

export function stateOf(facts: PartsFacts, p: PartsPartition): State {
  if (p.off) return 'off';
  if (p.behind.length) return 'behind';
  if (facts.heavy.size.includes(p) || facts.heavy.produced.includes(p)) return 'heavy';
  if (p.late) return 'late';
  if (p.away) return 'away';
  return p.adding?.length ? 'coming' : 'healthy';
}

/** How much a partition is to be looked at: the order of a large topic. */
const WORTH: Record<State, number> = { off: 6, behind: 5, heavy: 4, late: 3, away: 2, coming: 1, healthy: 0 };

export type Col = 'partition' | 'state' | 'leader' | 'copies' | 'size' | 'produced' | 'lag' | 'start' | 'end';

export interface Line {
  p: PartsPartition;
  state: State;
}

function valueOf({ p, state }: Line, col: Col): number | null {
  if (col === 'partition') return p.id;
  if (col === 'state') return WORTH[state];
  if (col === 'leader') return p.off ? null : p.leader;
  if (col === 'size') return p.weight.size;
  if (col === 'produced') return p.weight.produced;
  if (col === 'lag') return p.weight.lag;
  if (col === 'start') return p.start ?? null;
  if (col === 'end') return p.end ?? null;
  return null;
}

/** Without a column asked: by number up to thirty partitions, the ones to look at first beyond. */
export function table(facts: PartsFacts, { rows, sort, down, all }: { rows: PartsPartition[]; sort: Col | null; down: boolean; all: boolean }): { lines: Line[]; others: number } {
  const col: Col = sort ?? (facts.many ? 'state' : 'partition');
  const desc = sort ? down : facts.many;
  const lines = rows.map((p) => ({ p, state: stateOf(facts, p) }));
  lines.sort((a, b) => {
    const x = valueOf(a, col);
    const y = valueOf(b, col);
    if (x === null || y === null) return x === y ? a.p.id - b.p.id : x === null ? 1 : -1;
    return (desc ? y - x : x - y) || a.p.id - b.p.id;
  });
  return all || lines.length <= LINES ? { lines, others: 0 } : { lines: lines.slice(0, LINES), others: lines.length - LINES };
}
