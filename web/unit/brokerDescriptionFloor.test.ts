// What is a floor, and what is not said when it is not read, on the tab Description of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ageSaid, freeOf, groupsWay, offlineRows, quorumRead, rateFigure } from '../src/pages/broker/description/floor.ts';

const said = (key: string, a?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? { n: a } : (a ?? {}))}`;
const words = { t: said, tn: said, num: String } as unknown as Parameters<typeof groupsWay>[2];

test('consumer groups not all read: at least, never none', () => {
  assert.equal(groupsWay(6, true, words), 'bdesc.detail.groupsAtLeast {"n":"6"}');
  assert.equal(groupsWay(0, true, words), 'bdesc.detail.groupsUnread {}');
  assert.equal(groupsWay(0, false, words), 'mhealth.side.noGroup {}');
  assert.equal(groupsWay(6, undefined, words), 'mhealth.side.groups {"n":6}');
});

test('« ≥ » on a delay is that of an open bound, not of a missing age', () => {
  const d = (ms: number) => `${ms}ms`;
  assert.equal(ageSaid({ lo: 5, age: 9, open: true }, d), '≥ 9ms');
  assert.equal(ageSaid({ lo: 5, age: 9 }, d), '9ms');
  assert.equal(ageSaid(undefined, d), '—');
});

test('a partial rate is a floor, and a floor of nothing says nothing', () => {
  const f = (v: number) => `${v}B`;
  assert.equal(rateFigure(5, true, f, 'none'), '≥ 5B');
  assert.equal(rateFigure(5, false, f, 'none'), '5B');
  assert.equal(rateFigure(0, false, f, 'none'), 'none');
  assert.equal(rateFigure(0, true, f, 'none'), '—');
  assert.equal(rateFigure(undefined, true, f, 'none'), '—');
});

test('two directories of one disk count its free space once', () => {
  const dir = (dir: string, used: number, same_disk?: boolean) => ({ dir, total: 1000, used, same_disk });
  assert.equal(freeOf([dir('a', 400, true), dir('b', 400, true)]), 600);
  assert.equal(freeOf([dir('a', 400, true), dir('b', 400, true), dir('c', 100)]), 1500);
  assert.equal(freeOf([dir('a', 400, true), dir('b', 700, true)]), 900);
  assert.equal(freeOf([{ dir: 'a' }]), undefined);
  assert.equal(freeOf([]), undefined);
});

test('a quorum that was not read says nothing of the controller', () => {
  const map = (voter: boolean) => ({ racks: [{ machines: [{ brokers: [{ voter }] }] }] }) as unknown as Parameters<typeof quorumRead>[0];
  assert.equal(quorumRead(map(true)), true);
  assert.equal(quorumRead(map(false)), false);
  assert.equal(quorumRead(null), false);
});

test('an offline directory says that its content is unknown, one that answers says nothing', () => {
  const words = { t: ((k: string) => k) as Parameters<typeof offlineRows>[1]['t'] };
  assert.deepEqual(offlineRows({ offline: true }, words).map((r) => r.value), ['disks.offlineBody']);
  assert.deepEqual(offlineRows({}, words), []);
});
