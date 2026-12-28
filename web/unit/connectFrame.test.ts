// The geometry of the drawing of the list of the connectors: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ConnectorItem } from '../src/lib/api/ecosystem.ts';
import { EASE, frame, rowsHeight, shortHeight, waits, weekLook } from '../src/pages/connect/frame.ts';

const connector = (name: string, states: string[] = ['RUNNING'], more: Partial<ConnectorItem> = {}): ConnectorItem => ({
  connect: 'main', name, type: 'sink', class: 'S3Sink', state: 'RUNNING', health: states.includes('FAILED') ? 'FAILED' : 'RUNNING',
  task_states: {}, topics: ['t'], topics_total: 1, failures_7d: 0, tasks: states.map((state, id) => ({ id, state, worker: 'connect-1:8083' })), ...more,
});
const draw = (items: ConnectorItem[], narrow = false) => frame({ items, w: 1131, h: 568, narrow });

test('one failed of three: it comes first and tall, the others share what is left', () => {
  const f = draw([connector('b'), connector('a'), connector('z', ['RUNNING', 'FAILED'])]);
  assert.deepEqual(f.rows.map((r) => [r.item.name, r.kind, r.y, r.h]), [['z', 'bad', 38, 154], ['a', 'run', 204, 74], ['b', 'run', 278, 74]]);
  assert.deepEqual([f.separator, f.rest, f.h], [198, null, 404]);
  const [bad, calm] = f.rows;
  assert.deepEqual([bad.big, bad.more, bad.tasks.map((t) => t.task.id)], [true, 0, [0, 1]]);
  // The ribbon out of the connector is as wide as the share of its tasks that run.
  assert.deepEqual(bad.ribbon, { in: 22, out: 11 });
  assert.deepEqual([calm.boxed, calm.ribbon], [true, { in: 18, out: 18 }]);
  assert.ok(bad.tasks[1].x >= bad.tasks[0].x + bad.tasks[0].w);
});

test('paused between the failed and the others, then by name', () => {
  const paused = connector('a-paused', ['PAUSED'], { state: 'PAUSED', health: 'PAUSED' });
  const stopped = connector('b-stopped', [], { state: 'STOPPED', health: 'OTHER' });
  const f = draw([connector('c'), stopped, paused, connector('d', ['FAILED'])]);
  assert.deepEqual(f.rows.map((r) => [r.item.name, r.kind]), [['d', 'bad'], ['a-paused', 'off'], ['b-stopped', 'off'], ['c', 'run']]);
  assert.deepEqual(f.rows[1].ribbon, { in: 18, out: 18 });
});

test('forty-eight connectors: the failed ones stay, the others are thin lines and the rest is counted', () => {
  const items = Array.from({ length: 48 }, (_, i) => connector(`c-${String(i).padStart(2, '0')}`, i < 4 ? ['FAILED'] : ['RUNNING']));
  const f = draw(items);
  assert.deepEqual(f.rows.filter((r) => r.kind === 'bad').map((r) => [r.big, Math.round(r.h)]), Array(4).fill([false, 75]));
  const thin = f.rows.filter((r) => r.kind === 'run');
  assert.deepEqual([thin.length, thin[0].h, thin[0].boxed, thin[0].endH, f.rest?.n, f.rest?.running], [6, 26, false, 0, 38, true]);
  assert.equal(f.h, 568);
  // A hidden one that is paused is not said to run.
  items[47] = connector('c-47', [], { state: 'PAUSED', health: 'PAUSED' });
  items[46] = connector('c-46', ['UNASSIGNED'], { health: 'OTHER' });
  assert.equal(draw(items).rest?.running, false);
});

test('all failed: each keeps a row, and the drawing grows', () => {
  const f = draw(Array.from({ length: 10 }, (_, i) => connector(`c${i}`, ['FAILED'])));
  assert.deepEqual([f.rows.length, f.rows[0].h, f.separator, f.rest, f.h], [10, 58, null, null, 658]);
});

test('no connector: nothing is drawn', () => {
  const f = draw([]);
  assert.deepEqual([f.rows, f.separator, f.rest, f.h], [[], null, null, 90]);
});

test('six tasks: three blocks and a count in the tall form, the failed ones first', () => {
  const f = draw([connector('a', ['RUNNING', 'RUNNING', 'RUNNING', 'RUNNING', 'FAILED', 'FAILED'])]);
  assert.deepEqual([f.rows[0].tasks.map((t) => t.task.id), f.rows[0].more], [[4, 5, 0], 3]);
  // In a calm row every task has its block while it is wide enough.
  assert.equal(draw([connector('a', Array(6).fill('RUNNING'))]).rows[0].tasks.length, 6);
  const many = draw([connector('a', Array(40).fill('RUNNING'))]).rows[0];
  assert.equal(many.tasks.length + many.more, 40);
  assert.ok(many.more > 0 && many.tasks.at(-1)!.x + many.tasks.at(-1)!.w <= draw([]).x.c1);
});

test('at 1280 the columns are closer', () => {
  assert.deepEqual(draw([], true).x, { a0: 14, a1: 190, c0: 226, c1: 723, z0: 763, z1: 953, w0: 971, w1: 1117 });
});

test('only RUNNING is green in the seven days, and what was not followed is hatched', () => {
  const looks = ['RUNNING', 'UNASSIGNED', 'RESTARTING', 'PAUSED', 'STOPPED', 'FAILED', undefined].map((s) => weekLook('state', s));
  assert.deepEqual(looks, ['ok', 'warn', 'warn', 'off', 'off', 'bad', 'missing']);
  assert.equal(weekLook('gap', 'RUNNING'), 'missing');
});

test('sixty connectors, twelve failed: the box keeps the height of every row and of the count', () => {
  const items = Array.from({ length: 60 }, (_, i) => connector(`c-${String(i).padStart(2, '0')}`, i < 12 ? ['FAILED'] : ['RUNNING']));
  const need = rowsHeight(items);
  const f = frame({ items, w: 1131, h: need, narrow: false });
  assert.ok(need > 568);
  assert.ok(f.rows.at(-1)!.y + f.rows.at(-1)!.h <= need && f.rest!.y <= need - 40, `${need} ${f.h}`);
});

test('a short list is drawn whole at its ease, a long one takes the room', () => {
  assert.equal(shortHeight([connector('z', ['RUNNING', 'FAILED']), connector('a'), connector('b')]), 404);
  assert.ok(EASE > 404);
  assert.equal(shortHeight(Array.from({ length: 60 }, (_, i) => connector(`c-${i}`))), null);
});

test('a connector that runs waits when it has no task, or one without a worker or restarting', () => {
  for (const c of [connector('none', []), connector('lost', ['RUNNING', 'UNASSIGNED'], { health: 'OTHER' }), connector('again', ['RESTARTING'], { health: 'OTHER' })]) assert.equal(waits(c), true, c.name);
  assert.equal(waits(connector('up')), false);
  assert.equal(waits(connector('down', ['FAILED', 'UNASSIGNED'])), false);
  assert.equal(draw([connector('none', [])]).rows[0].ribbon.out, 3);
});
