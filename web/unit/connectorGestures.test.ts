// The gestures of a cause, in "What to do?": `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { gesturesOf, type GestureInput } from '../src/pages/connector/gestures.ts';

const words = { t: ((k: string, v?: Record<string, unknown>) => `${k}${v ? ` ${Object.values(v).join(' ')}` : ''}`) as never };
const input = (more: Partial<GestureInput>): GestureInput => ({
  gestures: ['read_message', 'edit_config', 'open_acls', 'open_topic', 'restart_task'],
  task: 1,
  held: [{ topic: 'orders', partition: 3, position: 42 }],
  topics: ['orders'],
  reads: true,
  href: (path, query) => `${path}${query ? `?${new URLSearchParams(query as Record<string, string>)}` : ''}`,
  words,
  ...more,
});
const ids = (more: Partial<GestureInput>) => gesturesOf(input(more)).map((g) => g.testid);

test('every gesture served has its place, in the order served', () => {
  const out = gesturesOf(input({}));
  assert.deepEqual(out.map((g) => g.testid), ['cause-read', 'cause-config', 'cause-acls', 'cause-topic', 'cause-restart']);
  assert.deepEqual(out.map((g) => g.href ?? g.run), ['/messages?topic=orders&partition=3&around=42', 'config', '/security', '/t/orders', 'restart']);
  assert.ok(out.every((g) => !g.shut));
});

test('a gesture the reader may not make is said with its reason, never dropped', () => {
  const out = gesturesOf(input({ shut: 'why', reads: false }));
  assert.equal(out.length, 5);
  assert.deepEqual(out.filter((g) => g.shut).map((g) => [g.testid, g.shut, g.href, g.run]), [
    ['cause-read', 'connect.gesture.readShut', undefined, undefined],
    ['cause-config', 'why', undefined, undefined],
    ['cause-restart', 'why', undefined, undefined],
  ]);
});

test('nothing to lead to: said, not dropped', () => {
  assert.deepEqual(gesturesOf(input({ gestures: ['read_message', 'open_topic'], held: [], topics: [] })).map((g) => g.shut), ['connect.gesture.noPosition', 'connect.gesture.noTopic']);
});

test('the connector itself is restarted as a whole', () => {
  assert.deepEqual(gesturesOf(input({ gestures: ['restart_task'], task: -1 })).map((g) => [g.text, g.run]), [['connect.act.restart', 'restart']]);
});

test('an unknown gesture is named', () => {
  assert.deepEqual(ids({ gestures: ['drop_table' as never] }), ['cause-other']);
  assert.equal(gesturesOf(input({ gestures: ['drop_table' as never] }))[0].text, 'connect.gesture.other drop_table');
});
