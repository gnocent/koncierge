// The eligible leader replicas (ELR, KIP-966; Kafka 4.x) of the partitions of a topic: the
// sentence that says what the ELR of a degraded partition mean. `elr` is absent when it was not
// read, `[]` when it was read and is empty.
import type { PartitionInfo } from './api';
import { t, tn } from './i18n';
import { orList } from './issues';

/** True when at least one partition of the topic has its ELR read: the column and the tint exist only then. */
export const hasElr = (partitions: PartitionInfo[] | null | undefined): boolean => !!partitions?.some((p) => p.elr !== undefined);

export interface ElrSay {
  text: string;
  /** No ELR left: only the last known leader, or an unclean election, can reopen the partition. */
  hard: boolean;
}

/** What the ELR say of a partition that is offline or under the min ISR; null when they say nothing that helps. */
export function elrSay(p: PartitionInfo, minIsr: number): ElrSay | null {
  // The partition tells what it needs in sync (bounded to its copies from Kafka 3.7); the minimum of the topic stands for older servers.
  if (p.elr === undefined) return null;
  const offline = p.leader < 0;
  if (!offline && p.isr.length >= Math.max(p.need ?? minIsr, 1)) return null;
  if (p.elr.length > 0) {
    return offline
      ? { text: t('partitions.say.offline', { b: orList(p.elr) }), hard: false }
      : { text: tn('partitions.say.underMin', p.elr.length, { b: orList(p.elr) }), hard: false };
  }
  const last = p.last_known_elr ?? [];
  if (offline && last.length > 0) return { text: tn('partitions.say.last', last.length, { b: orList(last) }), hard: true };
  return null;
}
