// The order, the blocks and the packets of the alerts going on: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { FollowedAlert } from '../src/lib/api/alerts';
import { layout, order, chosen, stack } from '../src/pages/alerts/now/rows.ts';

let n = 100;
const alert = (id: string, more: object = {}, episode: object = {}): FollowedAlert => ({ cluster: 'c', id, kind: 'growing_lag', severity: 'warn', total: 1, since: 10, episode: { id: n++, ...episode } as never, ...more });
const cause = (episode: number) => ({ episode, kind: 'broker_lost', object: { kind: 'broker' as const, name: '7', n: 1 }, at: 1, followers: 1 });
const ids = (l: FollowedAlert[]) => l.map((a) => a.id);
const lines = (l: { alerts: FollowedAlert[] }[]) => l.map((x) => ids(x.alerts).join('+'));

test('storage first; silenced after the others, taken after the untaken, severe first, then the oldest; waiting and closing last', () => {
  const list = [
    alert('closing', { gone: 5 }), alert('waiting', { episode: undefined }), alert('hushed', { silenced: true, severity: 'severe' }),
    alert('taken', { severity: 'severe' }, { taken: { by: 'n' } }), alert('young', { since: 20 }), alert('old'), alert('grave', { severity: 'severe' }),
    alert('storage', { kind: 'storage_failed', silenced: true }),
  ];
  assert.deepEqual(ids(order(list)), ['storage', 'grave', 'old', 'young', 'taken', 'hushed', 'waiting', 'closing']);
});

test('each cause has its box, its alerts under it, the others apart; the cause itself is no line', () => {
  const root = alert('root', { kind: 'broker_lost' }, { id: 1 });
  const r = layout([root, alert('a', { follows: { episode: 1, how: 'time' } }), alert('b')], [cause(1)], { lines: 10, blocks: 2 });
  assert.deepEqual([r.blocks.map((b) => [b.cause.episode, lines(b.lines)]), lines(r.rest), r.more], [[[1, ['a']]], ['b'], 0]);
});

test('a cause without room for its box: its alerts are with the others, and so is it', () => {
  const list = [alert('root2', {}, { id: 2 }), alert('a', { follows: { episode: 1, how: 'time' } }), alert('b', { follows: { episode: 2, how: 'time' } })];
  const r = layout(list, [cause(1), cause(2)], { lines: 10, blocks: 1 });
  assert.deepEqual([r.blocks.length, lines(r.rest).sort()], [1, ['b', 'root2']]);
});

test('short of room: the alike make one line, what does not fit is counted', () => {
  const list = [alert('a'), alert('b'), alert('c', { severity: 'severe' }), alert('d', {}, { taken: { by: 'n' } }), alert('e', { silenced: true })];
  assert.deepEqual(lines(layout(list, [], { lines: 5, blocks: 0 }).rest), ['c', 'a', 'b', 'd', 'e']);
  assert.deepEqual(lines(layout(list, [], { lines: 4, blocks: 0 }).rest), ['c', 'a+b', 'd', 'e']);
  const tight = layout(list, [], { lines: 3, blocks: 0 });
  assert.deepEqual([lines(tight.rest), tight.more], [['c', 'a+b'], 2]);
});

test('the alert chosen by default is not one the address asked for, so it is not noted as seen', () => {
  const items = [{ id: 'a', episode: { id: 1 } }, { id: 'b', episode: { id: 2 } }] as unknown as Parameters<typeof chosen>[0];
  assert.deepEqual(chosen(items, 0, '', 'b'), { alert: items[1], byAddress: false });
  assert.deepEqual(chosen(items, 0, 'a', 'b'), { alert: items[0], byAddress: false });
  assert.deepEqual(chosen(items, 2, 'a', 'a'), { alert: items[1], byAddress: true });
  assert.equal(chosen(items, 9, '', 'a').alert, undefined);
});

test('stack: a block keeps the height of its box, and the lines shrink to fit', () => {
  const roomy = stack([1, 3], 1, 600);
  assert.equal(roomy.rh, 48);
  assert.deepEqual(roomy.blocks, [{ y: 0, h: 96 }, { y: 106, h: 156 }]);
  assert.deepEqual(roomy.rest, { y: 272, h: 60 });
  const tight = stack([8], 1, 340);
  assert.ok(tight.rh >= 30 && tight.rh < 36 && tight.rest!.y + tight.rest!.h <= 340);
  assert.ok(stack([20], 0, 340).need > 340);
  assert.deepEqual(stack([], 2, 300).rest, { y: 0, h: 96 });
});
