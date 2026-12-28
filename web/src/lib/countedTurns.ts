// The rebalances of a group that count, by the rule of the server (`counted` on each `group_rebalanced` event): the one place the screens
// take a number of rebalances from. A screen still draws every event; only what it counts goes through here.

interface Turn {
  type: string;
  id?: number;
  ts_hi: number;
  details: Record<string, unknown>;
}

/** The rebalance events that count (never a first reading of the group, nor a way back from a long stay empty), the oldest first. */
export function countedTurns<E extends Turn>(events: E[]): E[] {
  return events.filter((e) => e.type === 'group_rebalanced' && e.details.counted === true).sort((a, b) => a.ts_hi - b.ts_hi || (a.id ?? 0) - (b.id ?? 0));
}
