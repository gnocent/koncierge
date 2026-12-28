// The address of the Teams screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readAddress, translate } from '../src/pages/teams/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('the screen as it opens', () => {
  assert.deepEqual(readAddress(q('tab=teams')), { axis: 'team', view: 'draw', lu: null, give: null, teams: [] });
});

test('by object is a table, with several teams', () => {
  const a = readAddress(q('by=object&team=A,-&lu=topic:x.y'));
  assert.deepEqual([a.axis, a.view, a.teams, a.lu], ['object', 'table', ['A', '-'], { kind: 'topic', name: 'x.y' }]);
  assert.deepEqual(readAddress(q('by=object&team=a,b&team=c')).teams, ['a,b', 'c']);
  assert.deepEqual(readAddress(q('team=a,b')).teams, ['a,b']);
});

test('give: the team of the form opens nothing', () => {
  const a = readAddress(q('give=group:g&team=New&rule=%5Eg%24'));
  assert.deepEqual([a.give, a.teams], [{ kind: 'group', name: 'g', rule: '^g$', team: 'New' }, []]);
});

test('the old addresses', () => {
  const of = (s: string) => translate(q(s));
  assert.deepEqual(of('as=portfolios'), { set: { as: 'table' } });
  assert.deepEqual(of('as=list'), { set: { as: null, by: 'object' } });
  assert.deepEqual(of('as=objects'), { set: { as: null, by: 'object' } });
  assert.deepEqual(of('open=team:'), { set: { open: null, lu: 'team:-' } });
  assert.deepEqual(of('open=team:A'), { set: { open: null, lu: 'team:A' } });
  assert.deepEqual(of('open=t:x'), { set: { open: null, lu: 'topic:x' } });
  assert.deepEqual(of('open=g:x'), { set: { open: null, lu: 'group:x' } });
  assert.deepEqual(of('type=principal&team=A'), { security: { tab: 'users', team: 'A' } });
  assert.equal(of('tab=teams&lu=team:A'), null);
});
