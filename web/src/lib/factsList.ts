// The facts of a group, in one list: its changes (events), the rebalances that have their own line and the dated rows of its commits, the most recent first.
import type { GroupCommits, StoredEvent } from './api';
import type { Mark } from './marks';

export type CommitRow = NonNullable<GroupCommits['partitions']>[number];
export type Fact = { key: string; ts: number } & ({ kind: 'change'; e: StoredEvent } | { kind: 'rebalance'; e: StoredEvent } | { kind: 'commit'; p: CommitRow } | { kind: 'event'; m: Mark });

/** The sources by date, the most recent first; at the same date the changes come first, then the rebalances, then the entries of the chronicle, then the commits, each source keeping its order. */
export function mergeFacts(changes: StoredEvent[], rows: CommitRow[], rebalances: StoredEvent[] = [], marks: Mark[] = []): Fact[] {
  // An entry of the chronicle that is one of the changes is not read twice: the change stays. It is told by its reference (of the same type, inside the dates of the entry), else by its instant.
  const same = (m: Mark) => m.source === 'event' && [...changes, ...rebalances].some((e) => e.type === m.type && (m.ref > 0 ? e.id === m.ref && e.ts_hi <= m.at && e.ts_hi >= (m.from || m.at) : e.ts_hi === m.at));
  const all: Fact[] = [
    ...changes.map((e): Fact => ({ kind: 'change', e, key: `c${e.ts_hi}:${e.id}`, ts: e.ts_hi })),
    ...rebalances.map((e): Fact => ({ kind: 'rebalance', e, key: `r${e.ts_hi}:${e.id}`, ts: e.ts_hi })),
    ...marks.filter((m) => !same(m)).map((m): Fact => ({ kind: 'event', m, key: `m${m.key}`, ts: m.at })),
    ...rows.map((p): Fact => ({ kind: 'commit', p, key: `k${p.topic}/${p.partition}`, ts: p.at })),
  ];
  return all.map((f, i) => ({ f, i })).sort((a, b) => b.f.ts - a.f.ts || a.i - b.i).map((x) => x.f);
}
