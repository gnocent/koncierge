// Types and calls of the domain "cleanup" of the koncierge REST API: the topics and the consumer groups that no longer serve.
// Dates here are ISO strings (RFC 3339), as the server writes them.
import { enc, get } from './http';
import type { ACL } from './security';

export type CleanupReason = 'never_written' | 'empty' | 'idle' | 'no_reader' | 'no_members' | 'topic_deleted';

export interface CleanupCandidate {
  kind: 'topic' | 'group' | 'acl';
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
  family?: string;
  /** The checks of the object; a gate that has no meaning for its kind is absent. */
  gates?: { read?: CleanupGate; written?: CleanupGate; used?: CleanupGate };
  /** Messages a topic keeps; absent when the offsets were not read. */
  messages?: number;
  /** Kind `acl`: the whole ACL, the one the deletion takes. */
  acl?: ACL;
  /** The latest consumer group that read the topic and no longer lives. */
  last_reader?: { group: string; at?: number };
}

export interface CleanupGate {
  state: 'passed' | 'held' | 'unknown';
  /** Why it holds or is not known; absent when passed. */
  code?: string;
  name?: string;
  /** Unix ms. */
  at?: number;
}

export interface CleanupFamily {
  kind: 'topic' | 'group' | 'acl';
  name: string;
  count: number;
  ready: number;
  /** Held objects by the first gate that stops them: read, written, used. */
  held: number[];
  bytes: number;
  ready_bytes: number;
  partitions: number;
}

export interface CleanupTotal {
  candidates: number;
  partitions: number;
  bytes: number;
}

export interface CleanupContext {
  offsets_retention_minutes?: number;
  observed_days?: number;
  /** The collection has not watched for the delay yet: there is then no candidate. */
  too_short?: boolean;
  /** Why no ACL is judged; absent when they are. */
  acls?: string;
  /** With `too_short`: when it will have, epoch ms. */
  judgeable_from?: number;
  collected_at: string;
  cluster_bytes: number;
  topics_total: number;
  topics_partitions: number;
  groups_total: number;
  groups_incomplete: boolean;
}

export interface CleanupKept {
  name: string;
  reader?: string;
  /** Its last write, Unix ms. */
  written?: number;
  partitions: number;
  bytes?: number;
}

export interface CleanupReport {
  candidates: CleanupCandidate[];
  totals: CleanupTotal & { by_reason: Record<string, CleanupTotal>; topic_partitions: number };
  context: CleanupContext;
  kept: CleanupKept[];
  kept_total: number;
  /** Objects stopped by a gate, 200 at most. */
  held: CleanupCandidate[];
  held_total: number;
  families: CleanupFamily[];
}

export const cleanupApi = {
  /** What no longer serves on a cluster, from the collection alone; `idleDays` is the delay without activity (1 to 365, 30 by default). */
  cleanup: (c: string, idleDays?: number, s?: AbortSignal) => get<CleanupReport>(`/clusters/${enc(c)}/cleanup`, { idle_days: idleDays }, s),
};
