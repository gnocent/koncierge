// Unit tests of the layout of the form saturation: `npm run test:unit`. The clock is fixed.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { foldSteady, fullDelayParts, growthPerDay, labelWidth, layoutSaturation, MAXI_MIN_W, saturationMode, trajectory, unlistedCalm, type SaturationSize, type ToneFn } from '../src/lib/dashboardSaturation.ts';

const NOW = Date.UTC(2026, 11, 20, 12, 0, 0);
const DAY = 86_400_000;
// The tone of lib/saturation.ts, written again here: severe under 2 days, warn under the limit.
const tone: ToneFn = (d, limit) => (d < 2 ? 'severe' : d < limit ? 'warn' : null);
const sat = { state: 'on' as const, days: 7, followed: 8, calm: 2 };
const disk = (name: string, days: number, extra = {}) => ({ name, share: 0.9, days_left: days, full_at: NOW + days * DAY, status: 'full_in' as const, ...extra });
const six = [1.5, 3.5, 4, 5, 6, 8].map((d, i) => disk(String(i + 1), d));
const size = (w: number, h: number, cols: number, rows: number): SaturationSize => ({ w, h, cols, rows });
const run = (objects: ReturnType<typeof disk>[], sz: SaturationSize, object: 'broker' | 'host' | 'rack' = 'broker', s = sat) => layoutSaturation({ objects, saturation: s, object, size: sz, now: NOW, tone });

test('the calm objects listed by the descriptors are not counted again at the foot', () => {
  const objects = [{ name: '1', status: 'stable' as const }, { name: '2', status: 'stable' as const }];
  assert.equal(unlistedCalm({ ...sat, calm: 2, limit: 'fd' }, objects), 0);
  assert.equal(unlistedCalm({ ...sat, calm: 2, limit: 'disk' }, objects), 2);
});

test('the mode by size in cells', () => {
  assert.equal(saturationMode(3, 2), 'mini');
  assert.equal(saturationMode(6, 3), 'default');
  assert.equal(saturationMode(12, 4), 'maxi');
  assert.equal(saturationMode(12, 3), 'default');
});

test('default 6x3: the order of the server is kept, with tones by fillTone', () => {
  const l = run(six, size(670, 309, 6, 3));
  assert.deepEqual(l.rows.map((r) => r.title), ['1', '2', '3', '4', '5', '6']);
  assert.deepEqual(l.rows.map((r) => r.tone), ['severe', 'warn', 'warn', 'warn', 'warn', null]);
  assert.equal(l.hidden, 0);
  assert.equal(l.footer, true);
});

test('default: rows that fit then "+ N"', () => {
  const l = run(six, size(670, 170, 6, 3));
  assert.equal(l.rows.length, 3); // (170 - 24) / 44
  assert.equal(l.hidden, 3);
  assert.ok(l.footer);
  assert.equal(l.footerY, 146);
});

test('mini 3x2: the first row and the count of the others', () => {
  const l = run(six, size(330, 120, 3, 2));
  assert.equal(l.mode, 'mini');
  assert.equal(l.rows.length, 1);
  assert.equal(l.hidden, 5);
  assert.equal(l.rows[0].title, '1');
});

test('the three objects: broker, machine (mount point then machine), rack (the broker that carries it)', () => {
  const b = run([disk('3', 4)], size(670, 309, 6, 3), 'broker').rows[0];
  assert.equal(b.title, '3');
  assert.equal(b.host, undefined);
  const m = run([disk('kafka-h1', 4, { item: '/data' })], size(670, 309, 6, 3), 'host').rows[0];
  assert.equal(m.title, '/data');
  assert.equal(m.host, 'kafka-h1');
  const r = run([disk('rack-a', 4, { of: '7' })], size(670, 309, 6, 3), 'rack').rows[0];
  assert.equal(r.title, 'rack-a');
  assert.equal(r.broker, '7');
});

