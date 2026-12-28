// What the last capture shows that Koncierge did not start: reassignments and throttles (GET moves/outside).
import type { MoveGiver, MoveReceiver } from './actions';
import { enc, get } from './http';

export interface OutsideMove {
  partition: number;
  adding?: number[];
  removing?: number[];
  to: number[];
  /** Bytes of the replica and bytes copied; absent when not read. */
  size?: number;
  copied?: number;
}

export interface OutsideTopicMoves {
  topic: string;
  partitions: number;
  parts: OutsideMove[];
}

export interface OutsideThrottledTopic {
  topic: string;
  leader?: string;
  follower?: string;
  /** A list is `*`: every replica of the topic. */
  star?: boolean;
  replicas: number;
  /** The job of Koncierge that ended leaving this throttle (reason throttle_left). */
  job?: number;
  at?: number;
}

export interface OutsideBroker {
  id: number;
  leader?: number;
  follower?: number;
  at?: number;
}

export interface Outside {
  moves_at: number;
  moves_unread?: boolean;
  move_partitions: number;
  move_topics: number;
  moves: OutsideTopicMoves[];
  moves_truncated?: boolean;
  throttle_at?: number;
  throttle_topics: number;
  throttle_replicas: number;
  topics: OutsideThrottledTopic[];
  topics_truncated?: boolean;
  brokers: OutsideBroker[];
  brokers_total?: number;
  brokers_truncated?: boolean;
  receivers?: MoveReceiver[];
  givers?: MoveGiver[];
  /** The reassignments finished since `since_ms`, 200 at most; `arrived` counts them all. */
  arrivals?: { topic: string; partition: number; from: number[]; to: number[]; size: number }[];
  arrived?: number;
  since_ms?: number;
}

export const outsideApi = {
  /** What no job of Koncierge accounts for; `all` lifts the limits of the panel to those of a form. */
  outside: (c: string, all = false, s?: AbortSignal) => get<Outside>(`/clusters/${enc(c)}/moves/outside`, all ? { all: '1' } : {}, s),
};

/** The preview of a placement.cancel (`after` of its plan). */
export interface CancelView {
  at: number;
  asked: number;
  partitions: number;
  finished: number;
  moved: number;
  unclean: number;
  preferred: number;
  topics: { topic: string; partitions: number; parts: { partition: number; now: number[]; back: number[] }[]; copied: number; to_copy: number; sized: boolean }[];
  topics_total: number;
  /** Bytes already copied (lost by the cancel) and to copy, from the sizes collected; `sized` false: some size is unknown. */
  copied: number;
  to_copy: number;
  sized: boolean;
  left?: { topic: string; partition: number; reason: string }[];
}

/** What a placement.cancel gave back. `unknown`: the connection was cut, a batch has no answer. */
export interface CancelOutcome {
  status: 'done' | 'partial' | 'unknown';
  cancelled: number;
  skipped: number;
  refused: { code: string; text?: string; n: number; objects: string[] }[];
  unknown: number;
  not_sent: number;
  error?: string;
}

/** The preview of a placement.unthrottle (`after` of its plan): what the removal takes off, read on the cluster at that moment. */
export interface UnthrottleView {
  at: number;
  topics: { topic: string; leader?: string; follower?: string }[];
  brokers: { id: number; leader?: string; follower?: string }[];
  /** Objects named that carry no throttle any more, and topics that no longer exist. */
  clean: number;
  gone: number;
  /** Brokers that carry only the rate set for all of them: left as they are. */
  default?: { id: number; leader?: string; follower?: string }[];
}

/** What a placement.unthrottle gave back. */
export interface UnthrottleOutcome {
  status: 'done' | 'partial' | 'unknown';
  removed: number;
  skipped: number;
  refused: { code: string; text?: string; n: number; objects: string[] }[];
  unknown: number;
  not_sent: number;
  error?: string;
}
