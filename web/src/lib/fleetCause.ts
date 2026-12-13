// The main cause of a cluster on the home screen (v35, Summary tile): the most serious point it has open. A problem outranks a risk
// to come; among problems, high then medium then low; on a tie the order the server gave (its own priority) is kept.
import type { FleetLine } from './api/home';

const RANK: Record<string, number> = { severe: 0, warn: 1, info: 2 };

export function mainCause(lines: readonly FleetLine[] | undefined): FleetLine | undefined {
  let best: FleetLine | undefined;
  let bestRank = Infinity;
  for (const l of lines ?? []) {
    const r = l.class === 'risk' ? 3 : (RANK[l.severity] ?? 2);
    if (r < bestRank) {
      best = l;
      bestRank = r;
    }
  }
  return best;
}