test('under a day: in hours; else a tenth under 10 days, whole after', () => {
  assert.deepEqual(fullDelayParts(0.5), { unit: 'hours', amount: 12 });
  assert.deepEqual(fullDelayParts(0.01), { unit: 'hours', amount: 1 });
  assert.deepEqual(fullDelayParts(3.46), { unit: 'days', amount: 3.5 });
  assert.deepEqual(fullDelayParts(12.4), { unit: 'days', amount: 12 });
  const r = run([disk('1', 0.5)], size(670, 309, 6, 3)).rows[0];
  assert.equal(r.unit, 'hours');
  assert.equal(r.tone, 'severe');
});

test('without history: no delay, no date, no tone', () => {
  const r = run([{ name: '9', share: 0.4, status: 'insufficient_history' as const } as ReturnType<typeof disk>], size(670, 309, 6, 3)).rows[0];
  assert.equal(r.insufficient, true);
  assert.equal(r.amount, null);
  assert.equal(r.fullAt, null);
  assert.equal(r.tone, null);
});

test('the three states', () => {
  assert.equal(run(six, size(670, 309, 6, 3), 'broker', { ...sat, state: 'off' }).state, 'off');
  assert.equal(run([], size(670, 309, 6, 3), 'broker', { ...sat, followed: 4 }).state, 'empty');
  assert.equal(run([], size(670, 309, 6, 3), 'broker', { ...sat, followed: 0 }).state, 'none');
  assert.equal(run(six, size(670, 309, 6, 3)).state, 'ok');
});

test('maxi: brokers have rows and trajectories, machines and racks two columns', () => {
  const b = run(six, size(1360, 424, 12, 4));
  assert.equal(b.mode, 'maxi');
  assert.equal(b.trajectories.length, b.rows.length);
  assert.ok(b.trajectories[0].box.x >= b.places[0].w);
  const m = run(six.map((o) => ({ ...o, item: '/data' })), size(1360, 424, 12, 4), 'host');
  assert.equal(m.columns, 2);
  assert.equal(m.trajectories.length, 0);
  assert.ok(m.places.some((p) => p.x > 0));
  assert.equal(m.rows.length, 6);
});

test('trajectory: the line reaches the wall inside the box when the date is near', () => {
  const box = { x: 100, y: 0, w: 280, h: 36 };
  const tr = trajectory([{ t: (NOW - 6 * DAY) / 1000, v: 0.5 }, { t: NOW / 1000, v: 0.9 }], 0.9, NOW + 3 * DAY, NOW, box);
  assert.ok(tr.projection && !tr.projection.exits);
  assert.equal(tr.projection.y2, 0);
  assert.ok(Math.abs(tr.projection.x1 - 240) < 1e-6);
  assert.ok(Math.abs(tr.projection.x2 - (100 + (10 / 14) * 280)) < 1e-6);
  assert.ok(tr.measured.startsWith('M'));
});

test('trajectory: a date beyond the right edge goes out by the arrow, below the wall', () => {
  const box = { x: 0, y: 0, w: 140, h: 40 };
  const tr = trajectory([{ t: NOW / 1000, v: 0.5 }], 0.5, NOW + 28 * DAY, NOW, box);
  assert.ok(tr.projection?.exits);
  assert.equal(tr.projection.x2, 140);
  assert.ok(Math.abs(tr.projection.y2 - 40 * (1 - 0.625)) < 1e-6);
});

test('trajectory: a gap in the measures starts a new segment, no projection without date', () => {
  const t = (d: number) => (NOW - d * DAY) / 1000;
  const tr = trajectory([{ t: t(6), v: 0.1 }, { t: t(5.9), v: 0.1 }, { t: t(5.8), v: 0.1 }, { t: t(1), v: 0.2 }, { t: t(0.9), v: 0.2 }], 0.2, null, NOW, { x: 0, y: 0, w: 100, h: 10 });
  assert.equal((tr.measured.match(/M/g) ?? []).length, 2);
  assert.equal(tr.projection, undefined);
});

