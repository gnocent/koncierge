// Types and calls of the domain "cleanup" of the koncierge REST API: the topics and the consumer groups that no longer serve.
// Dates here are ISO strings (RFC 3339), as the server writes them.
import { enc, get } from './http';

export type CleanupReason = 'never_written' | 'empty' | 'idle' | 'no_reader' | 'no_members';

export interface CleanupCandidate {
  kind: 'topic' | 'group';
  name: string;
  reason: CleanupReason;
  /** The last activity known; absent when none was observed. */
  since?: string;
  /** When no activity was observed: the days since Koncierge watches the cluster. */
  since_at_least_days?: number;
  /** Partitions of a topic, or partitions on which a group has offsets. */
  partitions: number;
  /** Disk given back, replicas included; absent when the sizes are not collected. */
  bytes?: number;
}

export interface CleanupTotal {
  candidates: number;
  partitions: number;
  bytes: number;
}

export interface CleanupContext {
  offsets_retention_minutes?: number;
  observed_days?: number;
  collected_at: string;
  cluster_bytes: number;
  topics_total: number;
  topics_partitions: number;
  groups_total: number;
  groups_incomplete: boolean;
}

export interface CleanupKept {
  name: string;
  partitions: number;
  bytes?: number;
}

export interface CleanupReport {
  candidates: CleanupCandidate[];
  totals: CleanupTotal & { by_reason: Record<string, CleanupTotal> };
  context: CleanupContext;
  kept: CleanupKept[];
  kept_total: number;
}

export const cleanupApi = {
  /** What no longer serves on a cluster, from the collection alone; `idleDays` is the delay without activity (1 to 365, 30 by default). */
  cleanup: (c: string, idleDays?: number, s?: AbortSignal) => get<CleanupReport>(`/clusters/${enc(c)}/cleanup`, { idle_days: idleDays }, s),
};
