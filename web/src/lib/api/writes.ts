// What the axis Write of the physical view and the Health of a broker read: how long a write takes, step by step, and what to do about it
// (`writes`), and how well the producers fill their batches (`batching`). Durations are ms, rates per second, shares 0 to 1, dates ms.
// An absent field is not measured, never 0.
import type { Dated } from './common';
import { get } from './http';

/** `slow`: a broker stands out (rule 1); `high`: more than the limit, no verdict (rule 2); `quiet`: under one write a second; `unknown`: not measured; `silent`: the agent is mute; `empty`: no partition. */
export type WriteState = 'slow' | 'high' | 'ok' | 'quiet' | 'unknown' | 'silent' | 'empty';
export type WriteStep = 'queue' | 'leader' | 'copies' | 'response';
export const WRITE_STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
export type WriteAdviceCode = 'follower' | 'fetchers' | 'network_racks' | 'handlers' | 'relieve' | 'check_cpu' | 'check_gc' | 'leader_disk' | 'networks' | 'quota';

/** The advice of a broker: `broker` is the one it is about, `key` and `value` the setting to change when there is one (`value` is the value of `key`). */
export interface WriteAdvice {
  code: WriteAdviceCode;
  broker?: number;
  key?: string;
  value?: number | string;
  /** How many times more than the others (copies carried, batches received); absent under 1.5. */
  times?: number;
  /** The processor is the machine's, not the broker's own process: `relieve`, it is to be lightened (full); `check_cpu`, it is to be looked at first (Koncierge does not read it), and `key` is the threads setting to try if it is free. */
  machine?: boolean;
  /** `follower` only: its time as a leader (ms) and the median of the others, when that is why it is named; absent when it is the only copy that those who wait have in common. */
  leader_ms?: number;
  others_ms?: number;
}

export interface WriteBroker {
  id: number;
  rack?: string;
  state: WriteState;
  mean_ms?: number;
  usual_ms?: number;
  p99_ms?: number;
  /** ms: since when it is slow. */
  since?: number;
  steps?: Partial<Record<WriteStep, number>>;
  step?: WriteStep;
  /** The broker it waits for, when one stands out. */
  waits_for?: number;
  /** Batches written a second. */
  lots?: number;
  partitions_read?: number;
  /** Partitions it leads, and the followers of those, with the partitions each one follows. */
  led?: number;
  followers?: { broker: number; partitions: number }[];
  messages_per_lot?: number;
  bytes_per_lot?: number;
  queue_size?: number;
  queue_max?: number;
  handlers?: number;
  handlers_busy?: number;
  networks?: number;
  network_busy?: number;
  cpu?: number;
  /** The processor of its machine, when `cpu` is the broker's own process. */
  machine_cpu?: number;
  throttle_ms?: number;
  acks_all?: boolean | number;
  fetchers?: number;
  advice?: WriteAdvice;
}

/** GET writes?at=. */
export interface Writes extends Dated {
  limit_ms?: number;
  state: WriteState;
  mean_ms?: number;
  usual_ms?: number;
  since?: number;
  lots?: number;
  messages_per_lot?: number;
  bytes_per_lot?: number;
  busiest?: { broker: number; pool: string; busy: number };
  /** The broker that makes the others wait, the step where it loses its time, and the brokers that wait. */
  cause?: { broker?: number; step?: WriteStep; waiting?: number[] };
  brokers: WriteBroker[] | null;
}

/** What the server says of the lots: to regroup, to regroup but too little to count, too few messages at a time, or well filled. */
export type BatchState = 'regroup' | 'little' | 'few' | 'full';

export interface BatchTopic {
  topic: string;
  partitions: number;
  messages: number;
  lots: number;
  messages_per_lot?: number;
  bytes_per_lot?: number;
  message_bytes?: number;
  target_bytes?: number;
  target_messages?: number;
  /** What a lot would hold at most if the messages have a key; present only when it is under `target_messages`. */
  keyed_messages?: number;
  target_lots?: number;
  wait_ms?: number;
  regroup?: boolean;
  state?: BatchState;
  /** Why `pipeline_batch_size`: messages × partitions (`key`), or messages × the topics to regroup (`topics`). */
  logstash?: { batch_size?: number; buffer_memory?: number; linger_ms?: number; pipeline_batch_size?: number; pipeline_for?: 'key' | 'topics'; pipeline_wait_ms?: number; pipeline_wait_4_workers_ms?: number; worker_bytes?: number };
}

/** GET batching?at=. */
export interface Batching extends Dated {
  measured: boolean;
  window_s?: number;
  lots?: number;
  judged?: number;
  regroup?: number;
  state?: BatchState;
  /** The part (0 to 1) of the lots of the cluster that the topics to regroup would spare together. */
  spared?: number;
  /** Only the most written topics were read: `spared` is then a share of their lots, `judged` their count. */
  partial?: boolean;
  topics: BatchTopic[] | null;
}

const path = (c: string) => `/clusters/${encodeURIComponent(c)}`;

export const writesApi = {
  writes: (c: string, at?: number, s?: AbortSignal) => get<Writes>(`${path(c)}/writes`, { at }, s),
  batching: (c: string, at?: number, s?: AbortSignal) => get<Batching>(`${path(c)}/batching`, { at }, s),
};
