// Topics, axis Lots, « Que faire ? » of the topic chosen: what to say, and the Logstash settings to copy. Pure: the figures are those of GET batching
// (`logstash` is the server's, never recomputed here); one that is absent is not written, the default of Logstash being enough.
import type { BatchState, BatchTopic } from '../../../lib/api/writes';
import { loose } from '../../../lib/boldNames.ts';

/** A batch of the pipeline that takes this long to fill is said, in ms: a message may wait that long with one worker, and four times as long with four. */
export const FILL_SAID = 250;

export type LotKind = 'fine' | 'little' | 'few' | 'unmeasured' | 'logstash';
export interface LotAdvice {
  kind: LotKind;
  /** The settings to copy, for `logstash`. */
  command?: string;
  /** How long a message may wait with one worker while the batch of the pipeline fills, in ms, said only from FILL_SAID. */
  fill?: number;
  /** The same with four workers; absent when their batches leave before they are full. */
  fill4?: number;
  /** The batch.size of another producer, in bytes. */
  target?: number;
  /** With a key (message_key) the lots would stay small. */
  keyed?: boolean;
}

type Say = (key: string, vars?: Record<string, string | number>) => string;

/** Whether messages × partitions gives the batch size written, within 5 %. */
function productHolds(t: BatchTopic, written: number): boolean {
  const m = t.keyed_messages ?? t.target_messages;
  return m !== undefined && Math.abs(m * t.partitions - written) <= written * 0.05;
}

/** With a key a worker shares its batch between the partitions: the lots stay small when what a partition receives while that batch fills (in a second when no
 *  batch is said) is less than half a lot, a lot filled to half being full for the server. */
function smallWithKey(t: BatchTopic): boolean {
  if (t.keyed_messages === undefined || t.target_messages === undefined) return false;
  return (t.messages / t.partitions) * ((t.logstash?.pipeline_wait_ms ?? 1000) / 1000) * 2 < t.target_messages;
}

/** The lines to copy: the pipeline first when no batch_size is given (small messages), the output of the pipeline first otherwise. `linger_ms` is in the pipeline part, never alone. `regroup`: the topics to regroup, for a pipeline shared by them. */
export function lotCommand(t: BatchTopic, say: Say, regroup?: number): string | undefined {
  const l = t.logstash;
  if (!l) return undefined;
  const output = [
    say('tboard.lots.cmd.output'),
    ...(l.batch_size !== undefined ? [`batch_size => ${l.batch_size}`] : []),
    ...(l.buffer_memory !== undefined ? [`buffer_memory => ${l.buffer_memory}`] : []),
    'compression_type => "lz4"',
  ];
  // The pipeline, under its condition: a setting of the pipeline, for the topics that one Logstash feeds or for the messages with a key. `linger_ms` follows it,
  // and is never written without it: alone it makes each worker wait at every send.
  const topics = l.pipeline_for === 'topics' ? regroup : undefined;
  const pipeline =
    l.pipeline_batch_size !== undefined
      ? [
          topics ? say(`tboard.lots.cmd.pipelineTopics.${topics === 1 ? 'one' : 'other'}`, { n: topics }) : say('tboard.lots.cmd.pipelineKey'),
          say('tboard.lots.cmd.yml'),
          // With a key, the line says where the value comes from, but only when the product is the value written below (it is not at the floor of 500, nor at the
          // ceiling of 16 MiB).
          ...(!topics && productHolds(t, l.pipeline_batch_size) ? [say('tboard.lots.cmd.product', { m: t.keyed_messages ?? t.target_messages!, p: t.partitions })] : []),
          `pipeline.batch.size: ${l.pipeline_batch_size}`,
          ...(l.linger_ms !== undefined ? [say('tboard.lots.cmd.kafka'), `linger_ms => ${l.linger_ms}`] : []),
        ]
      : [];
  const blocks = l.batch_size !== undefined ? [output, pipeline] : [pipeline, output];
  return blocks.filter((b) => b.length).map((b) => loose(b.join('\n'))).join('\n\n');
}

/** What the state of the server makes of « nothing to regroup »: only `little` and `few` say more than « well filled ». */
export const nothingKind = (state: BatchState | undefined): LotKind => (state === 'little' ? 'little' : state === 'few' ? 'few' : 'fine');

/**
 * What is said of the topic: nothing to change (`nothing`: the state of the topics when none is to regroup, from the cluster or the filtered topics;
 * absent when some are), not measured (`topic` absent while others are), or what to try. The rule is the server's: no calculation here.
 */
export function lotAdvice(topic: BatchTopic | undefined, nothing: BatchState | undefined, say: Say, regroup?: number): LotAdvice {
  if (!topic) return { kind: nothing ? nothingKind(nothing) : 'unmeasured' };
  if (!topic.regroup) return { kind: nothingKind(topic.state) };
  const command = lotCommand(topic, say, regroup);
  const wait = topic.logstash?.pipeline_wait_ms;
  const said = wait !== undefined && wait >= FILL_SAID;
  return { kind: 'logstash', command, fill: said ? wait : undefined, fill4: said ? topic.logstash?.pipeline_wait_4_workers_ms : undefined, target: topic.target_bytes, keyed: smallWithKey(topic) };
}

/** The sentence of « Que faire ? ». */
export function lotSentence(a: LotAdvice, name: string, say: Say): string {
  switch (a.kind) {
    case 'fine': return say('tboard.lots.todo.fine');
    case 'little': return say('tboard.lots.todo.little');
    case 'few': return say('tboard.lots.todo.few');
    case 'unmeasured': return say('tboard.lots.todo.unmeasured', { topic: name });
    case 'logstash': return say('tboard.lots.todo.logstash', { topic: name });
  }
}
