// The values of one setting that sets a broker apart, as the stops of a rail, each with the brokers that hold it. Pure.
import type { BrokerSetting, MapRack } from '../../../lib/api/home';

export interface Stop {
  /** null: those brokers do not hold the key. */
  value: string | null;
  isDefault: boolean;
  /** This broker holds it. */
  mine: boolean;
  brokers: number[];
}

const order = (a: Stop, b: Stop) => {
  if (a.value === null || b.value === null) return a.value === null ? -1 : 1;
  return Number(a.value) - Number(b.value) || a.value.localeCompare(b.value);
};

/** The default of the release is a stop even when no broker holds it. */
export function stopsOf(x: BrokerSetting, id: number): Stop[] {
  const stops: Stop[] = (x.held ?? []).map((h) => ({
    value: h.absent ? null : h.value,
    isDefault: !h.absent && x.default !== undefined && h.value === x.default,
    mine: h.brokers.includes(id),
    brokers: h.brokers,
  }));
  if (x.default !== undefined && !stops.some((s) => s.isDefault)) stops.push({ value: x.default, isDefault: true, mine: false, brokers: [] });
  // A value that no order of numbers or words places (NaN) keeps its rank.
  return stops.sort((a, b) => order(a, b) || 0);
}

export type Change = 'waiting' | 'hot' | 'restart' | 'unsaid';

/** « Waits for a restart » is only said when the server proves it; what Kafka did not say is not guessed. */
export const changeOf = (x: BrokerSetting): Change => (x.state === 'waiting' ? 'waiting' : x.hot === undefined ? 'unsaid' : x.hot ? 'hot' : 'restart');

/** The keys with a sentence of their own, from the documentation of Kafka (broker configurations, 3.9). The others show their domain. */
export const EXPLAINED = [
  'auto.create.topics.enable',
  'default.replication.factor',
  'log.retention.hours',
  'log.segment.bytes',
  'message.max.bytes',
  'min.insync.replicas',
  'num.io.threads',
  'num.network.threads',
  'num.partitions',
  'num.replica.fetchers',
  'replica.fetch.max.bytes',
  'replica.lag.time.max.ms',
  'replica.socket.receive.buffer.bytes',
  'unclean.leader.election.enable',
] as const;
export const explained = (key: string): (typeof EXPLAINED)[number] | undefined => EXPLAINED.find((k) => k === key);

export interface RackOfBrokers {
  /** Empty: no rack, or the map is not read. */
  name: string;
  brokers: { id: number; /** Its settings were read and compared: only then is it ticked. */ compared: boolean }[];
}

/** The brokers by rack; the ones the comparison names and the map does not are kept, without a rack. */
export function alikeRacks(racks: MapRack[], compared: number[]): RackOfBrokers[] {
  const out = racks.map((r) => ({ name: r.name, brokers: r.machines.flatMap((m) => m.brokers.map((b) => b.id)).sort((a, b) => a - b) }));
  const placed = new Set(out.flatMap((r) => r.brokers));
  const rest = compared.filter((b) => !placed.has(b)).sort((a, b) => a - b);
  if (rest.length) out.push({ name: '', brokers: rest });
  return out.filter((r) => r.brokers.length).map((r) => ({ name: r.name, brokers: r.brokers.map((id) => ({ id, compared: compared.includes(id) })) }));
}