test('a width and a height of 0 give no negative size', () => {
  for (const [w, h] of [[0, 0], [0, 300], [300, 0], [-5, -5]]) {
    for (const sz of [size(w, h, 6, 3), size(w, h, 3, 2), size(w, h, 12, 4)]) {
      for (const object of ['broker', 'host', 'rack'] as const) {
        const l = run(six, sz, object);
        for (const p of l.places) for (const v of [p.w, p.h, p.trackW, p.fillW]) assert.ok(v >= 0);
        for (const tr of l.trajectories) assert.ok(tr.box.w >= 0 && tr.box.h >= 0);
        assert.ok(l.rows.length + l.hidden === six.length);
      }
    }
  }
});

test('a row keeps the name of its object for the link, and its days left for the bubble', () => {
  const m = run([disk('kafka-h1', 4, { item: '/data' })], size(670, 309, 6, 3), 'host').rows[0];
  assert.equal(m.name, 'kafka-h1');
  assert.equal(m.daysLeft, 4);
  assert.equal(m.fullAt, NOW + 4 * DAY);
  const n = run([{ name: '9', share: 0.4, status: 'insufficient_history' as const } as ReturnType<typeof disk>], size(670, 309, 6, 3)).rows[0];
  assert.equal(n.name, '9');
  assert.equal(n.daysLeft, null);
});

test('the real sizes pick the mode: a mini block draws one row, a maxi one draws trajectories', () => {
  assert.equal(run(six, size(330, 120, 3, 2)).trajectories.length, 0);
  assert.equal(run(six, size(1360, 424, 12, 4)).trajectories.length, 6);
});

test('a share the server does not give stays null: no filled tank, no percentage', () => {
  const l = run([disk('4', 3, { share: undefined })], size(670, 309, 6, 3));
  assert.equal(l.rows[0].share, null);
  assert.equal(l.places[0].fillW, 0);
  const m = run([disk('4', 3, { share: undefined })], size(330, 194, 3, 2));
  assert.equal(m.mini?.fillH, 0);
  const tr = trajectory(undefined, null, NOW + 3 * DAY, NOW, { x: 0, y: 0, w: 100, h: 10 });
  assert.equal(tr.projection, undefined);
});

test('maxi of brokers: one common chart with the scale, the three days and a curve per row', () => {
  const b = run(six, size(1360, 424, 12, 4));
  const c = b.chart;
  assert.ok(c);
  assert.deepEqual(c.ticks.map((t) => t.v), [0, 0.25, 0.5, 0.75, 1]);
  assert.equal(c.ticks[4].y, c.box.y);
  assert.equal(c.ticks[0].y, c.box.y + c.box.h);
  assert.deepEqual(c.days.map((d) => d.kind), ['past', 'now', 'future']);
  assert.ok(Math.abs(c.nowX - (c.box.x + c.box.w / 2)) < 1e-6);
  assert.equal(c.curves.length, b.rows.length);
  assert.ok(c.curves.every((k) => k.tr.box === c.box || (k.tr.box.x === c.box.x && k.tr.box.w === c.box.w)));
  assert.notEqual(c.curves[0].labelY, c.curves[1].labelY);
  assert.ok(c.box.x >= b.places[0].w);
  assert.ok(c.box.x + c.box.w <= 1360);
  assert.equal(run(six, size(670, 309, 6, 3)).chart, null);
});

test('rows spread over the height, each at most 64 high and 44 at least', () => {
  const few = run(six.slice(0, 2), size(670, 309, 6, 3), 'rack');
  assert.equal(few.places[0].h, 64);
  assert.equal(few.places[1].y, 64);
  const many = run(six, size(670, 309, 6, 3));
  assert.ok(many.places.every((p) => p.h >= 44 && p.h <= 64));
  assert.equal(many.places[5].y + many.places[5].h <= many.footerY, true);
  const tight = run(six, size(670, 170, 6, 3));
  assert.equal(tight.places[0].h, 48); // (170 - 24) / 3 rows
  assert.ok(few.places[0].tankH > many.places[0].tankH);
});

