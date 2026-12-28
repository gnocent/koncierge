// What goes through a broker, a machine or a rack (`GET /clusters/{id}/through`, contract `through.yaml`). Bytes per second, one value per
// column from `from` to `to`; null is not collected and an absent field is not measured, never 0.
import type { Dated } from './common.ts';
import { enc, get } from './http.ts';

export type Scope = 'broker' | 'machine' | 'rack';
export type Rates = (number | null)[];

export interface ThroughFlow {
  written: Rates;
  read?: Rates;
  copied: Rates;
  estimated: boolean;
  partial?: boolean;
  /** The copied sum leaves something out: it is a minimum. */
  copied_partial?: boolean;
  read_unknown?: 'rack_aware' | 'config_unread';
  usual?: { written?: Rates; read?: Rates };
  ratio?: number;
  usual_missing?: 'short_history' | 'few_days';
  age_days?: number;
}

export interface ThroughBroker {
  id: number;
  machine: string;
  leaders: number;
  written: Rates;
  read?: Rates;
  estimated: boolean;
  mute_since?: number;
  usual?: Rates;
  /** The last column of what it writes or serves is short of something. */
  partial?: boolean;
  top?: { topic?: string; share?: number };
}

export interface ThroughRacks {
  state: 'ok' | 'alone' | 'undeclared';
  expected?: number;
  rows?: { name: string; share: Rates; usual?: Rates }[];
  partial_cols?: number[];
}

export interface ThroughCrossing {
  sent?: Rates;
  received?: Rates;
  by?: { rack: string; sent?: number; received?: number }[];
  /** What is sent leaves a broker out: it is a minimum. */
  sent_partial?: boolean;
  partial_cols?: number[];
}

export interface ThroughOdd { n?: number; topic?: string; ratio?: number }

export interface ThroughTopic {
  key: string;
  kind: 'topic' | 'family';
  topics?: number;
  led?: number;
  partitions?: number;
  share?: number;
  partial?: boolean;
  /** The columns where the values are a minimum. */
  partial_cols?: number[];
  written: Rates;
  read?: Rates;
  usual?: Rates;
  ratio?: number;
  odd_since?: number;
  odd?: ThroughOdd;
  hot?: { partition?: number; rate?: number; share?: number };
  unit?: 'msgs';
}

export interface ThroughTopics {
  total: number;
  families?: number;
  leaders?: 'now';
  unsized?: number;
  /** The line that carries most, whether or not it is among the rows. */
  first?: { kind: 'topic' | 'family'; key: string; share?: number };
  odd_partial?: boolean;
  rows: ThroughTopic[];
  others?: { n?: number; odd?: ThroughOdd; partial?: boolean; partial_cols?: number[]; written?: Rates; read?: Rates; usual?: Rates; ratio?: number };
}

export interface ThroughGroup {
  name: string;
  topics?: number;
  partial?: boolean;
  read?: Rates;
  wanted?: Rates;
  behind_ms?: number;
  late?: boolean;
  stopped_at?: number;
  /** Stopped, with or without the date of its last advance. */
  stopped?: boolean;
  /** The age of its oldest unread message is not known. */
  lag_unknown?: boolean;
  unread?: number;
}

export interface ThroughGroups {
  total: number;
  late: number;
  stopped: number;
  rows?: ThroughGroup[];
  others?: { n?: number; late?: number; partial?: boolean; read?: Rates; wanted?: Rates };
}

export interface Through extends Dated {
  /** The first capture kept of the cluster (ms): the screen adds it, so that nothing is said measured before it. */
  began?: number;
  from: number;
  to: number;
  cols: number;
  flow: ThroughFlow;
  brokers?: ThroughBroker[];
  racks?: ThroughRacks;
  crossing?: ThroughCrossing;
  topics?: ThroughTopics;
  groups?: ThroughGroups;
}

export interface ThroughQuery {
  scope: Scope;
  name: string;
  from?: number;
  to?: number;
  cols?: number;
  rows?: number;
  family?: string;
  q?: string;
  at?: number;
}

export const throughApi = {
  through: (cluster: string, p: ThroughQuery, signal?: AbortSignal) => get<Through>(`/clusters/${enc(cluster)}/through`, { ...p }, signal),
};
