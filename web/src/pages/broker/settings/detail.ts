// The setting chosen for the column on the right, and the chain of what could give its value. Pure.
import type { BrokerSetting } from '../../../lib/api/home';
import { originOf, type Origin } from './all.ts';

export interface ChainLink {
  origin: Origin;
  /** The key the value is read under: its unit is that of this key. */
  name: string;
  other: boolean;
  /** null: masked by Kafka. */
  value: string | null;
}

/** In the order of Kafka: what applies first. A secret has no value, whatever is given. */
export const chainOf = (x: BrokerSetting): ChainLink[] =>
  (x.synonyms ?? []).map((s) => ({ origin: originOf(s.source), name: s.name ?? x.key, other: s.name !== undefined, value: x.state === 'masked' ? null : (s.value ?? null) }));

/** The setting of the address; without one, what sets the broker apart, the one that waits for a restart first. */
export const chosenOf = (settings: BrokerSetting[], lu: string | null): BrokerSetting | undefined =>
  lu ? settings.find((x) => x.key === lu) : (settings.find((x) => x.state === 'waiting') ?? settings.find((x) => x.state === 'apart'));

export type Todo = { kind: 'secret' } | { kind: 'restart' } | { kind: 'none' } | { kind: 'release' } | { kind: 'majority'; brokers: number[] } | { kind: 'align'; value: string; hot: boolean | undefined };

/** What to do with the setting chosen; null when nothing can be advised: no majority, no comparison made, or a past date. */
export function todoOf(x: BrokerSetting, id: number, compared: boolean, differ: number[] = [], past = false): Todo | null {
  if (past) return null;
  if (x.state === 'masked') return { kind: 'secret' };
  if (x.state === 'waiting') return { kind: 'restart' };
  if (x.state === 'same' || x.state === 'default') {
    if (!compared) return null;
    if (differ.length) return { kind: 'majority', brokers: differ };
    return { kind: x.state === 'default' ? 'release' : 'none' };
  }
  if (x.state !== 'apart') return null;
  const [most, next] = [...(x.held ?? [])].sort((a, b) => b.brokers.length - a.brokers.length);
  if (!most || most.absent || most.brokers.includes(id) || next?.brokers.length === most.brokers.length) return null;
  return { kind: 'align', value: most.value, hot: x.hot };
}
