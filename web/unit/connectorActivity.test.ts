// The activity of one connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Lane, Mark } from '../src/lib/connectHistory.ts';
import { activity, bars, CELLS, waitingTone } from '../src/pages/connector/activity.ts';

const H = 3_600_000;
const [from, to] = [0, 24 * H];
const seg = (a: number, b: number, state: string, cls = state) => ({ from: a * H, to: b * H, state, cls });
const lane = (task: number | undefined, ...segs: Lane['segs']): Lane => ({ id: task === undefined ? 'connector' : `task:${task}`, task, segs });
const mark = (at: number, red = false): Mark => ({ at, icon: red ? 'severe' : 'claim', red, say: `m${at}`, line: `l${at}` });

test('one failed task: its lane says since when, the connector line is left out', () => {
  const a = activity({ lanes: [lane(undefined, seg(0, 24, 'FAILED')), lane(0, seg(0, 24, 'RUNNING')), lane(1, seg(0, 3, 'RUNNING'), seg(3, 10, 'FAILED'), seg(10, 24, 'FAILED'))], marks: [], lag: [{ t: 3600, v: 5 }, { t: 3700, v: 9 }, { t: 7200, v: null }], from, to });
  assert.deepEqual(a.lanes.map((l) => [l.task, l.state, l.failedSince]), [[0, 'RUNNING', undefined], [1, 'FAILED', 3 * H]]);
  assert.deepEqual(a.lanes[1].stretches.map((s) => s.look), ['ok', 'bad', 'bad']);
  assert.equal(a.lag.length, CELLS);
  assert.deepEqual([a.lag[4], a.lag[8], a.ages.every((v) => v === null)], [9, null, true]);
});

test('a minute of failure or of restart in fifteen days is drawn, over what runs beside it, and stays in the lane', () => {
  const day = 24 * H, end = 15 * day, minute = 60_000;
  // The abscissa of the page: rounded to a tenth of a pixel, so that a minute often begins and ends on the same one.
  const x = (ms: number) => Math.round((200 + (ms / end) * 800) * 10) / 10;
  for (const at of [0, 3 * day, 3 * day + 7 * minute, end - minute]) {
    const [l] = activity({ lanes: [lane(0, { from: 0, to: at, state: 'RUNNING', cls: 'RUNNING' }, { from: at, to: at + minute, state: 'FAILED', cls: 'FAILED' }, { from: at + minute, to: end, state: 'RUNNING', cls: 'RUNNING' })], marks: [], from: 0, to: end }).lanes;
    const last = bars(l.stretches, 0, end, x).at(-1)!;
    assert.deepEqual([last.s.cls, last.width, last.x >= 200 && last.x + last.width <= 1000], ['FAILED', 3, true], String(at));
  }
  // What is out of the period is not drawn.
  assert.deepEqual(bars([{ from: -2 * day, to: 0, look: 'bad', cls: 'FAILED' }, { from: 0, to: end, look: 'ok', cls: 'RUNNING' }], 0, end, x).map((b) => b.s.cls), ['RUNNING']);
});

test('a gap at the end: the state is not known, not running', () => {
  const [l] = activity({ lanes: [lane(0, seg(0, 20, 'RUNNING'), { from: 20 * H, to, cls: 'gap' })], marks: [], from, to }).lanes;
  assert.deepEqual([l.state, l.stretches[1].look], [null, 'none']);
});

test('a deleted connector: its date, and the connector line when there is no task', () => {
  const a = activity({ lanes: [lane(undefined, seg(0, 12, 'RUNNING'))], marks: [], from, to, deletedAt: 12 * H });
  assert.deepEqual([a.deleted, a.lanes.length, a.lanes[0].state], [12 * H, 1, null]);
});

test('20 gestures close to each other are one, said by its first five', () => {
  const marks = [...Array(20)].map((_, i) => mark(H + i * 1000, i === 7));
  const [g, alone] = activity({ lanes: [], marks: [mark(20 * H), ...marks], from, to }).gestures;
  assert.deepEqual([g.n, g.red, g.icon, g.say.split('\n').length, g.say.endsWith('+15'), alone.n], [20, true, 'severe', 6, true, 1]);
});

test('the connector has a lane beside its tasks only for what none of them holds', () => {
  const lanesFor = (...own: ReturnType<typeof seg>[]) => activity({ lanes: [lane(undefined, ...own), lane(0, seg(0, 24, 'RUNNING'))], marks: [], from, to }).lanes.map((l) => l.task);
  assert.deepEqual(lanesFor(seg(0, 24, 'RUNNING')), [0]);
  assert.deepEqual(lanesFor(seg(0, 12, 'RUNNING'), seg(12, 13, 'RESTARTING')), [undefined, 0]);
  assert.deepEqual(lanesFor({ from: 0, to: 12 * H, cls: 'partial-bad' }), [undefined, 0]);
});

test('the unread count takes the colour of the age of the oldest, neutral when not known', () => {
  assert.deepEqual([0, 30_000, 90_000, 400_000, undefined].map(waitingTone), ['', '', 'warn', 'bad', '']);
});
