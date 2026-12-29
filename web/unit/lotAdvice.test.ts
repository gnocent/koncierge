import assert from 'node:assert/strict';
import test from 'node:test';
import type { BatchTopic } from '../src/lib/api/writes.ts';
import { en, fr } from '../src/lib/i18n/topicsBoard.ts';
import { lotAdvice, lotCommand, lotSentence, nothingKind } from '../src/pages/topics/batches/lotAdvice.ts';

const say = (k: string, v: Record<string, string | number> = {}) => `${k}${Object.keys(v).length ? JSON.stringify(v) : ''}`;
const topic = (more: Partial<BatchTopic> = {}): BatchTopic => ({ topic: 'a', partitions: 48, messages: 4360, lots: 955, messages_per_lot: 4.6, bytes_per_lot: 3200, message_bytes: 700, target_bytes: 16384, target_messages: 23, target_lots: 190, wait_ms: 250, regroup: true, ...more });

test('700 bytes: the pipeline first, then the compression, no batch_size', () => {
  const c = lotCommand(topic({ logstash: { pipeline_batch_size: 1100 } }), say);
  assert.equal(c, ['tboard.lots.cmd.pipelineKey', 'tboard.lots.cmd.yml', 'tboard.lots.cmd.product{"m":23,"p":48}', 'pipeline.batch.size: 1100', '', 'tboard.lots.cmd.output', 'compression_type => "lz4"'].join('\n'));
  // With the wait: it follows the pipeline, under its own title, before the output of the pipeline.
  const w = lotCommand(topic({ logstash: { pipeline_batch_size: 1100, linger_ms: 20 } }), say)!;
  assert.equal(w, ['tboard.lots.cmd.pipelineKey', 'tboard.lots.cmd.yml', 'tboard.lots.cmd.product{"m":23,"p":48}', 'pipeline.batch.size: 1100', 'tboard.lots.cmd.kafka', 'linger_ms => 20', '', 'tboard.lots.cmd.output', 'compression_type => "lz4"'].join('\n'));
});

test('linger_ms is never written without pipeline.batch.size, whatever the answer says', () => {
  for (const l of [{ linger_ms: 20 }, { batch_size: 131072, linger_ms: 20 }, { batch_size: 131072, buffer_memory: 67108864, linger_ms: 20 }]) {
    assert.ok(!lotCommand(topic({ logstash: l }), say)!.includes('linger_ms'));
  }
  const c = lotCommand(topic({ logstash: { batch_size: 131072, pipeline_batch_size: 500, linger_ms: 20 } }), say)!.split('\n');
  assert.ok(c.indexOf('linger_ms => 20') > c.indexOf('pipeline.batch.size: 500'));
  assert.ok(!c.slice(0, c.indexOf('tboard.lots.cmd.pipelineKey')).includes('linger_ms => 20'));
});

test('10 KiB: the output of the pipeline with batch_size, no buffer_memory when the route gives none', () => {
  const c = lotCommand(topic({ message_bytes: 10240, logstash: { batch_size: 131072 } }), say)!;
  assert.equal(c, ['tboard.lots.cmd.output', 'batch_size => 131072', 'compression_type => "lz4"'].join('\n'));
  assert.ok(!c.includes('buffer_memory') && !c.includes('pipeline.batch'));
});

test('60 KiB: batch_size and buffer_memory, then the pipeline', () => {
  const t = topic({ logstash: { batch_size: 131072, buffer_memory: 67108864, linger_ms: 20, pipeline_batch_size: 600 } });
  const c = lotCommand(t, say)!.split('\n');
  assert.deepEqual(c.slice(0, 4), ['tboard.lots.cmd.output', 'batch_size => 131072', 'buffer_memory => 67108864', 'compression_type => "lz4"']);
  assert.deepEqual(c.slice(-3), ['pipeline.batch.size: 600', 'tboard.lots.cmd.kafka', 'linger_ms => 20']);
  assert.equal(lotAdvice(t, undefined, say).kind, 'logstash');
});

