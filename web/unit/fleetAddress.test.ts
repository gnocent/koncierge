// The address of the fleet: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { choose, readAddress, translate, rowKey } from '../src/pages/fleet/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('the screen as it opens', () => {
  assert.deepEqual(readAddress(q('')), { env: null, view: 'draw', sort: null, dir: null, q: '', span: '24h', cluster: null });
});

test('a sort is the table', () => {
  const a = readAddress(q('sort=name&dir=desc&env=none&span=7d&cluster=x&q=k'));
  assert.deepEqual([a.view, a.sort, a.dir, a.env, a.span, a.cluster, a.q], ['table', 'name', 'desc', 'none', '7d', 'x', 'k']);
  assert.equal(readAddress(q('as=table')).view, 'table');
  assert.deepEqual([readAddress(q('sort=sick')).view, readAddress(q('dir=asc')).dir], ['draw', null]);
});

test('the old addresses', () => {
  const of = (s: string) => translate(q(s));
  for (const v of ['controle', 'topologie', 'dense', 'full', 'synthese']) assert.deepEqual(of(`as=${v}`), { as: null });
  assert.deepEqual(of('dense=1'), { dense: null });
  assert.deepEqual(of('env=backup,production'), { env: 'backup' });
  assert.deepEqual(of('sort=activity'), { sort: 'produced', dir: 'desc' });
  assert.deepEqual(of('sort=sick'), { sort: null, dir: null });
  for (const s of ['', 'as=table&sort=name', 'sort=env&env=none&q=a&span=7d&cluster=c']) assert.equal(of(s), null);
});

test('the chosen cluster, and none by default', () => {
  assert.equal(choose('b', ['a', 'b']), 'b');
  assert.equal(choose('z', ['a', 'b']), null);
  assert.equal(choose(null, ['a', 'b']), null);
  assert.equal(choose(null, []), null);
});

test('the arrows move along the rows and stop at their ends, Enter chooses, Escape goes back', () => {
  const ids = ['a', 'b', 'c'];
  assert.equal(rowKey(ids, 'b', 'ArrowDown'), 'c');
  assert.equal(rowKey(ids, 'c', 'ArrowRight'), 'c');
  assert.equal(rowKey(ids, 'a', 'ArrowUp'), 'a');
  assert.equal(rowKey(ids, 'b', 'Enter'), 'b');
  assert.equal(rowKey(ids, 'b', 'Escape'), null);
  assert.equal(rowKey(ids, 'b', 'x'), undefined);
});
