// Unit tests of the layout of the frieze of lanes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { apart, BOX, counted, fitted, GAP, TOP, TOP_BARE, UNDER, gather, heights, place, step } from '../src/components/lanes/layout.ts';
import type { LanesData, Mark } from '../src/components/lanes/types.ts';

const mark = (id: string, o: Partial<Mark> = {}): Mark => ({ id, at: 1000, to: 2000, tone: 'warn', text: id, title: id, ...o });
const groups = { key: 'late', many: (n: number) => `${n} consumer groups en retard` };
const data = (alerts: Mark[], o: Partial<LanesData> = {}): LanesData => {
  const lane = (items: Mark[] = []) => ({ total: items.length, items });
  return { from: 0, to: 10_000, now: 10_000, past: false, gaps: [], lanes: { alerts: lane(alerts), events: lane(), operations: lane(), gestures: lane() }, ...o };
};

test('the thin lanes keep their height and the open one takes what is left', () => {
  const h = heights(data([]), 'events', 700);
  assert.deepEqual([h.alerts.h, h.operations.h, h.gestures.h], [40, 46, 40]);
  assert.equal(h.alerts.y, TOP);
  assert.equal(h.events.y, TOP + 40 + GAP);
  assert.equal(h.gestures.y + h.gestures.h, 700 - UNDER);
  const many = Array.from({ length: 30 }, (_, i) => mark(`a${i}`));
  assert.equal(heights(data(many), 'events', 640).alerts.h, 100);
  assert.equal(heights(data(many), 'events', 900).alerts.h, 156);
  assert.equal(heights(data(many), 'gestures', 900).events.h, 54);
  assert.equal(heights(data([]), 'events', 100).events.h, 0);
});

test('what repeats is one line, of the same group, tone and state', () => {
  const l = gather([mark('a', { group: groups }), mark('b', { group: groups, at: 500 }), mark('c', { group: groups, open: true, to: undefined }), mark('d', { group: groups, tone: 'bad' })], 9);
  assert.deepEqual(l.map((x) => [x.kind, x.n, x.tone, x.open]), [['one', 1, 'bad', false], ['one', 1, 'warn', true], ['group', 2, 'warn', false]]);
  assert.deepEqual([l[2].from, l[2].to], [500, 2000]);
  assert.equal(l[1].to, undefined);
});

test('what nothing ties to the cause comes first, added up, and what does not fit is added up last', () => {
  const tied = Array.from({ length: 9 }, (_, i) => mark(`t${i}`, { tie: 'established', tone: i ? 'warn' : 'bad' }));
  const old = [mark('o1', { open: true, to: undefined }), mark('o2', { count: 4 })];
  const l = gather([...tied, ...old], 4);
  assert.deepEqual(l.map((x) => [x.kind, x.others, x.n, x.ringing]), [['rest', true, 5, 1], ['one', false, 1, 0], ['one', false, 1, 0], ['rest', false, 7, 0]]);
  assert.equal(l[1].marks[0].id, 't0');
  assert.deepEqual(gather([mark('o1'), ...tied], 2).map((x) => x.kind), ['one', 'rest']);
  assert.equal(gather([mark('x'), mark('y')], 9).length, 2);
});

test('the words go in the bar, after it, before it, or into the frame', () => {
  const at = { x0: 200, x1: 1100, need: 120 };
  assert.deepEqual(place({ ...at, x: 300, to: 600 }), { x: 307, anchor: 'start', room: 288 });
  assert.deepEqual(place({ ...at, x: 300, to: 320 }), { x: 326, anchor: 'start', room: 774 });
  assert.deepEqual(place({ ...at, x: 1050, to: 1060 }), { x: 1043, anchor: 'end', room: 843 });
  const lens = { a: 400, b: 900 };
  assert.deepEqual(place({ ...at, x: 350, to: 1100, lens }), { x: 408, anchor: 'start', room: 492 });
  assert.equal(place({ ...at, x: 450, to: 1100, lens }).room, 900 - 450 - 12);
  // The words before a bar that opens near the end of the frame are cut at its left edge, the whole in the bubble.
  assert.deepEqual(place({ ...at, need: 500, x: 900, to: 1100, lens: { a: 600, b: 1100 } }), { x: 893, anchor: 'end', room: 900 - 605 - 7 });
  // The bar itself has more room than what is left before it in the frame: they are in it.
  assert.equal(place({ ...at, need: 500, x: 900, to: 1100, lens: { a: 850, b: 1100 } }).anchor, 'start');
});

