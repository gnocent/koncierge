// The other side of a topic or of a consumer group of the Teams screen: who reads the topic, or what the group reads, with its team and
// the rate of that read. A rate not measured is absent, never 0.
import type { Teams } from '../../lib/api/flow';

export type Reader = { name: string; team?: string; rate?: number };

export function readers(data: Teams, kind: 'topic' | 'group', name: string): Reader[] {
  if (kind === 'topic')
    return (data.groups ?? []).flatMap((g) => {
      const r = g.reads.find((x) => x.topic === name);
      return r ? [{ name: g.name, team: g.team, rate: r.rate }] : [];
    });
  const g = data.groups?.find((x) => x.name === name);
  return (g?.reads ?? []).map((r) => ({ name: r.topic, team: data.topics?.find((x) => x.name === r.topic)?.team, rate: r.rate }));
}
