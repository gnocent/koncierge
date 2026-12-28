// What is chosen in the drawing of the Description tab of a topic: what the address names, else what is wrong. Pure.
import type { TopicChoice } from '../../../lib/topics/address.ts';

export interface Choosable {
  partitions: number[];
  brokers: number[];
  racks: string[];
  /** `age`: of the oldest message a late reader has not read. */
  readers: { group: string; fault?: 'stopped' | 'late'; age?: number }[];
  /** The partitions whose leader is not in its place. */
  away: number[];
}

export function chosenOf(picked: TopicChoice | null, f: Choosable): TopicChoice {
  const there =
    picked?.kind === 'topic' ||
    (picked?.kind === 'partition' && f.partitions.includes(Number(picked.key))) ||
    (picked?.kind === 'broker' && f.brokers.includes(Number(picked.key))) ||
    (picked?.kind === 'rack' && f.racks.includes(picked.key)) ||
    (picked?.kind === 'group' && f.readers.some((r) => r.group === picked.key));
  if (there) return picked!;
  const rank = (r: Choosable['readers'][number]) => (r.fault === 'stopped' ? 2 : 1);
  const worst = f.readers.filter((r) => r.fault).sort((a, b) => rank(b) - rank(a) || (b.age ?? 0) - (a.age ?? 0))[0];
  if (worst) return { kind: 'group', key: worst.group };
  return f.away.length ? { kind: 'partition', key: String(f.away[0]) } : { kind: 'topic' };
}
