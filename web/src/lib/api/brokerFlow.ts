// What a broker carries and what goes through it (GET /clusters/{id}/brokers/{broker}/flow). Rates are a second; a field that is
// not measured is absent, never 0. See web/src/lib/api.ts, the façade.
import { enc, get } from './http';
import type { Dated } from './common';
import type { BoardRow } from './groups';

/** The bytes written or read through the broker. */
export interface FlowTotal {
  bytes: number;
  estimated?: boolean;
  /** One partition at least has no rate: the figure is a floor. */
  partial?: boolean;
}

/** What the folded lines and a line share. `partial`: one partition at least has no rate. */
interface FlowSums {
  leads: number;
  copies: number;
  size?: number;
  size_partial?: boolean;
  messages?: number;
  bytes?: number;
  copied_in?: number;
  copied_out?: number;
  partial?: boolean;
}

/** A topic, or a family of topics (`by`). `share`, `disk_share` and `hot.share` are percentages. */
export interface FlowRow extends FlowSums {
  name: string;
  /** Families only. */
  topics?: number;
  /** The partitions of the topic. */
  of?: number;
  disk_share?: number;
  share?: number;
  /** Absent: too many, the screen counts. Those led first, by rate. */
  parts?: { id: number; leads: boolean; messages?: number }[];
  hot?: { partition: number; messages: number; share: number };
}

/** The copies from or to the brokers of a rack; `first`: the bytes of it that are of the first line. */
export interface FlowRack {
  rack: string;
  bytes?: number;
  first?: number;
  partial?: boolean;
}

/** A consumer group that reads here; its lag is that of the whole group. */
export interface FlowGroup extends Partial<Pick<BoardRow, 'verdict' | 'behind' | 'level' | 'last_advance'>> {
  name: string;
  late?: boolean;
  messages?: number;
  bytes?: number;
  /** `row` absent: a folded line. */
  from?: { row?: string; bytes?: number }[];
  partial?: boolean;
}

export interface FlowDisk {
  dir: string;
  total?: number;
  used?: number;
  offline?: boolean;
  same_disk?: boolean;
  level?: 'warn' | 'bad';
  full_at?: number;
}

export interface BrokerFlow extends Dated {
  /** In the order of the map. */
  racks: string[];
  produced?: FlowTotal;
  read?: FlowTotal;
  messages?: number;
  messages_partial?: boolean;
  by: 'topic' | 'family';
  rows: FlowRow[];
  others?: FlowSums & { count: number };
  sizes_estimated?: boolean;
  shares_partial?: boolean;
  copied_in: FlowRack[];
  copied_out: FlowRack[];
  /** Absent until the server reads the consumer groups. */
  groups?: FlowGroup[];
  groups_others?: { count: number; late: number; bytes?: number; partial?: boolean };
  groups_total?: number;
  groups_late?: number;
  read_unknown?: 'rack_aware' | 'config_unread';
  /** A coordinator did not answer: the consumer groups, their counts and their sums are floors. */
  groups_partial?: boolean;
  coordinates?: number;
  disks: FlowDisk[];
  /** Percentages. */
  disk_limits: { warn: number; bad: number };
  /** The date of the rates when they are not those of now. */
  rates_at?: number;
  rates?: 'not_kept';
  rates_kept_ms?: number;
}

export const brokerFlowApi = {
  brokerFlow: (c: string, id: number, at?: number, s?: AbortSignal) => get<BrokerFlow>(`/clusters/${enc(c)}/brokers/${id}/flow`, { at }, s),
};
