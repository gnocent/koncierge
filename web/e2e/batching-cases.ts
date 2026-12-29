// The answers of GET /clusters/{id}/batching that the specs of the axis Lots put in the place of the route. The figures are those the server gives
// of the simulated cluster (logs of 10 KiB at one message a lot, events of 700 bytes at 4.6 a lot), rounded.
import type { Batching, BatchTopic } from '../src/lib/api/writes.ts';

export const BATCH_CASES = ['small', 'big', 'none', 'unmeasured', 'little', 'twenty', 'young', 'long', 'one', 'second', 'alike', 'slow', 'trickle', 'keyed', 'few', 'partial'] as const;
export type BatchCase = (typeof BATCH_CASES)[number];

const round = (n: number) => Math.round(n * 100) / 100;

/** A topic sending `per` messages a lot of `size` bytes, `rate` lots a second, with the target the server would give. */
function topic(name: string, size: number, per: number, rate: number, more: Partial<BatchTopic> = {}): BatchTopic {
  const target = size * 10 > 16384 ? (size * 10 > 128 * 1024 ? (size * 10 > 256 * 1024 ? 512 : 256) : 128) * 1024 : 16384;
  const targetMessages = Math.max(1, Math.floor(target / size));
  const messages = rate * per;
  const targetLots = Math.max(0.1, messages / targetMessages);
  // What the server gives for Logstash (checked against diag.Batching): above 1,6 KiB a message, batch_size; then what the 48 partitions share when the messages have
  // a key, with linger_ms from 500 up.
  const big: Record<number, { pipeline: number; worker: number }> = { 10_240: { pipeline: 580, worker: 5_939_200 }, 3_000: { pipeline: 860, worker: 2_580_000 }, 60_000: { pipeline: 270, worker: 16_200_000 } };
  const pb = big[size] ?? { pipeline: 580, worker: Math.round(size * 580) };
  const small = Math.round((targetMessages * 48) / 100) * 100;
  // How long the messages of that batch take to arrive, to two figures as the server rounds it.
  const fills = (batch: number) => Number(((batch / messages) * 1000).toPrecision(2));
  // With one worker, and with four when each receives 20 messages a second.
  const waits = (batch: number) => ({ pipeline_wait_ms: fills(batch), ...(messages >= 80 ? { pipeline_wait_4_workers_ms: fills(4 * batch) } : {}) });
  const logstash =
    size > 1638
      ? { batch_size: 131072, buffer_memory: 67108864, ...(pb.pipeline >= 500 ? { linger_ms: 20 } : {}), pipeline_batch_size: pb.pipeline, pipeline_for: 'key' as const, ...waits(pb.pipeline), worker_bytes: pb.worker }
      : { linger_ms: 20, pipeline_batch_size: small, pipeline_for: 'key' as const, ...waits(small), worker_bytes: Math.round(size * small) };
  return {
    topic: name, partitions: 48, logstash, messages: round(messages), lots: rate, messages_per_lot: per, bytes_per_lot: Math.round(per * size), message_bytes: size, target_bytes: target, target_messages: targetMessages,
    target_lots: round(targetLots), ...(targetMessages > per ? { wait_ms: round((targetMessages / (messages / 48)) * 1000) } : {}), regroup: rate / targetLots >= 2, ...more,
  };
}

/** What the server says of each topic and of the cluster: the state of a topic not to regroup is `full` unless the case says otherwise. */
const answer = (list: BatchTopic[], more: Partial<Batching> = {}, judged = list.length + 10): Batching => {
  const topics = list.map((t) => ({ ...t, state: t.state ?? (t.regroup ? ('regroup' as const) : ('full' as const)) }));
  const regroup = topics.filter((t) => t.regroup).length;
  const state = regroup ? 'regroup' : topics.some((t) => t.state === 'little') ? 'little' : topics.some((t) => t.state === 'few') ? 'few' : 'full';
  const lots = topics.reduce((a, t) => a + t.lots, 0);
  // The share of the lots of the cluster that the topics to regroup spare together, as the server counts it.
  const spared = regroup ? Math.round((topics.filter((t) => t.regroup).reduce((a, t) => a + t.lots - (t.target_lots ?? t.lots), 0) / lots) * 1000) / 1000 : undefined;
  return { at: Date.now(), measured: true, window_s: 900, lots, judged, regroup, state, ...(spared === undefined ? {} : { spared }), topics, ...more };
};

