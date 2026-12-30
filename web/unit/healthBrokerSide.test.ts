import { test } from 'node:test';
import assert from 'node:assert/strict';
import { detailOf, todoOf, loadHot, roomFor, groupsOf } from '../src/pages/health/broker/side.ts';
import type { Disk, Facts } from '../src/pages/health/broker/facts.ts';

const disk = (dir: string, used: number, level: Disk['level']) => ({ dir, used, level, offline: false }) as Disk;
const facts = (more: Partial<Facts> = {}) => ({ disks: [], lost: null, mute: null, none: false, stale: null, compared: true, written: null, isr: { now: 0, since: null, back: null }, ...more }) as unknown as Facts;
const around = { hot: false };

test('what is detailed follows the choice, else what the broker lacks', () => {
  assert.equal(detailOf(facts({ lost: { since: null } }), null).kind, 'lost');
  assert.equal(detailOf(facts({ mute: { since: null } }), null).kind, 'mute');
  assert.equal(detailOf(facts({ none: true }), null).kind, 'none');
  assert.equal(detailOf(facts(), null).kind, 'kafka');
  assert.equal(detailOf(facts({ mute: { since: null } }), { band: 'cpu' }).kind, 'cpu');
  const f = facts({ disks: [disk('a', 0.2, 'ok'), disk('b', 0.9, 'warn')] });
  assert.deepEqual(detailOf(f, { band: 'disk' }), { kind: 'disk', disk: f.disks[1] });
});

test('of the object chosen: a full disk empties on its neighbour, the rest is the common advice', () => {
  const f = facts({ disks: [disk('a', 0.2, 'ok'), disk('b', 0.9, 'warn')] });
  assert.equal(todoOf(f, { kind: 'disk', disk: f.disks[1] }, around)?.key, 'moveToDisk');
  const alone = facts({ disks: [disk('b', 0.9, 'warn')] });
  assert.equal(todoOf(alone, { kind: 'disk', disk: alone.disks[0] }, around), null);
  for (const kind of ['kafka', 'leaders', 'replication', 'lost'] as const) assert.equal(todoOf(facts(), { kind }, around), null);
});

test('copies behind or come back, a hot processor, a silent agent', () => {
  assert.equal(todoOf(facts({ isr: { now: 1, since: 5, back: null } }), { kind: 'replication' }, around)?.key, 'behind');
  assert.equal(todoOf(facts({ isr: { now: 0, since: null, back: { from: 1, to: 2 } } }), { kind: 'replication' }, around)?.key, 'caughtUp');
  assert.equal(todoOf(facts(), { kind: 'cpu' }, { hot: true })?.key, 'cpuHot');
  assert.equal(todoOf(facts(), { kind: 'cpu' }, { hot: null }), null);
  assert.equal(todoOf(facts({ mute: { since: null } }), { kind: 'mute' }, around)?.key, 'mute');
  assert.equal(loadHot(undefined, 0.2, 0.7), null);
  assert.equal(loadHot(0.9, undefined, 0.7), true);
  assert.equal(loadHot(0.1, 0.2, 0.7), false);
});

test('partitions go to a named broker only with room in the same rack', () => {
  const b = (id: number, rack: string, written: number, used?: number) => ({ id, rack, state: 'ok', cells: { bytes_in: { value: written }, ...(used === undefined ? {} : { disk: { value: used } }) } }) as never;
  assert.equal(roomFor([b(1, 'a', 90, 0.2), b(2, 'a', 1, 0.94), b(3, 'a', 2), b(4, 'b', 0, 0.1), b(5, 'a', 5, 0.5)], 1), 5);
  assert.equal(roomFor([b(1, 'a', 90, 0.2), b(2, 'a', 1, 0.94)], 1), undefined);
});

test('the consumer groups of a broker and those late among them are counted on its rows, not on the cluster', () => {
  assert.deepEqual(groupsOf([{ behind: { age: 60_000 } }, { behind: { age: 59_000 } }, {}] as never), { total: 3, late: 1 });
  assert.deepEqual(groupsOf([]), { total: 0, late: 0 });
});

test('some groups not read: the count is a floor', () => {
  assert.deepEqual(groupsOf([{ behind: { age: 1_000 } }] as never, true), { total: 1, late: 0, partial: true });
  assert.deepEqual(groupsOf([{ behind: { age: 1_000 } }] as never, false), { total: 1, late: 0 });
});
