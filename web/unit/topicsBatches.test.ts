import assert from 'node:assert/strict';
import test from 'node:test';
import type { Batching, BatchTopic } from '../src/lib/api/writes.ts';
import { aimed, attente, breakName, captionKey, conveyors, crateShape, gainOf, gainRounded, littleCount, measuredTopics, regrouped, sortRows, sparedPercent, squareOf, waitKeys, windowOf } from '../src/pages/topics/batches/batches.ts';

const topic = (name: string, more: Partial<BatchTopic> = {}): BatchTopic => ({ topic: name, partitions: 48, messages: 4360, lots: 955, messages_per_lot: 4.6, bytes_per_lot: 3200, message_bytes: 700, target_bytes: 16384, target_messages: 23, target_lots: 190, wait_ms: 250, regroup: true, ...more });

test('the gain is the lots today over the lots if they were full, a decimal under 3', () => {
  assert.equal(gainOf(topic('a')), 955 / 190);
  assert.equal(gainRounded(955 / 190), 5);
  assert.equal(gainRounded(1.54), 1.5);
  assert.equal(gainRounded(2.96), 3);
  assert.equal(gainOf(topic('b', { target_lots: undefined })), undefined);
  assert.equal(gainOf(topic('c', { lots: 0 })), undefined);
});

test('the topics to regroup come the most work spared first, and those with nothing to gain stay for the table', () => {
  const b: Batching = { at: 1, measured: true, judged: 4, regroup: 2, topics: [topic('small', { lots: 100, target_lots: 20 }), topic('quiet', { regroup: false, lots: 10, target_lots: 9 }), topic('big')] };
  assert.deepEqual(regrouped(b).map((t) => t.topic), ['big', 'small']);
  assert.deepEqual(measuredTopics(b).map((t) => t.topic), ['big', 'small', 'quiet']);
  assert.equal(littleCount(b), 2);
});

test('the two conveyors carry the same messages, in as few lots as the target holds', () => {
  const c = conveyors(topic('a'))!;
  assert.equal(c.today.length, 10);
  assert.equal(c.ms, 10);
  assert.equal(c.today.reduce((a, b) => a + b, 0), c.total);
  assert.equal(c.full.reduce((a, b) => a + b, 0), c.total);
  assert.equal(c.full.length, Math.ceil(c.total / 23));
  assert.ok(c.full.slice(0, -1).every((n) => n === 23));
  assert.equal(conveyors(topic('b', { messages_per_lot: undefined })), undefined);
});

test('the slice of time holds ten lots at most: a busy topic is shown for a shorter time, a slow one for longer', () => {
  assert.deepEqual(windowOf(955), { ms: 10, n: 10 });
  assert.deepEqual(windowOf(5000), { ms: 2, n: 10 });
  assert.deepEqual(windowOf(91), { ms: 100, n: 9 });
  assert.deepEqual(windowOf(0.5), { ms: 20000, n: 10 });
  // Ten lots of one message a lot of 250 a second: 40 ms, then one full lot of 10.
  assert.deepEqual(windowOf(250), { ms: 40, n: 10 });
  assert.ok(windowOf(2_000_000).n <= 10);
});

test('a crate of 128 KiB for messages of 700 bytes has 36 squares, each standing for several messages', () => {
  const plein = Math.floor((128 * 1024) / 700);
  const c = crateShape(46, 4.6, plein);
  assert.equal(c.cells.length, 36);
  assert.equal(squareOf(plein), Math.ceil(plein / 36));
  assert.equal(c.cells.filter((x) => x.on).length, 1);
  assert.equal(crateShape(46, 23, 23).cells.filter((x) => x.on).length, 23);
  assert.equal(squareOf(23), 1);
});

test('the wait is said to the hundredth under a second, to the tenth above', () => {
  assert.equal(attente(250), 0.25);
  assert.equal(attente(1260), 1.3);
});

test('the table sorts on a head and keeps what is not measured last', () => {
  const rows = [topic('b', { lots: 5 }), topic('a', { lots: 50 }), topic('c', { lots: 1, target_lots: undefined })];
  assert.deepEqual(sortRows(rows, 'lots', true).map((t) => t.topic), ['a', 'b', 'c']);
  assert.deepEqual(sortRows(rows, 'topic', false).map((t) => t.topic), ['a', 'b', 'c']);
  assert.deepEqual(sortRows(rows, 'gain', false).map((t) => t.topic).at(-1), 'c');
  assert.deepEqual(sortRows(rows, 'gain', true).map((t) => t.topic).at(-1), 'c');
  // The column says what the lots would be, sorted by the work spared: 1 000 lots fewer before 9 times fewer of a small topic. Nothing to gain: last.
  const big = { topic: 'big', partitions: 1, messages: 1, lots: 1250, target_lots: 250, wait_ms: 200, regroup: true };
  const small = { topic: 'small', partitions: 1, messages: 1, lots: 90, target_lots: 10, wait_ms: 900, regroup: true };
  const full = { topic: 'full', partitions: 1, messages: 1, lots: 900, target_lots: 899, wait_ms: 4000, regroup: false };
  for (const key of ['gain', 'wait'] as const) assert.equal(sortRows([full, small, big], key, true).at(-1)!.topic, 'full', key);
  assert.deepEqual(sortRows([full, small, big], 'gain', true).map((t) => t.topic), ['big', 'small', 'full']);
});