test('the name column of machines and racks widens with the block, a broker keeps its own', () => {
  assert.equal(labelWidth('broker', 1000), 118);
  assert.ok(labelWidth('host', 670) > labelWidth('host', 330));
  assert.equal(labelWidth('rack', 5000), 172);
  assert.equal(labelWidth('host', 100), 118);
});

test('mini: the nearest disk on a vertical tank, its rate from the points, the others counted', () => {
  const pts = [{ t: (NOW - 4 * DAY) / 1000, v: 0.8 }, { t: NOW / 1000, v: 0.9 }];
  const l = run([disk('1', 3.5, { share: 0.91, points: pts }), ...six.slice(1)], size(325, 194, 3, 2));
  assert.equal(l.mode, 'mini');
  assert.ok(l.mini);
  assert.equal(l.hidden, 5);
  assert.ok(Math.abs((l.rows[0].rate ?? 0) - 0.025) < 1e-9);
  assert.ok(l.mini.fillH > 0 && l.mini.fillH < l.mini.tank.h);
  assert.ok(l.mini.showDate && l.mini.showRate);
  assert.equal(run(six, size(325, 100, 3, 2)).mini?.showRate, false);
});

test('growth per day: needs two points a day apart and a disk that grows', () => {
  const t = (d: number) => (NOW - d * DAY) / 1000;
  assert.equal(growthPerDay(undefined), null);
  assert.equal(growthPerDay([{ t: t(0.5), v: 0.5 }, { t: t(0), v: 0.6 }]), null);
  assert.equal(growthPerDay([{ t: t(2), v: 0.6 }, { t: t(0), v: 0.5 }]), null);
  assert.ok(Math.abs((growthPerDay([{ t: t(2), v: 0.5 }, { t: t(0), v: 0.6 }]) ?? 0) - 0.05) < 1e-9);
});

test('a maxi too narrow for its list and its chart is drawn as the default, without chart', () => {
  assert.equal(saturationMode(12, 4, 1414), 'maxi');
  assert.equal(saturationMode(12, 4, MAXI_MIN_W), 'maxi');
  assert.equal(saturationMode(12, 4, 700), 'default');
  assert.equal(saturationMode(12, 4, 370), 'default');
  assert.equal(saturationMode(3, 2, 370), 'mini');
  const wide = run(six, size(1414, 424, 12, 4));
  assert.equal(wide.mode, 'maxi');
  assert.ok(wide.chart);
  for (const w of [370, 700]) {
    const l = run(six, size(w, 424, 12, 4));
    assert.equal(l.mode, 'default');
    assert.equal(l.chart, null);
    assert.equal(l.columns, 1);
    assert.ok(l.places.every((p) => p.w === w && p.trackW >= 40), `a tank is drawn at ${w}`);
  }
});

test('the names of the curves stay below the top of the chart, whatever the levels in use', () => {
  const c = run(six, size(1414, 424, 12, 4)).chart;
  assert.ok(c);
  assert.ok(c.curves.every((k) => k.labelY - 13 >= 0));
  assert.ok(c.curves.every((k) => k.labelX >= c.box.x && k.labelX <= c.box.x + c.box.w));
  const one = run(six.slice(0, 1), size(1414, 424, 12, 4)).chart;
  assert.ok(one && one.box.y < c.box.y);
  assert.ok(one.curves.every((k) => k.labelY - 13 >= 0));
});

test('the pace written beside the date full is the one that gave the date', async () => {
  const { fullPace } = await import('../src/lib/diskFull.ts');
  assert.equal(fullPace({ full_basis: 'day', taken_day: 0.4, per_day: 0.1 }), 0.4);
  assert.equal(fullPace({ full_basis: 'week', taken_day: 0.4, per_day: 0.1 }), 0.1);
  assert.equal(fullPace({ full_basis: 'day', per_day: 0.1 }), 0.1);
});

const calmOne = (name: string, share = 0.3) => ({ name, share, status: 'stable' as const });
const foldIn = (ranked: ReturnType<typeof disk>[], steady: ReturnType<typeof calmOne>[], sz: SaturationSize) =>
  foldSteady(ranked, steady, (objects) => layoutSaturation({ objects, saturation: { ...sat, followed: 12, calm: Math.max(0, steady.length - (objects.length - ranked.length)) }, object: 'broker', size: sz, now: NOW, tone }));