test('the arrows go along a line, then to the nearest mark of the line above or below', () => {
  // Two lines: the second one a few pixels uneven, as bars and signs are.
  const at = [{ x: 300, y: 20 }, { x: 100, y: 22 }, { x: 500, y: 20 }, { x: 110, y: 60 }, { x: 420, y: 66 }];
  assert.equal(step(at, 1, 'ArrowRight'), 0);
  assert.equal(step(at, 1, 'ArrowLeft'), 1);
  assert.equal(step(at, 0, 'End'), 2);
  assert.equal(step(at, 2, 'Home'), 1);
  assert.equal(step(at, 2, 'ArrowDown'), 4);
  assert.equal(step(at, 3, 'ArrowUp'), 1);
  assert.equal(step(at, 3, 'ArrowDown'), 3);
  assert.equal(step(at, 0, 'a'), undefined);
});

test('labels: those that would touch are said as one, and the one they make may take in the next', () => {
  const wide = (n: number) => 24 * n - 8;
  const say = (g: number[]) => ({ tw: wide(g.length), tx: (g[0] + g[g.length - 1] - wide(g.length)) / 2 });
  assert.deepEqual(apart([20, 60, 100], say).map((o) => o.group), [[20], [60], [100]]);
  assert.deepEqual(apart([20, 30, 100], say).map((o) => o.group), [[20, 30], [100]]);
  // 20 and 38 touch; said together they reach the label of 58, which stood clear of both.
  assert.deepEqual(apart([20, 38, 58], say).map((o) => o.group), [[20, 38, 58]]);
  assert.deepEqual(apart([], say), []);
});

test('an alert that followed the cause and opened just now has its words before it', () => {
  const at = { x0: 200, x1: 1100, need: 120, own: true };
  assert.deepEqual(place({ ...at, x: 1095, to: 1100 }), { x: 1088, anchor: 'end', room: 888 });
  assert.equal(place({ ...at, x: 1000, to: 1020 }).anchor, 'start');
});

test('a drawing fitted to its open lane leaves it what it asks for, and no more', () => {
  const data = { focus: undefined, lanes: { alerts: { items: [] }, events: { items: [] }, operations: { items: [] }, gestures: { items: [] } } } as unknown as Parameters<typeof heights>[0];
  const H = fitted(data, 'gestures', TOP_BARE, 128);
  assert.equal(heights(data, 'gestures', H, TOP_BARE).gestures.h, 128);
});

test('a line that stands for the whole lane counts alerts, not « others », and « all open » is said once', () => {
  const open = (n: number) => Array.from({ length: n }, (_, i) => mark(`a${i}`, { open: true, to: undefined }));
  const alone = gather(open(15), 1);
  assert.deepEqual(counted(alone[0], alone.length === 1), { key: 'lanes.alerts.allOpen', n: 15, total: 15 });
  const some = gather([...open(3), mark('c'), mark('d')], 1);
  assert.deepEqual(counted(some[0], true), { key: 'lanes.alerts.open', n: 3, total: 5 });
  assert.deepEqual(counted(gather(open(4), 1)[0], false), { key: 'lanes.others.allOpen', n: 4, total: 4 });
  assert.deepEqual(counted(gather([mark('c'), mark('d')], 1)[0], false), { key: 'lanes.others.closed', n: 2, total: 2 });
});

test('the thin lane of alerts makes room for the box of a cause that stands on it', () => {
  const d = data([mark('a')], { focus: { row: 'alerts' } as never });
  assert.equal(heights(d, 'events', 700).alerts.h, heights(data([mark('a')]), 'events', 700).alerts.h + BOX);
});
