// Types and calls of the domain "checks" of the koncierge REST API (see web/src/lib/api.ts, the façade): the checks of the configuration.
import { enc, get } from './http';
import type { FleetState } from './home';

export type CheckId = 'broker_config_differs' | 'listeners_differ' | 'unclean_election' | 'min_isr_one' | 'auto_create' | 'family_outlier';
export type CheckSeverity = 'severe' | 'warn' | 'info';
export type CheckScope = 'cluster' | 'broker' | 'topic' | 'family';

/** One value found for a setting and the objects that carry it (`objects` is bounded, `total` says how many there were). */
export interface CheckValue {
  value: string;
  absent?: boolean;
  objects: string[];
  total: number;
}

/** One configuration found abnormal. */
export interface CheckFinding {
  check: CheckId;
  severity: CheckSeverity;
  scope: CheckScope;
  objects: string[];
  total: number;
  expected: string;
  found: string;
  remedy?: string;
  key?: string;
  values?: CheckValue[];
  majority_value?: string;
  majority_absent?: boolean;
  /** 0 when there is no majority. */
  majority_count?: number;
  /** How many objects were compared. */
  of?: number;
  /** True when no value is held by more brokers than every other: nobody is the culprit. */
  tie?: boolean;
  /** family_outlier only. */
  family?: string;
  declared?: boolean;
  /** Retention found and the majority's, in ms; absent when without limit. */
  value_ms?: number;
  majority_ms?: number;
  excluded?: string[];
  excluded_total?: number;
  /** min_isr_one only: the partitions of each topic of `objects`. */
  object_partitions?: Record<string, number>;
}

export interface CheckSkipped {
  check: CheckId;
  reason: 'config_unread' | 'no_majority' | 'no_broker_read' | 'replication_unread';
  detail?: string;
}

/** GET /api/v1/clusters/{id}/checks: the latest reading, dated `at`. */
export interface ChecksReport {
  at: number;
  live: boolean;
  findings: CheckFinding[];
  skipped: CheckSkipped[];
}

export interface MorningConfig {
  /** When the reading judged was made (epoch ms). */
  at: number;
  severe: number;
  warn: number;
  info: number;
  /** How many of the six checks could not be judged on that reading. */
  unjudged: number;
}

/** One cluster of the morning check; `config` is absent when no topology was ever read. */
export interface MorningCluster {
  id: string;
  name: string;
  environment: string;
  state: FleetState;
  last_contact?: number;
  error?: string;
  config?: MorningConfig;
}

/** GET /api/v1/checks/morning. */
export interface ChecksMorning {
  at: number;
  clusters: MorningCluster[];
}

export const checksApi = {
  /** The configurations found abnormal on a cluster, from the latest reading (the past is not judged). */
  checks: (c: string, s?: AbortSignal) => get<ChecksReport>(`/clusters/${enc(c)}/checks`, {}, s),
  /** The morning check of every cluster the caller sees. */
  checksMorning: (s?: AbortSignal) => get<ChecksMorning>('/checks/morning', {}, s),
};
