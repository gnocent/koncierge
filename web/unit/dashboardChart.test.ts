// Unit tests of the conversion of the data of a dashboard block into a chart: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { blockChart, chartUnit } from '../src/lib/dashboardChart.ts';
import { atLeast } from '../src/lib/dashboardPartial.ts';
import type { Tr } from '../src/lib/dashboardDescribe.ts';
import { fr } from '../src/lib/i18n/dashboard.ts';
import type { DashboardBlockData } from '../src/lib/api/dashboard.ts';

const TR: Tr = { t: (k, v = {}) => ((fr as Record<string, string>)[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n])) };
const data = (x: Partial<DashboardBlockData>): DashboardBlockData => ({ form: 'line', unit: 'messages', at: 1000, state: 'ok', more: 0, objects: [], ...x });

test('line: one series per object, unit kept', () => {
  const c = blockChart(data({ objects: [
    { name: 'a', points: [{ t: 1, v: 2 }, { t: 2, v: 3 }] },
    { name: 'b', points: [{ t: 1, v: 5 }, { t: 2, v: 1 }] },
  ] }), TR);
  assert.equal(c.type, 'line');
  assert.equal(c.unit, 'messages');
  assert.deepEqual(c.series?.map((s) => s.label), ['a', 'b']);
  assert.equal(c.series?.[1].points?.length, 2);
  assert.equal(c.moreText, '');
});

test('bars: the current value of each object', () => {
  const c = blockChart(data({ form: 'bars', unit: 'bytes', objects: [{ name: 'x', value: 10 }, { name: 'y', value: 4 }] }));
  assert.equal(c.type, 'bars');
  assert.deepEqual(c.items, [{ label: 'x', value: 10, share: 10 / 14 }, { label: 'y', value: 4, share: 4 / 14 }]);
});

test('more: the objects set aside are counted; the bars word them themselves, the curves in moreText', () => {
  const b = blockChart(data({ form: 'bars', more: 3, objects: [{ name: 'x', value: 1 }] }), TR);
  assert.equal(b.moreText, '');
  assert.equal(b.total, 4);
  const l = blockChart(data({ more: 3, objects: [{ name: 'x', points: [] }] }), TR);
  assert.equal(l.moreText, '+ 3 autres');
});

test('a title that carries the shared prefix shortens the labels, the whole name is kept; without a title they stay whole', () => {
  const objects = [{ name: 'orders.created.v1', value: 3 }, { name: 'orders.paid.v1', value: 2 }];
  const b = blockChart(data({ form: 'bars', objects }), TR, 'Débit des topics orders');
  assert.deepEqual(b.items?.map((i) => [i.label, i.full]), [['created.v1', 'orders.created.v1'], ['paid.v1', 'orders.paid.v1']]);
  const plain = blockChart(data({ form: 'bars', objects }), TR);
  assert.deepEqual(plain.items?.map((i) => [i.label, i.full]), [['orders.created.v1', undefined], ['orders.paid.v1', undefined]]);
  const l = blockChart(data({ objects: objects.map((o) => ({ name: o.name, points: [{ t: 1, v: 1 }, { t: 2, v: 2 }] })) }), TR, 'Débit des topics orders');
  assert.deepEqual(l.series?.map((s) => [s.label, s.full, s.object]), [['created.v1', 'orders.created.v1', 'orders.created.v1'], ['paid.v1', 'orders.paid.v1', 'orders.paid.v1']]);
});

test('a gone object is marked, and has no bar', () => {
  const l = blockChart(data({ objects: [{ name: 'a', gone: true, last_at: 5, points: [{ t: 1, v: 2 }, { t: 5, v: 1 }] }] }));
  assert.equal(l.series?.[0].gone, true);
  const b = blockChart(data({ form: 'bars', objects: [{ name: 'a', gone: true, last_at: 5 }, { name: 'b', value: 2 }] }));
  assert.deepEqual(b.items?.map((i) => i.label), ['b']);
});

test('an empty series is missing, one point is single', () => {
  const c = blockChart(data({ objects: [{ name: 'a', points: [] }, { name: 'b', points: [{ t: 1, v: 1 }] }, { name: 'c' }] }));
  assert.deepEqual(c.series?.map((s) => s.state), ['missing', 'single', 'missing']);
});

test('the points of a block, in seconds, become the milliseconds of a chart', () => {
  const c = blockChart(data({ objects: [{ name: 'a', points: [{ t: 1_700_000_000, v: 2 }, { t: 1_700_000_300, v: 3 }] }] }));
  assert.deepEqual(c.series?.[0].points, [{ t: 1_700_000_000_000, v: 2 }, { t: 1_700_000_300_000, v: 3 }]);
});

test('chartUnit: the units of the server catalogue become those of chart.ts', () => {
  assert.equal(chartUnit('bytes per second (estimated)'), 'bytes/s');
  assert.equal(chartUnit('bytes (all replicas)'), 'bytes');
  assert.equal(chartUnit('messages per second (committed)'), 'messages/s');
  assert.equal(chartUnit('seconds'), 'seconds');
  assert.equal(chartUnit('partitions led'), 'partitions led');
  assert.equal(chartUnit('percent'), 'percent');
  assert.equal(chartUnit('percent of the disk'), 'percent');
  assert.equal(chartUnit('milliseconds'), 'ms');
  assert.equal(chartUnit('commits per second'), 'rate');
  assert.equal(chartUnit('requests per second'), 'rate');
  assert.equal(chartUnit('changes per second'), 'rate');
  assert.equal(chartUnit('messages'), 'messages');
  assert.equal(chartUnit('requests queued'), 'requests queued');
  assert.equal(chartUnit('groups'), 'groups');
});

