// The places of the map of the topics: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { type Rect, topicMap } from '../src/pages/topics/map.ts';

const AREA: Rect = { x: 11.5, y: 41.5, w: 900, h: 500 };
interface T { name: string; family: string; v: number }
/** `n` topics over `families` families, the first topic weighing `giant`. */
const some = (n: number, families: number, giant = 1): T[] => Array.from({ length: n }, (_, i) => ({ name: `f${i % families}.t${i}`, family: `f${i % families}`, v: i === 0 ? giant : (i % 7) }));
const within = (q: Rect, box: Rect) => q.w > 0 && q.h > 0 && q.x >= box.x - 1e-6 && q.y >= box.y - 1e-6 && q.x + q.w <= box.x + box.w + 1e-6 && q.y + q.h <= box.y + box.h + 1e-6;

test('at 1, 12, 24, 60, 61 and 2,500 topics nothing leaves and no topic is lost', () => {
  for (const area of [AREA, { x: 0, y: 0, w: 366, h: 420 }]) {
    for (const n of [1, 12, 24, 60, 61, 2500]) {
      for (const [families, giant] of [[1, 1], [5, 1], [41, 100_000], [n, 1]]) {
        const topics = some(n, families, giant);
        const map = topicMap(topics, (t) => t.v, area);
        const label = `${n} topics, ${families} families, ${area.w}`;
        assert.equal(map.crowded, n > 60, label);
        assert.deepEqual(map.tiles.map((q) => q.topic.name).sort(), topics.map((t) => t.name).sort(), label);
        for (const f of map.families) assert.ok(within(f, area), label);
        for (const q of map.tiles) {
          assert.ok(within(q, area), label);
          const frame = map.families.find((f) => f.name === q.topic.family);
          if (frame) assert.ok(within(q, frame), label);
        }
      }
    }
  }
});

test('a frame for a family only when there are several, and its name is not written twice', () => {
  assert.equal(topicMap(some(12, 1), (t) => t.v, AREA).families.length, 0);
  const map = topicMap(some(12, 3), (t) => t.v, AREA);
  assert.equal(map.families.length, 3);
  assert.equal(map.tiles[0].prefix, `${map.tiles[0].topic.family}.`);
  // A family of one topic has no frame.
  const alone = topicMap(some(5, 4), (t) => t.v, AREA);
  assert.deepEqual(alone.families.map((f) => f.name), ['f0']);
});

test('beyond 60 every family has its box, and the word they all begin with is said once', () => {
  const map = topicMap(some(61, 4), (t) => t.v, AREA);
  assert.equal(map.families.length, 4);
  assert.equal(map.prefix, '');
  const cdc = some(80, 4).map((t) => ({ ...t, family: `cdc.${t.family}` }));
  assert.equal(topicMap(cdc, (t) => t.v, AREA).prefix, 'cdc.');
});

test('one that crushes the others is cut, and an axis where nothing is measured still shows all', () => {
  const map = topicMap(some(12, 12, 100_000), (t) => t.v, AREA);
  assert.equal(map.cut, true);
  assert.ok(map.times > 1);
  assert.equal(topicMap(some(24, 3), () => 0, AREA).tiles.length, 24);
});

test('two tiny topics beside a giant take the height of their words, not half their frame', () => {
  const topics = [...[1_000_000, 1, 1].map((v, i) => ({ name: `a.t${i}`, family: 'a', v })), { name: 'b', family: 'b', v: 300_000 }];
  const map = topicMap(topics, (t) => t.v, { x: 0, y: 0, w: 600, h: 500 });
  const frame = map.families[0];
  for (const q of map.tiles.filter((t) => t.topic.name === 'a.t1' || t.topic.name === 'a.t2')) {
    assert.ok(q.h >= 80 || q.w >= 200, `${q.w}x${q.h}`);
    assert.ok(q.w * q.h < 0.12 * frame.w * frame.h, `${q.w}x${q.h} of ${frame.w}x${frame.h}`);
  }
});
