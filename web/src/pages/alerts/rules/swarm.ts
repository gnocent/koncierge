// Your rules when they are many: those that ring keep their line, the others gather by their distance from their threshold. Pure.
import type { ClusterRule, ClusterRulesView } from '../../../lib/api/alerts.ts';
import type { Row, Tone } from './lanes.ts';

export const CROWD = 8;

export type Group = 'never' | 'events' | 'far' | 'off';

export interface Dot {
  row: Row;
  /** The distance of its nearest object, the threshold at 1. */
  near: number;
}

export interface Swarm {
  ringing: Row[];
  /** How many of yours ring, filtered or not. */
  rings: number;
  /** Calm, at a known distance; the nearest first. */
  dots: Dot[];
  /** What has no place on the axis, by why: none of them is drawn as calm and close to zero. */
  groups: { id: Group; rows: Row[] }[];
  /** How many of your rules do not ring, filtered or not. */
  quiet: number;
}

const RINGING: Tone[] = ['bad', 'warn', 'info', 'past'];

/** Null under the crowd. `q` looks in the name of a rule and in what it matches. */
export function swarm(rows: Row[], view: ClusterRulesView, q: string): Swarm | null {
  if (rows.length <= CROWD) return null;
  const rules = new Map((view.items ?? []).map((r) => [r.name, r]));
  const words = q.trim().toLowerCase();
  const found = (row: Row) => !words || `${row.title} ${rules.get(row.lu.name)?.match ?? ''} ${row.over?.name ?? ''}`.toLowerCase().includes(words);
  const quiet = rows.filter((r) => !RINGING.includes(r.tone));
  const dots: Dot[] = [];
  const groups: Record<Group, Row[]> = { never: [], events: [], far: [], off: [] };
  for (const row of quiet.filter(found)) {
    const rule = rules.get(row.lu.name);
    if (row.tone === 'off') groups.off.push(row);
    else if (row.tone !== 'calm') groups.never.push(row);
    else if (rule?.kind === 'event') groups.events.push(row);
    else {
      const near = (rule as ClusterRule | undefined)?.state_now?.calm?.[0]?.near;
      if (near === undefined) groups.far.push(row);
      else dots.push({ row, near: Math.min(1, Math.max(0, near)) });
    }
  }
  dots.sort((a, b) => b.near - a.near);
  const ringing = rows.filter((r) => RINGING.includes(r.tone));
  return {
    ringing: ringing.filter(found),
    rings: ringing.length,
    dots,
    groups: (['never', 'far', 'events', 'off'] as const).filter((id) => groups[id].length).map((id) => ({ id, rows: groups[id] })),
    quiet: quiet.length,
  };
}

/** The row of each square so that none covers another: `at` in px, in order. */
export function stack(at: number[], size: number): number[] {
  const placed: { x: number; lift: number }[] = [];
  return at.map((x) => {
    let lift = 0;
    while (placed.some((p) => p.lift === lift && Math.abs(p.x - x) < size + 2)) lift++;
    placed.push({ x, lift });
    return lift;
  });
}