test('blockChart passes the band of the usual', () => {
  const usual = { lo: [1, null], hi: [3, null] };
  assert.deepEqual(blockChart(data({ usual, objects: [{ name: 'a', points: [{ t: 1, v: 2 }] }] }), TR).usual, usual);
  assert.equal(blockChart(data({ objects: [] }), TR).usual, undefined);
});

test('line: the unit is converted and `to` is the instant of the reading', () => {
  const c = blockChart(data({ unit: 'bytes per second', at: 5000, objects: [{ name: 'a', points: [{ t: 1, v: 2 }] }] }), TR);
  assert.equal(c.unit, 'bytes/s');
  assert.equal(c.to, 5000);
  assert.equal(blockChart(data({ at: 0 }), TR).to, undefined);
});

test('bars: the points of each object in milliseconds, and its share of the sum when every bar is shown', () => {
  const c = blockChart(data({ form: 'bars', unit: 'bytes', objects: [{ name: 'x', value: 30, points: [{ t: 1, v: 1 }, { t: 2, v: 30 }] }, { name: 'y', value: 10 }] }));
  assert.deepEqual(c.items?.[0].points, [{ t: 1000, v: 1 }, { t: 2000, v: 30 }]);
  assert.equal(c.items?.[1].points, undefined);
  assert.equal(c.items?.[0].share, 0.75);
  assert.equal(c.items?.reduce((a, i) => a + (i.share ?? 0), 0), 1);
});

test('bars: no share when objects are set aside, for a percentage, a null sum or a negative value', () => {
  const objs = [{ name: 'x', value: 3 }, { name: 'y', value: 1 }];
  assert.equal(blockChart(data({ form: 'bars', more: 2, objects: objs })).items?.[0].share, undefined);
  assert.equal(blockChart(data({ form: 'bars', unit: 'percent', objects: objs })).items?.[0].share, undefined);
  assert.equal(blockChart(data({ form: 'bars', objects: [{ name: 'x', value: 0 }, { name: 'y', value: 0 }] })).items?.[0].share, undefined);
  assert.equal(blockChart(data({ form: 'bars', objects: [{ name: 'x', value: 5 }, { name: 'y', value: -1 }] })).items?.[0].share, undefined);
});

test('usual: the band is carried with its hours in milliseconds; without usual the chart has no band', () => {
  const objects = [{ name: 'a', points: [{ t: 1, v: 2 }, { t: 2, v: 3 }] }];
  const plain = blockChart(data({ objects }), TR);
  assert.equal('band' in plain, false);
  assert.equal('usual' in plain, false);
  const usual = { lo: [1, null], hi: [3, null], out: [0, 1] as (-1 | 0 | 1)[], worst: { t: 7200, value: 9, bound: 3 } };
  const c = blockChart(data({ usual, objects }), TR);
  assert.deepEqual(c.band, { ...usual, worst: { t: 7_200_000, value: 9, bound: 3 } });
  const none = blockChart(data({ usual_missing: true, objects }), TR);
  assert.equal(none.band?.missing, true);
  assert.equal(none.band?.worst, null);
});

test('a group|topic pair reads "topic · group" in the label, the raw name stays for the links', () => {
  const b = blockChart(data({ form: 'bars', unit: 'seconds', objects: [{ name: 'g1|t1', value: 3 }] }), undefined, undefined, true);
  assert.equal(b.type === 'bars' && b.items[0].label, 't1 · g1');
  const whole = blockChart(data({ form: 'bars', unit: 'seconds', objects: [{ name: 'g1|t1', value: 3 }] }));
  assert.equal(whole.type === 'bars' && whole.items[0].label, 'g1|t1');
});

test('a folded value that misses members is said as a floor', () => {
  const value_partial = { measured: 2, of: 3, stopped: 0 };
  assert.equal(atLeast({ value_partial }, '12'), '≥ 12');
  assert.equal(atLeast({}, '12'), '12');
  const data = { at: 0, unit: 'bytes', more: 0, state: 'ok', objects: [{ name: 'r1', value: 5, value_partial }, { name: 'r2', value: 5 }] };
  const chart = blockChart({ ...data, form: 'bars' } as never);
  assert.deepEqual(chart.items?.map((i) => i.partial), [value_partial, undefined]);
  assert.ok(chart.items?.every((i) => i.share === undefined));
});

test('the mean size of an object goes to its series, for the bytes beside the rate in the bubble', () => {
  const c = blockChart(data({ unit: 'messages per second', objects: [{ name: 'orders', mean_size: 1200, points: [{ t: 1, v: 5 }, { t: 2, v: 6 }] }, { name: 'logs', points: [{ t: 1, v: 5 }, { t: 2, v: 6 }] }] }), TR);
  assert.equal(c.series?.[0].mean, 1200);
  assert.equal(c.series?.[1].mean, undefined);
});