test('the calm objects the server names are drawn when there is room: three lines, no sentence', () => {
  const steady = [calmOne('7'), calmOne('8'), calmOne('9')];
  const all = foldIn([], steady, size(670, 309, 6, 3));
  assert.equal(all?.length, 3);
  const l = run(all as ReturnType<typeof disk>[], size(670, 309, 6, 3), 'broker', { ...sat, calm: 0 });
  assert.equal(l.state, 'ok');
  assert.equal(l.rows.length, 3);
  assert.equal(l.hidden, 0);
});

test('as many calm objects as there is room for are drawn, the others are counted at the foot', () => {
  const ten = Array.from({ length: 10 }, (_, i) => calmOne(String(i + 1)));
  const some = foldIn([], ten, size(670, 170, 6, 3));
  assert.deepEqual(some?.map((o) => o.name), ['1', '2', '3']);
  const l = run(some as ReturnType<typeof disk>[], size(670, 170, 6, 3), 'broker', { ...sat, calm: 7 });
  assert.deepEqual([l.rows.length, l.hidden, l.footer, l.calm], [3, 0, true, 7]);
  assert.deepEqual(foldIn(six.slice(0, 2), ten, size(670, 170, 6, 3))?.map((o) => o.name), ['1', '2', '1']);
});

test('the calm objects stay in a sentence when the others take the room, or in the smallest block', () => {
  assert.equal(foldIn(six, [calmOne('7')], size(670, 170, 6, 3)), null);
  assert.equal(foldIn([], [calmOne('7')], size(330, 120, 3, 2)), null);
  assert.equal(foldIn([], [], size(670, 309, 6, 3)), null);
});

test('the ones that fill come first, then the calm ones', () => {
  const all = foldIn(six.slice(0, 2), [calmOne('7')], size(670, 309, 6, 3));
  assert.deepEqual(all?.map((o) => o.name), ['1', '2', '7']);
});

test('the foot does not count the calm ones that are drawn', () => {
  assert.equal(unlistedCalm({ ...sat, calm: 5 }, [], 3), 2);
  assert.equal(unlistedCalm({ ...sat, calm: 2 }, [], 3), 0);
});

test('maxi of brokers with nothing that fills: no chart, the list over the whole width in two columns', () => {
  const calm = ['1', '2', '3', '4', '5', '6'].map((n) => ({ name: n, share: 0.4, status: 'stable' as const }));
  const maxi = (objects: ReturnType<typeof disk>[] | typeof calm) => layoutSaturation({ objects, saturation: { ...sat, followed: objects.length, calm: 0 }, object: 'broker', size: size(1360, 424, 12, 4), now: NOW, tone });
  const l = maxi(calm);
  assert.equal(l.chart, null);
  assert.equal(l.trajectories.length, 0);
  assert.equal(l.columns, 2);
  assert.ok(l.places.some((p) => p.x > 0));
  // one disk that fills brings the chart back
  const one = maxi([...calm.slice(1), disk('1', 4)]);
  assert.ok(one.chart);
  assert.equal(one.columns, 1);
  // a disk that fills but stands beyond what the list holds (9 rows of 44 in 424) brings none
  const many = Array.from({ length: 12 }, (_, i) => ({ name: String(i + 1), share: 0.4, status: 'stable' as const }));
  const far = maxi([...many, disk('13', 4)]);
  assert.equal(far.chart, null);
  assert.equal(far.columns, 2);
});

test('the foot of the smallest block says the rows left out, not the calm ones it does not count', () => {
  const calmOnly = run([disk('1', 3)], size(330, 120, 3, 2), 'broker', { ...sat, followed: 4, calm: 3 });
  assert.equal(calmOnly.mode, 'mini');
  assert.equal(calmOnly.footer, false);
  assert.equal(run(six, size(330, 120, 3, 2)).footer, true);
});
