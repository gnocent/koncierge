import { test } from 'node:test';
import assert from 'node:assert/strict';
import { detailOf, todoOf } from '../src/pages/health/machine/side.ts';
import { shelfHeight } from '../src/pages/health/machine/shelf.ts';

const disk = (item: string, used: number, level: string, brokers = [1]) => ({ item, name: item, used, level, brokers }) as never;
const facts = (more: object) => ({ none: false, mute: null, hot: null, disks: [], ...more }) as never;

test('the column: no agent, then a silent one, then the disk chosen', () => {
  assert.equal(todoOf(facts({ none: true }), detailOf(facts({ none: true }), null)).key, 'noneTodo');
  assert.equal(detailOf(facts({ mute: { since: 1 } }), null).kind, 'mute');
  const f = facts({ disks: [disk('a', 0.9, 'warn'), disk('b', 0.4, 'ok')] });
  assert.equal(todoOf(f, detailOf(f, { disk: 'a' } as never)).key, 'moveToNeighbour');
  assert.equal(todoOf(f, detailOf(f, { disk: 'b' } as never)).key, 'nothingUrgentDisk');
});

test('a full disk without a neighbour of its broker asks for less retention', () => {
  const f = facts({ disks: [disk('a', 0.9, 'warn'), disk('b', 0.4, 'ok', [2])] });
  assert.equal(todoOf(f, detailOf(f, { disk: 'a' } as never)).key, 'cutRetention');
});

test('a narrow shelf puts its cards two to a row', () => {
  const four = [1, 2, 3, 4].map((b) => disk(String(b), 0.1, 'ok', [b]));
  assert.equal(shelfHeight(four, 1200), 88);
  assert.equal(shelfHeight(four, 390), 188);
});

test('a disk is calm only when it is known not to fill, the load only when measured', () => {
  const key = (more: object) => {
    const f = facts({ disks: [{ item: 'a', name: 'a', used: 0.8, level: 'ok', brokers: [1], takenDay: 0, fullAt: null, ...more }] });
    return todoOf(f, detailOf(f, { disk: 'a' } as never)).key;
  };
  assert.equal(key({}), 'nothingUrgentDisk');
  assert.equal(key({ takenDay: -0.1 }), 'nothingUrgentDisk');
  assert.equal(key({ takenDay: null }), 'unsaid');
  assert.equal(key({ takenDay: 0.1, fullAt: 5 }), 'unsaid');
  assert.equal(todoOf(facts({ cpu: { now: null }, mem: { now: 0.2 } }), { kind: 'cpu' }).key, 'cpuUnknown');
});