test('a batch of the pipeline that takes a quarter of a second or more to fill is said for one and for four workers, not a shorter one', () => {
  const l = { batch_size: 131072, pipeline_batch_size: 500, pipeline_for: 'topics' as const, linger_ms: 20 };
  const waits = (one: number, four?: number) => {
    const a = lotAdvice(topic({ logstash: { ...l, pipeline_wait_ms: one, pipeline_wait_4_workers_ms: four } }), undefined, say, 25);
    return [a.fill, a.fill4];
  };
  assert.deepEqual(waits(2000, 8000), [2000, 8000]);
  assert.deepEqual(waits(250, 1000), [250, 1000]);
  assert.deepEqual(waits(240, 960), [undefined, undefined]);
  assert.deepEqual(waits(8300), [8300, undefined], 'four workers send before their batch is full');
  assert.equal(lotAdvice(topic({ logstash: { batch_size: 131072 } }), undefined, say).fill, undefined);
});

test('sizes that are enough by default: the wait alone is not written; nothing to regroup: nothing to change; not measured', () => {
  const a = lotAdvice(topic({ partitions: 4, logstash: { linger_ms: 20, worker_bytes: 87500 } }), undefined, say);
  assert.equal(a.kind, 'logstash');
  assert.equal(a.command, ['tboard.lots.cmd.output', 'compression_type => "lz4"'].join('\n'));
  assert.equal(lotAdvice(topic({ regroup: false, lots: 100 }), undefined, say).kind, 'fine');
  assert.equal(lotAdvice(undefined, 'full', say).kind, 'fine');
  assert.equal(lotAdvice(undefined, undefined, say).kind, 'unmeasured');
  assert.equal(lotSentence({ kind: 'unmeasured' }, 'x', say), 'tboard.lots.todo.unmeasured{"topic":"x"}');
});

test('a topic not to regroup says its own state: little, few, else well filled; the rule is the server\'s, no 1,5 times here', () => {
  assert.equal(lotAdvice(topic({ regroup: false, state: 'little' }), undefined, say).kind, 'little');
  assert.equal(lotAdvice(topic({ regroup: false, state: 'few' }), undefined, say).kind, 'few');
  assert.equal(lotAdvice(topic({ regroup: false, state: 'full' }), undefined, say).kind, 'fine');
  // Lots far from full but no state (an older server): nothing is calculated here.
  assert.equal(lotAdvice(topic({ regroup: false, lots: 955 }), undefined, say).kind, 'fine');
  assert.equal(lotSentence({ kind: 'little' }, 'x', say), 'tboard.lots.todo.little');
  assert.equal(lotSentence({ kind: 'few' }, 'x', say), 'tboard.lots.todo.few');
});

test('no line of the three blocks is wider than 28 characters, in French and in English', () => {
  for (const words of [fr, en] as Record<string, string>[]) {
    const real = (k: string, v: Record<string, string | number> = {}) => (words[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n]));
    const big = { batch_size: 131072, buffer_memory: 67108864, pipeline_batch_size: 11000, linger_ms: 20 };
    for (const l of [{ pipeline_batch_size: 11000, linger_ms: 20 }, { batch_size: 131072 }, big]) {
      const c = lotCommand(topic({ target_messages: 23, partitions: 480, logstash: l }), real)!;
      for (const line of c.split('\n')) assert.ok([...line].length <= 28, `${line} (${[...line].length})`);
      if (l === big) assert.ok(c.split('\n').filter((x) => x.startsWith('#')).length >= 4);
    }
  }
});

test('nothing to regroup: the state of the cluster, or of the topics filtered, says what; a topic chosen says its own', () => {
  assert.equal(lotAdvice(undefined, 'little', say).kind, 'little');
  assert.equal(lotAdvice(undefined, 'few', say).kind, 'few');
  assert.equal(lotAdvice(undefined, 'full', say).kind, 'fine');
  assert.equal(lotAdvice(topic({ regroup: false, state: 'full' }), 'few', say).kind, 'fine');
  assert.equal(nothingKind(undefined), 'fine');
});

test('with a key: the line « messages × partitions » takes keyed_messages, else the lots aimed at, and only when the product is the value written (5 %)', () => {
  const l = { pipeline_batch_size: 576, pipeline_for: 'key' as const };
  assert.ok(lotCommand(topic({ target_messages: 12, keyed_messages: 12, logstash: l }), say)!.includes('tboard.lots.cmd.product{"m":12,"p":48}'));
  assert.ok(lotCommand(topic({ target_messages: 12, logstash: l }), say)!.includes('tboard.lots.cmd.product{"m":12,"p":48}'));
  // 23 × 48 = 1104 for 1100 written: close enough.
  assert.ok(lotCommand(topic({ logstash: { pipeline_batch_size: 1100 } }), say)!.includes('tboard.lots.cmd.product{"m":23,"p":48}'));
  // At the ceiling of 16 MiB the product would lie: 1 × 48 is not 576.
  assert.ok(!lotCommand(topic({ target_messages: 12, keyed_messages: 1, logstash: l }), say)!.includes('tboard.lots.cmd.product'));
  // 4 off a hundred is kept, 6 is not.
  assert.ok(lotCommand(topic({ target_messages: 10, partitions: 10, logstash: { pipeline_batch_size: 96, pipeline_for: 'key' } }), say)!.includes('cmd.product'));
  assert.ok(!lotCommand(topic({ target_messages: 10, partitions: 10, logstash: { pipeline_batch_size: 94, pipeline_for: 'key' } }), say)!.includes('cmd.product'));
});

