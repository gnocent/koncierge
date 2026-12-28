import assert from 'node:assert/strict';
import test from 'node:test';
import { heatLines, splitKey } from '../src/pages/broker/replicas/parts.ts';

const words = { say: (v: number) => `${v} msg/s`, t: (k: string, v?: Record<string, string | number>) => (v ? `${k}:${v.v}` : k) } as never;

test('a key of the heat names a partition of a topic, whatever the dots in the name', () => {
  assert.deepEqual(splitKey('web.clickstream.raw.v1/12'), { topic: 'web.clickstream.raw.v1', partition: 12 });
  assert.equal(splitKey('nope'), null);
});

test('the lines of the partitions keep the order of the server, topics mixed, with their top and a gap that stays a gap', () => {
  const cells = new Map([
    ['produced:clickstream/0', [10, 30, 20]],
    ['produced:orders/7', [1, null, null]],
  ]);
  // The figure of a line is the `now` of the reading (25), not the mean of its last column (20).
  const nows = new Map<string, number | null>([['produced:clickstream/0', 25], ['produced:orders/7', null]]);
  const lines = heatLines(['clickstream/0', 'orders/7', 'audit/2'], cells, nows, words);
  assert.deepEqual(lines.map((l) => [l.name, l.sub, l.value, l.right]), [
    ['p0', 'clickstream', '25 msg/s', 'brep.time.atMost:30 msg/s'],
    ['p7', 'orders', 'brep.draw.unmeasured', 'brep.time.atMost:1 msg/s'],
    ['p2', 'audit', 'brep.draw.unmeasured', ''],
  ]);
  assert.equal(lines[1].key, 'partition/orders/7');
});

test('a partition whose curve is not read has a gap to draw, never the « no leader » line', () => {
  const [line] = heatLines(['orders/7'], new Map(), new Map(), words);
  assert.deepEqual(line.cells, [null]);
});

test('the partitions that do not fit the height fold in one line that counts them, the hours stay in sight', async () => {
  const { fitParts } = await import('../src/pages/broker/replicas/parts.ts');
  const line = (key: string, kind: 'topic' | 'partition'): never => ({ key, name: key, value: '', tone: '', right: '', rightTone: '', family: false, kind, replicas: 1 }) as never;
  const lines = [line('topic/t', 'topic'), ...Array.from({ length: 48 }, (_, i) => line(`partition/t/${i}`, 'partition'))];
  // 62 of frame and 10 lines of 24 px.
  const out = fitParts(lines, 62 + 10 * 24, (n) => `${n} more`);
  assert.equal(out.length, 10);
  assert.deepEqual(out.at(-1)!.key, 'more');
  assert.equal(out.at(-1)!.name, '40 more');
  assert.equal(fitParts(lines, 62 + 49 * 24, (n) => `${n} more`).length, 49);
});

test('the frame holds every topic, and eight partitions until they are opened', async () => {
  const { askedRows } = await import('../src/pages/broker/replicas/parts.ts');
  const line = (kind: string): never => ({ key: kind, kind }) as never;
  const topics = Array.from({ length: 41 }, () => line('topic'));
  assert.equal(askedRows(topics, false), 41);
  const parts = [line('topic'), ...Array.from({ length: 48 }, () => line('partition'))];
  assert.equal(askedRows(parts, false), 9);
  assert.equal(askedRows(parts, true), 49);
});
