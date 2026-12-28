// What an alert is about, by its type. Pure: no DOM, no word.

import type { FollowedAlert } from './api/alerts';

export type AlertObject = 'topic' | 'group' | 'broker';

const OF_BROKER = new Set(['rack_lost', 'machine_lost', 'broker_lost', 'broker_mute', 'disk_full', 'disk_imbalance', 'log_dir_offline', 'leaders_not_preferred']);
const OF_GROUP = new Set(['stopped_with_lag', 'growing_lag', 'group_late', 'retention_risk', 'group_no_position']);
const OF_TOPIC = new Set(['partitions_offline', 'under_min_isr', 'replicas_out_of_isr', 'reassignment', 'exposed_broker', 'exposed_machine', 'exposed_rack', 'no_reader', 'move_paused', 'replay_paused']);

/** What an alert is about, by its type; an alert about the cluster itself (the collection, the storage) is about none of the three. */
export const objectOf = (kind: string): AlertObject | undefined => (OF_BROKER.has(kind) ? 'broker' : OF_GROUP.has(kind) ? 'group' : OF_TOPIC.has(kind) ? 'topic' : undefined);

/** What an alert is about. One of the whole cluster may list brokers by their number (a silent agent, a full disk, busy threads), or machines: they are its objects. */
export function objectOfAlert(a: Partial<Pick<FollowedAlert, 'kind' | 'object' | 'items' | 'total'>>): FollowedAlert['object'] | undefined {
  const l = a.items ?? [];
  if ((a.object && a.object.kind !== 'cluster') || !l.length) return a.object;
  const kind = l.every((n) => /^\d+$/.test(n)) ? 'broker' : a.kind === 'host_agent_silent' ? 'machine' : undefined;
  if (!kind) return a.object;
  const n = Math.max(a.total ?? 1, l.length);
  return { kind, n, ...(n === 1 ? { name: l[0] } : {}) };
}
