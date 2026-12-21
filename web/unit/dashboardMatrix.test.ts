// Unit tests of the layout of the form matrix: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cutName, layoutMatrix } from '../src/lib/dashboardMatrix.ts';

const data = (over = {}) => ({
  groups: [
    { name: 'billing', state: 'Stable' },
    { name: 'audit', state: 'Empty' },
  ],
  topics: ['orders', 'payments'],
  pairs: [
    { g: 0, t: 0, lag: 400, lost: false },
    { g: 0, t: 1, lag: 100, lost: true },
    { g: 1, t: 0, lag: 0, lost: false },
  ],
  more_groups: 0,
  more_topics: 0,
  ...over,
});
const size = { w: 400, h: 240 };

test('no group (or no answer): empty', () => {
  assert.equal(layoutMatrix(undefined, size).empty, true);
  assert.equal(layoutMatrix(data({ groups: [], topics: [], pairs: [] }), size).empty, true);
});

test('the area of a bubble is proportional to the lag', () => {
  const l = layoutMatrix(data(), size);
  const [big, small] = l.bubbles;
  assert.ok(Math.abs((big.r * big.r) / (small.r * small.r) - 4) < 1e-9);
});

test('lag 0 is a ring, lost is red, a group without position keeps its row', () => {
  const l = layoutMatrix(data({ groups: [...data().groups, { name: 'idle', state: 'Empty' }] }), size);
  assert.equal(l.bubbles.filter((b) => b.ring).length, 1);
  assert.deepEqual(l.bubbles.map((b) => b.lost), [false, true, false]);
  assert.equal(l.groups.length, 3);
  assert.equal(l.bubbles.some((b) => b.g === 2), false);
});

test('bubbles stay in their cell, rows and columns follow the indices', () => {
  const l = layoutMatrix(data(), size);
  for (const b of l.bubbles) {
    assert.ok(b.r * 2 <= Math.min(l.colW, l.rowH));
    assert.ok(Math.abs(b.cx - l.topics[b.t].x) < 1e-9);
    assert.ok(Math.abs(b.cy - l.groups[b.g].y) < 1e-9);
  }
});

test('long names are cut to the room they have', () => {
  assert.equal(cutName('abc', 5), 'abc');
  assert.equal(cutName('abcdefgh', 5), 'abcd…');
  assert.equal(cutName('abc', 0), '');
  const l = layoutMatrix(data({ groups: [{ name: 'g'.repeat(80), state: 'Stable' }], topics: ['t'.repeat(80)], pairs: [] }), size);
  assert.ok(l.groups[0].text.endsWith('…') && l.groups[0].text.length < 20);
  assert.ok(l.topics[0].text.endsWith('…') && l.topics[0].full.length === 80);
});

test('the counts of what is left out are passed on, and make room', () => {
  const none = layoutMatrix(data(), size);
  const more = layoutMatrix(data({ more_groups: 3, more_topics: 2 }), size);
  assert.equal(more.moreGroups, 3);
  assert.equal(more.moreTopics, 2);
  assert.ok(more.rowH < none.rowH);
});

test('only rings: no division by a null maximum', () => {
  const l = layoutMatrix(data({ pairs: [{ g: 0, t: 0, lag: 0, lost: false }] }), size);
  assert.equal(l.bubbles.length, 1);
  assert.ok(Number.isFinite(l.bubbles[0].r));
});

test('at its minimum size, every tilted name of 15 characters stays inside the drawing', () => {
  const n = 12;
  const names = Array.from({ length: n }, (_, i) => `topic-name-${String(i).padStart(3, '0')}`.slice(0, 15));
  const groups = Array.from({ length: n }, (_, i) => ({ name: `group-name-${i}`.padEnd(15, 'x'), state: 'Stable' }));
  const s = { w: 300, h: 220 };
  const l = layoutMatrix({ groups, topics: names, pairs: [], more_groups: 0, more_topics: 0 }, s);
  const charW = 7 * Math.SQRT1_2;
  for (const t of l.topics) assert.ok(t.x + t.text.length * charW <= s.w, t.text);
  for (const g of l.groups) assert.ok(g.text.length * 7 <= 96, g.text);
});
