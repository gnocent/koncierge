import assert from 'node:assert/strict';
import { test } from 'node:test';

const { rows, sorted } = await import('../src/pages/fleet/table.ts');

const item = (name: string, state: string, produce?: number) => ({ id: name, name, environment: '', state, summary: { produce }, totals: { topics: 3, groups: 1 } });
const list = rows([item('b', 'ok', 5), item('n', 'never'), item('a', 'ok', 9)] as never, {});
const names = (l: typeof list) => l.map((r) => r.c.name).join();

test('the order of the server without a sort, and in place with one', () => {
  assert.equal(names(sorted(list, null, null)), 'b,n,a');
  assert.equal(names(sorted(list, 'name', 'asc')), 'a,b,n');
});

test('a cluster whose first reading is under way has no figure', () => {
  const [r] = rows([{ ...item('r', 'reading'), totals: { topics: 0, groups: 0 } }] as never, {});
  assert.deepEqual([r.topics, r.groups, r.brokers, r.racks], [undefined, undefined, undefined, undefined]);
});

test('what is not measured stays last both ways, never a zero', () => {
  assert.equal(names(sorted(list, 'produced', 'asc')), 'b,a,n');
  assert.equal(names(sorted(list, 'produced', 'desc')), 'a,b,n');
  assert.equal(list[1].topics, undefined);
});

test('the versions the brokers run are read from the summary, sort as numbers, the unknown last', () => {
  const v = (name: string, ...kafka: string[]) => ({ ...item(name, 'ok'), summary: { kafka: kafka.length ? kafka : undefined, version: '3.9-IV0' } });
  const l = rows([v('a', '3.10.0'), v('b'), v('c', '3.9.1', '3.8.0')] as never, {});
  assert.deepEqual(l.map((r) => r.version), ['3.10.0', undefined, '3.9.1, 3.8.0']);
  assert.equal(names(sorted(l, 'version', 'asc')), 'c,a,b');
  assert.equal(names(sorted(l, 'version', 'desc')), 'a,c,b');
});

test('the racks are those with a name: none declared says 0, not read says nothing', async () => {
  const { racksOf } = await import('../src/pages/fleet/table.ts');
  const topo = (...names: string[]) => ({ racks: names.map((name) => ({ name, hosts: [] })) }) as never;
  assert.equal(racksOf(topo('a', 'b')), 2);
  assert.equal(racksOf(topo('')), 0);
  assert.equal(racksOf(undefined), undefined);
  const blocks = { x: { topology: { racks: [{ name: 'r1', hosts: [{ brokers: [{ online: true }] }] }, { name: '', hosts: [] }] } } };
  const l = rows([item('x', 'ok'), item('n', 'never')] as never, blocks as never);
  assert.deepEqual(l.map((r) => r.racks), [1, undefined]);
  assert.equal(names(sorted(l, 'racks', 'asc')), 'x,n');
});