test('a long name goes on two lines, cut after a dot or a dash, before it is shortened', () => {
  const fits = (n: number) => (s: string) => s.length <= n;
  const cut = (s: string) => `${s.slice(0, 4)}…`;
  assert.deepEqual(breakName('web.events.v1', fits(20), cut), ['web.events.v1']);
  assert.deepEqual(breakName('web.clickstream.raw.v1', fits(16), cut), ['web.clickstream.', 'raw.v1']);
  assert.deepEqual(breakName('abcdefghijklmnopqrstuvwxyz', fits(10), cut), ['abcd…']);
  assert.deepEqual(breakName('a.bbbbbbbbbbbbbbbbbbbbbbbb', fits(8), cut), ['a.', 'bbbb…']);
});

const lotOf = (more: Partial<BatchTopic>): BatchTopic => ({ topic: 'a', partitions: 48, messages: 640, lots: 640, message_bytes: 10240, target_bytes: 131072, target_messages: 7, ...more });

test('the lot aimed at weighs what its messages weigh when the server limits them to a second, else the target stands', () => {
  assert.deepEqual(aimed(lotOf({})), { bytes: 71680, messages: 7, limited: true });
  assert.deepEqual(aimed(lotOf({ target_messages: 12 })), { bytes: 131072, messages: 12, limited: false });
  assert.equal(aimed(lotOf({ target_messages: 10 }))!.limited, false);
  assert.equal(aimed(lotOf({ message_bytes: undefined }))!.limited, false);
  assert.equal(aimed(lotOf({ target_messages: 0 })), undefined);
  assert.equal(aimed(lotOf({ target_bytes: undefined })), undefined);
});

test('messages of 180 KiB, 512 KiB aimed at, 2 messages: all that fits, so not limited to a second', () => {
  assert.deepEqual(aimed(lotOf({ message_bytes: 180 * 1024, target_bytes: 512 * 1024, target_messages: 2 })), { bytes: 512 * 1024, messages: 2, limited: false });
  assert.equal(aimed(lotOf({ message_bytes: 180 * 1024, target_bytes: 512 * 1024, target_messages: 1 }))!.limited, true);
});

test('the table sorts the target on the weight aimed at', () => {
  const [a, b] = [lotOf({ topic: 'a' }), lotOf({ topic: 'b', target_messages: 12 })];
  assert.deepEqual(sortRows([b, a], 'target', false).map((x) => x.topic), ['a', 'b']);
});

test('the legend of a lot limited to a second: the topic when a key makes the limit, else a partition', () => {
  assert.equal(captionKey(lotOf({}), aimed(lotOf({}))!), 'tboard.lots.crateSecond');
  assert.equal(captionKey(lotOf({ keyed_messages: 1 }), aimed(lotOf({ keyed_messages: 1 }))!), 'tboard.lots.crateKeyed');
  // Not limited: the size aimed at, a key or not.
  const free = lotOf({ target_messages: 12, keyed_messages: 1 });
  assert.equal(captionKey(free, aimed(free)!), 'tboard.lots.crateAimed');
  const dflt = lotOf({ target_bytes: 16384, target_messages: 23, message_bytes: 700 });
  assert.equal(captionKey(dflt, aimed(dflt)!), 'tboard.lots.crate');
});

test('the wait says « without a key » in its third line, its table cell and its right column when the lot holds what a key allows', () => {
  assert.deepEqual(waitKeys(lotOf({})), { in: 'tboard.lots.waitIn', cell: 'tboard.lots.waitCell' });
  assert.deepEqual(waitKeys(lotOf({ keyed_messages: 1 })), { in: 'tboard.lots.waitNoKey', cell: 'tboard.lots.waitCellKeyed' });
});

test('the share of the lots spared is said in whole percent, absent when the server does not say', () => {
  assert.equal(sparedPercent({ at: 1, measured: true, spared: 0.9, topics: [] }), 90);
  assert.equal(sparedPercent({ at: 1, measured: true, spared: 0.904, topics: [] }), 90);
  assert.equal(sparedPercent({ at: 1, measured: true, topics: [] }), undefined);
});