test('a pipeline for the topics: no « messages × topics » line, whatever the topics to regroup of the server', () => {
  const t = topic({ target_messages: 12, partitions: 6, logstash: { pipeline_batch_size: 300, pipeline_for: 'topics' } });
  assert.equal(lotCommand(t, say, 25), ['tboard.lots.cmd.pipelineTopics.other{"n":25}', 'tboard.lots.cmd.yml', 'pipeline.batch.size: 300', '', 'tboard.lots.cmd.output', 'compression_type => "lz4"'].join('\n'));
  // Without the count of the server, the pipeline is that of one topic: 12 × 6 = 72 is not 300, no product line.
  assert.ok(!lotCommand(t, say)!.includes('cmd.product'));
});

test('the note of the key: only when the share of a partition in the batch of the pipeline makes less than half a lot', () => {
  const t = { messages: 240, partitions: 48, target_messages: 12, keyed_messages: 5 };
  // No batch to set: 5 messages a second for a lot of 12. A batch that fills in 0.2 s: one message for each partition.
  assert.equal(lotAdvice(topic({ ...t, logstash: { batch_size: 131072 } }), undefined, say).keyed, true);
  assert.equal(lotAdvice(topic({ ...t, logstash: { pipeline_batch_size: 500, pipeline_for: 'topics', pipeline_wait_ms: 200 } }), undefined, say).keyed, true);
  // A batch of 500 takes 2.1 s to fill: 10 messages for each partition, the lots are full.
  assert.equal(lotAdvice(topic({ ...t, logstash: { pipeline_batch_size: 500, pipeline_for: 'key', pipeline_wait_ms: 2100 } }), undefined, say).keyed, false);
  // 480 partitions at 4 800 a second, the batch held to 1 600 by the memory of a worker: 3 messages for each partition, whatever it receives in a second.
  assert.equal(lotAdvice(topic({ ...t, messages: 4800, partitions: 480, keyed_messages: 10, logstash: { batch_size: 131072, pipeline_batch_size: 1600, pipeline_for: 'key', pipeline_wait_ms: 330 } }), undefined, say).keyed, true);
  // The same batch shared by 25 topics: 3 messages for each partition, still small.
  assert.equal(lotAdvice(topic({ ...t, messages: 72, logstash: { pipeline_batch_size: 500, pipeline_for: 'topics', pipeline_wait_ms: 2000 } }), undefined, say).keyed, true);
  // Without keyed_messages, a key changes nothing.
  assert.equal(lotAdvice(topic({ ...t, keyed_messages: undefined, logstash: { batch_size: 131072 } }), undefined, say).keyed, false);
});

test('the phrases of the 0.61 review: no key.nothing, no productTopics, the new head and few', () => {
  for (const words of [fr, en] as Record<string, string>[]) {
    assert.ok(!('tboard.lots.key.nothing' in words) && !('tboard.lots.cmd.productTopics' in words));
    assert.match(words['tboard.lots.headSparedRead.other'], /\{p\}.*\{n\}/);
    assert.match(words['tboard.lots.todo.few'], /batch_size/);
    assert.match(words['tboard.lots.todo.logstash'], /{topic}/);
  }
});

test('no line of the blocks for the topics or with a key is wider than 28 characters, in French and in English', () => {
  for (const words of [fr, en] as Record<string, string>[]) {
    const real = (k: string, v: Record<string, string | number> = {}) => (words[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n]));
    const c = lotCommand(topic({ target_messages: 1234, partitions: 480, keyed_messages: 1234, logstash: { batch_size: 131072, pipeline_batch_size: 11000, linger_ms: 20, pipeline_for: 'topics' } }), real, 1234)!;
    for (const line of c.split('\n')) assert.ok([...line].length <= 28, `${line} (${[...line].length})`);
    assert.ok(c.includes('1234'));
  }
});