export function batchingCase(kind: BatchCase): Batching {
  switch (kind) {
    case 'small':
      return answer([topic('web.clickstream.raw.v1', 700, 4.6, 955), topic('audit.user-actions.v1', 700, 1, 91), topic('orders.v1', 700, 22, 4, { regroup: false })]);
    case 'big':
      return answer([topic('logs.application.v1', 10_240, 1, 640), topic('web.events.v1', 3_000, 4.3, 210), topic('media.thumbnails.v1', 60_000, 1, 120)]);
    case 'none':
      return answer([topic('orders.v1', 700, 22, 4, { regroup: false })], {}, 12);
    case 'little':
      return answer([topic('web.clickstream.raw.v1', 700, 4.6, 955), topic('orders.v1', 700, 4.6, 100, { regroup: false, state: 'little' })]);
    case 'unmeasured':
      return { at: Date.now(), measured: false, topics: [] };
    case 'twenty':
      return answer(Array.from({ length: 22 }, (_, i) => topic(`team${i + 1}.events.v1`, 700, 1 + (i % 5), 900 - i * 30)), {}, 30);
    case 'young':
      return answer([topic('web.clickstream.raw.v1', 700, 4.6, 955)], { window_s: 420 });
    case 'long':
      return answer([topic('entreprise.domaine-paiements.flux-temps-reel.transactions.interbancaires.v1', 700, 4.6, 955), topic('audit.user-actions.v1', 700, 1, 91)]);
    // The server limits the messages aimed at to what a partition receives in a second: 7 messages of 10 KiB, 70 KiB for a target of 128 KiB.
    case 'second':
      return answer([topic('logs.application.v1', 10_240, 1, 640, { target_messages: 7, target_lots: 640 / 7 })]);
    // 25 topics of logs alike, 10 messages a second each on 6 partitions: judged one by one nothing, together a lot. The pipeline is shared by the 25.
    case 'alike':
      return answer(
        Array.from({ length: 25 }, (_, i) => topic(`logs.service${String(i + 1).padStart(2, '0')}.v1`, 10_240, 1, 10, { partitions: 6, target_messages: 10, target_lots: 1, wait_ms: 1000, keyed_messages: 1, logstash: { batch_size: 131072, linger_ms: 20, pipeline_batch_size: 500, pipeline_for: 'topics', pipeline_wait_ms: 2000, pipeline_wait_4_workers_ms: 8000, worker_bytes: 5_120_000 } })),
        { spared: 0.9 },
        35,
      );
    // 10 topics alike, 60 messages a second in all: four workers would receive 15 each, under what makes them wait for a full batch.
    case 'slow':
      return answer(
        Array.from({ length: 10 }, (_, i) => topic(`logs.service${String(i + 1).padStart(2, '0')}.v1`, 10_240, 1, 6, { partitions: 6, target_messages: 6, target_lots: 1, wait_ms: 1000, keyed_messages: 1, logstash: { batch_size: 131072, linger_ms: 20, pipeline_batch_size: 500, pipeline_for: 'topics', pipeline_wait_ms: 8300, worker_bytes: 5_120_000 } })),
        { spared: 0.769 },
        12,
      );
    // One topic on 48 partitions at 60 messages a second: without a key Logstash fills one partition at a time, a lot holds one message. No pipeline to set.
    case 'trickle':
      return answer([topic('logs.application.v1', 10_240, 1, 60, { target_messages: 12, target_lots: 5, wait_ms: 200, keyed_messages: 1, logstash: { batch_size: 131072, worker_bytes: 1_280_000 } })], { spared: 0.917 }, 11);
    // 240 messages a second on 48 partitions: a key would let a lot hold 5 messages.
    case 'keyed':
      return answer([topic('logs.application.v1', 10_240, 1, 240, { target_messages: 12, target_lots: 20, wait_ms: 50, keyed_messages: 5, logstash: { batch_size: 131072, linger_ms: 20, pipeline_batch_size: 500, pipeline_for: 'key', pipeline_wait_ms: 2100, pipeline_wait_4_workers_ms: 8300, worker_bytes: 5_120_000 } })], { spared: 0.917 }, 11);
    // Nothing to regroup at this rate: lots not full, but too few messages at a time.
    case 'few':
      return answer([topic('orders.v1', 700, 1, 30, { regroup: false, state: 'few' })], {}, 12);
    // The server read the 50 most written topics of a larger cluster: 12 of them to regroup, the share spared is that of their lots.
    case 'partial':
      return answer(Array.from({ length: 12 }, (_, i) => topic(`logs.service${String(i + 1).padStart(2, '0')}.v1`, 10_240, 1, 100 - i * 5)), { spared: 0.9, partial: true }, 50);
    case 'one':
      return answer([topic('web.clickstream.raw.v1', 700, 4.6, 955)]);
  }
}
