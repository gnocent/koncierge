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
  /** family_outlier only: bytes on the disks by topic; a topic whose size was not read has no entry. */
  object_bytes?: Record<string, number>;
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

export type CheckState = 'found' | 'unjudged' | 'partial' | 'nothing' | 'passed';

/** What one of the six checks looked at; `unit` says what judged, unread, old and of count. */
export interface CheckStatus {
  check: CheckId;
  state: CheckState;
  level?: CheckSeverity;
  unit: 'brokers' | 'topics';
  judged: number;
  unread: number;
  old: number;
  old_at?: number;
  of: number;
  /** Distinct brokers, or topics for family_outlier, apart from the others. */
  apart?: number;
  /** min_isr_one only: topics under 3 replicas (not looked at) and under reassignment (not judged yet). */
  few?: number;
  moving?: number;
  /** listeners_differ only: brokers read that announce no address. */
  no_address?: number;
  /** unclean_election only. */
  topics?: { judged: number; unread: number; old: number; of: number };
  key?: string;
  value?: string;
  allowed_by?: number;
  tracked?: number;
  families?: { same: number; apart: number; no_majority: number; partial: number; small: number };
}

export interface PopulationBroker {
  id: number;
  rack: string;
  config: 'read' | 'old' | 'unread';
  config_at?: number;
  reason?: 'denied' | 'unreachable';
  apart: CheckId[];
  /** The checks of the brokers that could not look at this one. */
  unjudged?: CheckId[];
}

export interface PopulationFamily {
  name: string;
  declared: boolean;
  state: 'apart' | 'no_majority' | 'partial' | 'small' | 'same';
  topics: number;
  unread: number;
  excluded: string[];
  excluded_total: number;
  unread_keys?: Record<string, number>;
  compared: { key: string; value?: string; count: number; of: number }[];
}

export interface PopulationTopic {
  name: string;
  /** Rank in `families`. */
  family?: number;
  left_out?: 'internal' | 'streams' | 'dead_letter';
  min_isr?: number;
  replicas?: number;
  /** Absent when good. */
  copies?: 'weak' | 'few' | 'moving' | 'unread';
  unclean?: boolean;
  /** The settings on which it is not compared with its family. */
  uncompared?: string[];
}

export interface ChecksPopulation {
  brokers: PopulationBroker[];
  families: PopulationFamily[];
  /** How many families there are: `families` lists 200 at most. */
  families_total?: number;
  topics: PopulationTopic[];
  copies: { ok: number; weak: number; few: number; moving: number; unread: number };
  topics_total: number;
}

/** GET …/checks?population=1. */
export interface ChecksFull extends ChecksReport {
  answered_at: number;
  checks: CheckStatus[];
  population: ChecksPopulation;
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
  /** The configurations found abnormal on a cluster, and what each of the six checks looked at, from the latest reading. */
  checksFull: (c: string, s?: AbortSignal) => get<ChecksFull>(`/clusters/${enc(c)}/checks`, { population: 1 }, s),
  /** The morning check of every cluster the caller sees. */
  checksMorning: (s?: AbortSignal) => get<ChecksMorning>('/checks/morning', {}, s),
};
