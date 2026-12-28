// What the History tab shows when nothing is chosen, and the names of its rebalances: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StoredEvent } from '../src/lib/api/alerts.ts';
import type { Move } from '../src/lib/groupStory.ts';
import type { HistoryFacts } from '../src/pages/group/history/facts.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { defaultPick, moveNamed, movesOf, samePick } = await import('../src/pages/group/history/pick.ts');

const move = (at: number, o: Partial<Move> = {}): Move => ({ at, from: at, exact: true, vague: false, joined: [], left: [], ...o });
const told = (...l: Move[]) => l.map((m, i) => ({ id: String(10 + i), move: m, event: null }));
const rung = (key: string, type: string) => ({ key, type, name: key, since: 1, until: null, on: null });
const f = (o: Partial<HistoryFacts> = {}) => ({ moment: null, rung: [], caught: null, changes: null, ...o }) as Pick<HistoryFacts, 'moment' | 'rung' | 'caught' | 'changes'>;
const moment = { at: 5 } as HistoryFacts['moment'], caught = { open: false } as HistoryFacts['caught'];
const out = move(1, { left: ['a'] }), back = move(2, { joined: ['a'] });

test('the moment that explains the lag comes first', () => {
  assert.deepEqual(defaultPick(f({ moment, rung: [rung('x', 'group_lag')], caught }), told(out, back), false), { kind: 'moment' });
});

test('nobody reads: the alert, that of the lag without reader first; with members, the moves come before an alert', () => {
  const alerts = [rung('x', 'group_lag'), rung('y', 'stopped_with_lag')];
  assert.deepEqual(defaultPick(f({ rung: alerts }), told(out), true), { kind: 'fact', key: 'y' });
  assert.deepEqual(defaultPick(f({ rung: alerts }), told(out, back), false), { kind: 'move', id: '11' });
  assert.deepEqual(defaultPick(f({ rung: alerts.slice(0, 1) }), [], false), { kind: 'fact', key: 'x' });
});

test('the last return of who left, else the last change', () => {
  assert.deepEqual(defaultPick(f(), told(out, back, move(3, { left: ['b'] })), false), { kind: 'move', id: '11' });
  assert.deepEqual(defaultPick(f(), told(out), false), { kind: 'move', id: '10' });
  assert.deepEqual(defaultPick(f(), told(move(1, { exact: false, joined: ['a'] }), move(2, { exact: false, left: ['a'] })), false), { kind: 'move', id: '11' });
});

test('the changes that Kafka only counts come before the alert that counts them', () => {
  const changes = { count: 120, from: 0, last: 5, over: true };
  assert.deepEqual(defaultPick(f({ changes, rung: [rung('x', 'group_rebalancing')] }), [], false), { kind: 'changes' });
  assert.deepEqual(defaultPick(f({ changes, moment }), [], false), { kind: 'moment' });
});

test('a lag caught up, else nothing', () => {
  assert.deepEqual(defaultPick(f({ caught }), [], false), { kind: 'caught' });
  assert.equal(defaultPick(f(), [], false), null);
});

const ev = (id: number, at: number, type: string, details = {}) => ({ id, ts_hi: at * 1000, type, details }) as unknown as StoredEvent;

test('a move has the name of its event, its number and its date, else its time; the first capture is not a move', () => {
  const events = [ev(9, 30, 'group_rebalanced'), ev(7, 20, 'group_members_changed'), ev(3, 10, 'group_members_changed', { baseline: true }), ev(5, 25, 'group_state_changed')];
  assert.deepEqual(movesOf({ moves: [move(20), move(30), move(40)] }, events).map((m) => [m.id, m.event?.id ?? null]), [['7-20000', 7], ['9-30000', 9], ['40', null]]);
});

test('the numbers of the events start again each week: over a Monday each move keeps its own name, and an address finds the one it names', () => {
  const events = [ev(1, 20, 'group_rebalanced'), ev(2, 30, 'group_rebalanced'), ev(1, 40, 'group_rebalanced'), ev(2, 50, 'group_rebalanced')];
  const moves = movesOf({ moves: [move(20), move(30), move(40), move(50)] }, events);
  assert.equal(new Set(moves.map((m) => m.id)).size, 4);
  assert.equal(moveNamed('1-20000', moves)?.move.at, 20);
  assert.equal(moveNamed('1-40000', moves)?.move.at, 40);
  // An address written before the date was in it: the latest that bears the number.
  assert.equal(moveNamed('2', moves)?.move.at, 50);
  // That of a week gone by names nothing, rather than another one.
  assert.equal(moveNamed('2-9000', moves), undefined);
  assert.equal(moveNamed(null, moves), undefined);
});

test('two choices are the same by their kind and their name', () => {
  assert.ok(samePick({ kind: 'object', choice: { kind: 'host', key: 'h' } }, { kind: 'object', choice: { key: 'h', kind: 'host' } }));
  assert.ok(samePick({ kind: 'moment' }, { kind: 'moment' }));
  assert.ok(!samePick({ kind: 'move', id: '1' }, { kind: 'fact', key: '1' }));
  assert.ok(!samePick({ kind: 'move', id: '1' }, { kind: 'move', id: '2' }));
  assert.ok(!samePick(null, null));
});
