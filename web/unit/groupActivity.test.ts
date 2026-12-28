// Unit tests of the frame of the Activity drawing of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import { groupModel } from '../src/lib/groupModel.ts';
import { dayFrame } from '../src/pages/group/activity/frame.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const AT = 2_000_000;

/** `n` partitions on 4 members, one a machine; `late`: all behind; `from`: the first column collected out of 96. */
function model({ n = 12, late = false, from = 0 } = {}) {
  const members = range(4).map((i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.${i}.1` }));
  const positions = range(n).map((p) => ({ topic: 't', partition: p, member: members[p % 4].id, lag: late ? 100 : 0, rate: 4, produced: 5, behind: late ? 600_000 : 0 }));
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members }, positions, positions_total: n, topics: [{ topic: 't', partitions: n, lag: 0 }], brokers: [], roles: {} } as unknown as GroupDetail;
  const cells = range(96).map((i) => (i < from ? null : 10));
  const grid = { from: AT - 86400, step: 900, hours: 96, rows: range(n).map((p) => ({ partition: p, cells, produced: cells, read: cells })) };
  return groupModel({ detail, grids: { t: grid } as never, at: AT * 1000 });
}
const frame = (w: number, over: Parameters<typeof model>[0] = {}, past = false) => dayFrame({ model: model(over), events: [], w, h: 579, past, offsetMin: 0 });

test('the columns at the three widths: names, time, the six hours to come, the values of the moment', () => {
  for (const w of [971, 1131, 1611]) {
    const f = frame(w);
    assert.deepEqual([f.x.l, f.x.x0, f.x.x1, f.x.v0, f.x.v1], [134, 134, w - 172, w - 160, w - 14]);
    assert.equal(f.ahead, 6 * 3600);
    assert.equal(f.x.xn, f.axis.x(AT));
    assert.ok(Math.abs(f.x.xn - (134 + ((w - 172 - 134) * 4) / 5)) < 0.2);
    assert.ok(f.x.xe <= f.x.xn && f.x.xe > f.x.xn - 1);
  }
});

test('cut: the fold takes 96 px and what is to come is half of what is read', () => {
  const f = frame(1131, { from: 88 });
  assert.equal(f.x.x0, 134 + 96);
  assert.equal(f.ahead, 1800);
});

test('a past date has no time to come: now is at the right end of the drawing', () => {
  const f = frame(1131, {}, true);
  assert.equal(f.ahead, 0);
  assert.equal(f.x.xn, f.x.x1);
});

test('the bands follow one another in their order, 11 px apart, down to the axis', () => {
  for (const late of [false, true]) {
    const f = frame(1131, { late });
    const bands = [f.y.flux, f.y.topics, f.y.members, f.y.partitions, f.y.tank];
    assert.equal(f.y.turns, null);
    assert.equal(bands[0].y, 32);
    for (let i = 1; i < bands.length; i++) assert.ok(Math.abs(bands[i].y - (bands[i - 1].y + bands[i - 1].h + 11)) < 1e-6, `band ${i}`);
    assert.equal(f.y.tank.y + f.y.tank.h, 579 - 28);
    assert.ok(f.y.tank.h >= f.layout.tank - 1e-6);
  }
});

test('the rebalances have their band between the members and the partitions', () => {
  const m = model();
  const f = dayFrame({ model: m, events: [{ type: 'group_rebalanced', ts_hi: (AT - 60) * 1000, details: {} } as never], w: 1131, h: 579, past: false, offsetMin: 0 });
  assert.equal(f.y.turns!.y, f.y.members.y + f.y.members.h + 11);
  assert.equal(f.y.partitions.y, f.y.turns!.y + f.y.turns!.h + 11);
});

/** A date long past: no position is kept, the readings by topic are. */
function gone() {
  const members = range(3).map((i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.${i}.1` }));
  const readings = [{ topic: 'a', rate: 100, lag: 900, behind: { lo: 60_000, age: 7_800_000 } }, { topic: 'b', rate: 20, lag: 100, behind: { lo: 0, age: 0 } }];
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members }, positions: null, positions_total: 0, readings, brokers: [], roles: {} } as unknown as GroupDetail;
  return groupModel({ detail, grids: {}, at: AT * 1000, total: [{ t: AT - 3600, v: 5000 }], period: { from: (AT - 6 * 3600) * 1000, to: AT * 1000, cols: 72 } });
}

test('without any position: the readings give the figures, over the period that was read', () => {
  const m = gone();
  assert.deepEqual([m.total.lag, m.total.read, m.total.behind], [1000, 120, 7800]);
  assert.deepEqual(m.win, { from: AT - 6 * 3600, step: 300, cols: 72 });
});

test('without any position at a past date: only what is not read has a band', () => {
  const f = dayFrame({ model: gone(), events: [], w: 1131, h: 579, past: AT, offsetMin: 0 });
  assert.equal(f.gone, true);
  assert.deepEqual([f.y.flux.h, f.y.topics.h, f.y.members.h, f.y.partitions.h], [0, 0, 0, 0]);
  assert.equal(f.y.tank.y + f.y.tank.h, 579 - 28);
  assert.ok(f.y.tank.h > 400);
  assert.equal(frame(1131, {}, true).gone, false);
});

test('a manual group: a band of 46 px stands for the reader nobody declared, in a crowd too', () => {
  for (const n of [6, 2000]) {
    const members = [] as never[];
    const positions = range(n).map((p) => ({ topic: 't', partition: p, lag: 100, rate: 4, produced: 5, behind: 600_000 }));
    const detail = { at: AT * 1000, summary: { name: 'g', coordination: 'manual', active: 'active' }, group: { name: 'g', state: 'Empty', members }, positions, positions_total: n, topics: [{ topic: 't', partitions: n, lag: 0 }], brokers: [], roles: {} } as unknown as GroupDetail;
    const cells = range(96).map(() => 10);
    const grid = { from: AT - 86400, step: 900, hours: 96, rows: range(n).map((p) => ({ partition: p, cells, produced: cells, read: cells })) };
    const m = groupModel({ detail, grids: { t: grid } as never, at: AT * 1000 });
    const f = dayFrame({ model: m, events: [], w: 1131, h: 579, past: false, offsetMin: 0 });
    assert.equal(!!f.crowd, n > 6, `${n}`);
    assert.equal(f.y.members.h, 46, `${n}`);
  }
});
