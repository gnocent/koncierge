import test from 'node:test';
import assert from 'node:assert/strict';
import { restRows, sortRest } from '../src/pages/groups/rest.ts';

const host = (h: string, members: number, delay?: number, known = true) => ({ host: h, members, delay_hi_ms: delay, delay_known: known }) as never;

test('the rest is what the topology knows less what the drawing shows', () => {
  const rows = restRows('host', { hosts: [host('a', 1, 0), host('b', 2, 5000), host('c', 1)] }, new Set(['a']));
  assert.deepEqual(rows.map((r) => r.value), ['b', 'c']);
  assert.equal(rows[1].third, undefined, 'a delay not known stays unknown');
});

test('longest delay first, unknown last, and 0 is up to date, not unknown', () => {
  const rows = restRows('host', { hosts: [host('a', 1, 0), host('b', 1, 28000), host('c', 1, undefined, false), host('d', 1, 2000)] }, new Set());
  assert.deepEqual(sortRest(rows, 'third').map((r) => r.value), ['b', 'd', 'a', 'c']);
  assert.deepEqual(sortRest(rows, 'third', true).map((r) => r.value), ['a', 'd', 'b', 'c']);
});

test('names sort numerically, members from the largest', () => {
  const rows = restRows('host', { hosts: [host('10.0.0.10', 1), host('10.0.0.9', 3)] }, new Set());
  assert.deepEqual(sortRest(rows, 'name').map((r) => r.value), ['10.0.0.9', '10.0.0.10']);
  assert.deepEqual(sortRest(rows, 'members').map((r) => r.value), ['10.0.0.9', '10.0.0.10']);
});

test('sub-networks: the hosts count is the third column, no address is skipped for empty name', () => {
  const rows = restRows('subnet', { nets: [{ net: '10.1.0.0/24', hosts: 4, members: 6, groups: 2, classes: {} }, { net: '', hosts: 1, members: 1, groups: 1, classes: {} }] }, new Set());
  assert.deepEqual(rows, [{ value: '10.1.0.0/24', members: 6, third: 4 }]);
});

test('a machine that holds a late partition is not counted among those where nothing waits', async () => {
  const { quiet } = await import('../src/pages/groups/rest.ts');
  const rows = restRows('host', { hosts: [{ host: 'a', members: 1, late: false }, { host: 'b', members: 1, late: true, delay_hi_ms: 90000, delay_known: true }, { host: 'c', members: 1, classes: { act: 1 } }] } as never, new Set());
  assert.deepEqual(rows.map((r) => r.late), [false, true, undefined], 'a server that does not say leaves the machine unsaid');
  assert.equal(quiet(rows), 1);
});
