// Unit tests of the choices of the block menu: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { blockOf, savedBlockOf, choicesOf, formChoices, groupForms, measureGroups, midCut, newId, placeLine, selectionLine, sizeLadder, startChoices, stepSize, withForm, withObject, measuresWithout, withQuadrantAxes, axesOf, chosenAxes, toggleAxis, withParallelAxes, withCatalogue } from '../src/lib/dashboardDraft.ts';
import type { DashboardBlock, DashboardCatalogue, DashboardDraft, DashboardView, DraftVerdict } from '../src/lib/api/dashboard.ts';

const FORMS = ['indicator', 'line', 'bars', 'heat', 'multiples', 'treemap', 'topology', 'saturation', 'flow', 'thread', 'events', 'cluster_state', 'partitions', 'matrix', 'calendar', 'quadrant', 'ranking', 'beforeafter', 'waterfall', 'deviation', 'balance', 'horizon', 'cumulative', 'candles', 'ridges', 'parallel', 'marimekko'];
const QUADRANT = { measure_y: 'broker_out', measure_size: 'broker_disk' };
const PARALLEL = { measures: ['broker_out', 'broker_disk'] };
const block = (x: Partial<DashboardBlock>): DashboardBlock => ({
  id: 'b0123456789', form: 'line', title: 'T', w: 6, h: 4, clusters: ['prod'], object: 'broker',
  selection: { mode: 'all' }, measure: 'broker_in', reduce: 'each', window: '24h', ...x,
});

test('round trip on a block of each form', () => {
  for (const form of FORMS) {
    const b = block({ form, ...(form === 'multiples' ? { scale: 'own' as const } : {}), ...(form === 'line' ? { usual: true } : {}), ...(form === 'quadrant' ? QUADRANT : {}), ...(form === 'parallel' ? PARALLEL : {}) });
    assert.deepEqual(blockOf(choicesOf(b)), b, form);
  }
});

test('a new block has no size, a touched one keeps it', () => {
  const c = startChoices('prod', cat);
  assert.equal(blockOf(c).w, 0);
  assert.equal(blockOf(c).h, 0);
  assert.equal(blockOf({ ...c, w: 4, h: 3, sized: true }).w, 4);
});

test('start: first object with some, all when small, top 5 otherwise', () => {
  const c = startChoices('prod', cat);
  assert.equal(c.object, 'broker');
  assert.deepEqual(c.selection, { mode: 'all' });
  assert.equal(c.window, '24h');
  const big = withObject(c, 'topic', cat);
  assert.deepEqual(big.selection, { mode: 'top', n: 5, by: 'topic_size' });
  assert.equal(big.measure, 'topic_size');
});

test('changing the object resets selection and measure and drops usual', () => {
  const c = { ...startChoices('prod', cat), usual: true, selection: { mode: 'names' as const, names: ['1'] } };
  const o = withObject(c, 'topic', cat);
  assert.equal(o.object, 'topic');
  assert.equal(o.usual, undefined);
  assert.equal(o.selection.mode, 'top');
});

test('changing the form keeps the reduction when admitted, else takes the first', () => {
  const c = { ...startChoices('prod', cat), reduce: 'each' as const, usual: true };
  const v: DraftVerdict = { form: 'indicator', ok: true, reduces: ['sum'] };
  const f = withForm(c, 'indicator', v);
  assert.equal(f.reduce, 'sum');
  assert.equal(f.usual, undefined);
  assert.equal(withForm({ ...c, reduce: 'sum' }, 'bars', { form: 'bars', ok: true, reduces: ['each', 'sum'] }).reduce, 'sum');
  assert.equal(withForm({ ...c, scale: 'own' }, 'bars').scale, undefined);
  assert.equal(withForm({ ...c, scale: 'own' }, 'multiples').scale, 'own');
});

test('newId has the form of an identifier', () => {
  assert.match(newId(), /^b[0-9a-f]{10}$/);
});

const cat: DashboardCatalogue = {
  objects: [{ name: 'cluster', count: 0 }, { name: 'broker', count: 3, names: ['1', '2', '3'] }, { name: 'topic', count: 500 }],
  measures: [
    { name: 'topic_size', object: 'topic', unit: 'bytes', family: 'size', series: true, agent: '', available: true, usual: false },
    { name: 'broker_in', object: 'broker', unit: 'bytes', family: 'traffic', series: true, agent: '', available: true, usual: false },
    { name: 'broker_disk', object: 'broker', unit: 'bytes', family: 'storage', series: true, agent: '', available: true, usual: false },
    { name: 'broker_p99', object: 'broker', unit: 'ms', family: 'requests', series: true, agent: 'broker', available: false, usual: false },
    { name: 'broker_cpu', object: 'broker', unit: '%', family: 'process', series: true, agent: 'broker', available: false, usual: false },
    { name: 'broker_out', object: 'broker', unit: 'bytes', family: 'traffic', series: true, agent: '', available: true, usual: false },
  ],
  forms: [
    { name: 'line', group: 'time', min: { w: 4, h: 3 }, default: { w: 6, h: 4 }, max: { w: 12, h: 8 }, min_objects: 1, max_objects: 12, sum: true, objects: ['broker', 'topic'], windows: ['1h', '24h'] },
    { name: 'indicator', group: 'now', min: { w: 2, h: 2 }, default: { w: 3, h: 2 }, max: { w: 6, h: 4 }, min_objects: 1, max_objects: 1, sum: true, objects: ['broker'], windows: ['now'] },
    { name: 'bars', group: 'now', min: { w: 4, h: 3 }, default: { w: 6, h: 4 }, max: { w: 12, h: 8 }, min_objects: 2, max_objects: 20, sum: false, objects: ['topic'], windows: ['now'] },
    { name: 'heat', group: 'time', min: { w: 4, h: 3 }, default: { w: 6, h: 4 }, max: { w: 12, h: 8 }, min_objects: 1, max_objects: 20, sum: false, objects: ['topic'], windows: ['24h'] },
  ],
  windows: ['now', '1h', '24h'], max_window: '24h', reduces: ['each', 'sum', 'max'], selections: ['all', 'top'],
  limits: { blocks: 12, rows: 16, selection: 12 },
};

test('measure groups: families in order, agent measures hidden without an agent', () => {
  const g = measureGroups(cat, 'broker');
  assert.deepEqual(g.groups, [
    { family: 'traffic', measures: [{ name: 'broker_in', agent: false }, { name: 'broker_out', agent: false }] },
    { family: 'storage', measures: [{ name: 'broker_disk', agent: false }] },
  ]);
  assert.equal(g.hidden, 2);
  const withAgent = { ...cat, measures: cat.measures.map((m) => ({ ...m, available: true })) };
  const h = measureGroups(withAgent, 'broker');
  assert.equal(h.hidden, 0);
  assert.deepEqual(h.groups.map((x) => x.family), ['traffic', 'storage', 'requests', 'process']);
  assert.equal(h.groups[2].measures[0].agent, true);
});

test('quadrant axes: the vertical one is never the horizontal one, the size neither', () => {
  const names = (ex: string[]) => measuresWithout(cat, 'broker', ex).flatMap((g) => g.measures.map((m) => m.name));
  assert.deepEqual(names(['broker_in']), ['broker_out', 'broker_disk']);
  const c = { ...startChoices('a', cat), object: 'broker' as const, measure: 'broker_in', form: 'quadrant', measureY: 'broker_in', measureSize: 'broker_out' };
  const q = withQuadrantAxes(c, cat);
  assert.equal(q.measureY, 'broker_out');
  assert.equal(q.measureSize, undefined);
  assert.equal(withQuadrantAxes({ ...c, form: 'line' }, cat).measureY, 'broker_in');
});

test('form choices: every refusal code', () => {
  const v = (form: string, x: Partial<DraftVerdict>): DraftVerdict => ({ form, ok: false, reduces: [], ...x });
  const r = formChoices(cat, [
    { form: 'line', ok: true, reduces: ['each'] },
    v('indicator', { code: 'objects', min: 1, max: 1, n: 3 }),
    v('bars', { code: 'objects', min: 2, max: 20, n: 1 }),
    v('heat', { code: 'window' }),
  ]);
  assert.deepEqual(r.map((x) => x.form), ['line', 'indicator', 'bars', 'heat']);
  assert.equal(r[0].ok, true);
  assert.deepEqual(r[1].why, { key: 'dashboard.menu.why.atMost', params: { max: 1 } });
  assert.deepEqual(r[2].why, { key: 'dashboard.menu.why.atLeast', params: { min: 2 } });
  assert.deepEqual(r[3].why, { key: 'dashboard.menu.why.window', params: { windows: '24h' } });
  // The windows of the measure chosen, when the server says them.
  assert.deepEqual(formChoices(cat, [v('line', { code: 'window', windows: ['1h'] })])[0].why?.params, { windows: '1h' });
  const o = formChoices(cat, [v('bars', { code: 'object' }), v('line', { code: 'agent' }), v('heat', {})]);
  assert.deepEqual(o[2].why, { key: 'dashboard.menu.why.object', params: { objects: 'topic' } });
  assert.equal(o[0].why?.key, 'dashboard.refusal.agent');
  assert.equal(o[3].why?.key, 'dashboard.refusal.other');
});

test('the gallery groups the forms by family: now, time, compare, structure, the catalogue order inside', () => {
  const g = groupForms(formChoices(cat, []));
  assert.deepEqual(g.map((x) => x.group), ['now', 'time']);
  assert.deepEqual(g[0].items.map((c) => c.form), ['indicator', 'bars']);
  assert.deepEqual(g[1].items.map((c) => c.form), ['line', 'heat']);
  assert.equal(formChoices(cat, [])[0].group, 'time');
});

test('size ladder: width by 2 columns, height interpolated, steps stop at the ends', () => {
  const l = sizeLadder({ min: { w: 4, h: 3 }, max: { w: 12, h: 8 } });
  assert.deepEqual(l.map((s) => s.w), [4, 6, 8, 10, 12]);
  assert.deepEqual(l[0], { w: 4, h: 3 });
  assert.deepEqual(l[4], { w: 12, h: 8 });
  assert.deepEqual(stepSize(l, { w: 6, h: 4 }, 1).w, 8);
  assert.deepEqual(stepSize(l, { w: 5, h: 4 }, -1).w, 4);
  assert.deepEqual(stepSize(l, { w: 4, h: 3 }, -1), l[0]);
  assert.deepEqual(stepSize(l, { w: 12, h: 8 }, 1), l[4]);
  assert.equal(sizeLadder({ min: { w: 3, h: 2 }, max: { w: 3, h: 2 } }).length, 1);
});

const view = (): DashboardView => ({
  version: 1, rows: 4, forms: [], layout: [],
  blocks: [block({ id: 'a', title: 'Alpha' }), block({ id: 'b', title: 'Beta', w: 4, h: 3 })],
});

test('place line: new, kept, resized, shortened, refused', () => {
  const v = view();
  const d = (x: Partial<DashboardDraft>): DashboardDraft => ({ verdicts: [], ...x });
  assert.equal(placeLine(d({ block: block({ id: 'n' }) }), v, 'n').key, 'dashboard.menu.place.free');
  assert.equal(placeLine(d({ block: block({ id: 'a' }) }), v, 'a').key, 'dashboard.menu.place.kept');
  assert.deepEqual(placeLine(d({ block: block({ id: 'a', w: 4, h: 3 }) }), v, 'a'), { key: 'dashboard.menu.place.resized', params: { from: '6×4', to: '4×3' } });
  assert.deepEqual(placeLine(d({ shortened: ['a'] }), v, 'n'), { key: 'dashboard.menu.shortened.one', params: { n: 1, titles: 'Alpha' } });
  assert.deepEqual(placeLine(d({ shortened: ['a', 'b'] }), v, 'n'), { key: 'dashboard.menu.shortened.other', params: { n: 2, titles: 'Alpha, Beta' } });
  assert.equal(placeLine(d({ refuse: 'rows', shortened: ['a'] }), v, 'n').key, 'dashboard.menu.place.refuse.rows');
  assert.equal(placeLine(d({ refuse: 'blocks' }), v, 'n').key, 'dashboard.menu.place.refuse.blocks');
});

test('selection line and name cut', () => {
  assert.deepEqual(selectionLine(12, 500, 'topic'), { key: 'dashboard.menu.count', params: { n: 12, total: 500, object: 'dashboard.menu.obj.topic' } });
  assert.equal(selectionLine(0, 500, 'topic').key, 'dashboard.menu.count.none');
  assert.equal(midCut('short'), 'short');
  const long = 'payments.authorized.v1.very-long-topic-name-eu-west';
  const c = midCut(long, 24);
  assert.equal(c.length, 24);
  assert.ok(c.startsWith('payments.aut') && c.endsWith('eu-west') && c.includes('…'));
});

test('a form admitted only without a measure is saved with none, the choices keep it', () => {
  const c = choicesOf(block({ form: 'matrix', object: 'group', measure: 'group_lag' }));
  const v: DraftVerdict = { form: 'matrix', ok: true, reduces: ['each'], bare: true };
  assert.equal(savedBlockOf(c, v).measure, '');
  assert.equal(c.measure, 'group_lag');
  assert.equal(savedBlockOf(c, { ...v, bare: undefined }).measure, 'group_lag');
  assert.equal(savedBlockOf(c).measure, 'group_lag');
});

// Four families of topic measures, topic_growth and an agent that is absent; two measures only for the groups.
const measure = (name: string, object: string, family: string, agent = '') => ({ name, object, unit: '', family, series: true, agent, available: !agent, usual: false });
const axesCat: DashboardCatalogue = {
  ...cat,
  objects: [{ name: 'broker', count: 3 }, { name: 'topic', count: 3 }, { name: 'group', count: 2 }],
  measures: [
    measure('topic_size', 'topic', 'size'),
    measure('topic_growth', 'topic', 'size'),
    measure('topic_rate', 'topic', 'rate'),
    measure('topic_bytes_in', 'topic', 'rate'),
    measure('topic_readers', 'topic', 'reading'),
    measure('topic_readers_lag', 'topic', 'reading'),
    measure('topic_disk', 'topic', 'storage'),
    measure('topic_cpu', 'topic', 'process', 'broker'),
    measure('group_lag', 'group', 'lag'),
    measure('group_read', 'group', 'reading'),
    measure('broker_in', 'broker', 'traffic'),
    measure('broker_disk', 'broker', 'storage'),
  ],
};
const parallel = (x: object = {}) => ({ ...startChoices('a', axesCat), form: 'parallel', object: 'topic' as const, measure: '', ...x });
const FOUR = ['topic_disk', 'topic_rate', 'topic_size', 'topic_readers'];

test('parallel axes: neither topic_growth nor the measure of an absent agent', () => {
  const names = axesOf(axesCat, 'topic').flatMap((g) => g.measures.map((m) => m.name));
  assert.deepEqual(names, ['topic_disk', 'topic_rate', 'topic_bytes_in', 'topic_size', 'topic_readers', 'topic_readers_lag']);
});

test('parallel axes: four by default, one per family, those chosen and still offered kept', () => {
  assert.deepEqual(chosenAxes(withParallelAxes(parallel(), axesCat)), FOUR);
  // A measure kept counts for its family.
  assert.deepEqual(chosenAxes(withParallelAxes(parallel({ measure: 'topic_bytes_in' }), axesCat)), ['topic_bytes_in', 'topic_disk', 'topic_size', 'topic_readers']);
  const three = parallel({ measure: 'topic_size', measures: ['topic_rate', 'topic_readers'] });
  assert.deepEqual(chosenAxes(withParallelAxes(three, axesCat)), ['topic_size', 'topic_rate', 'topic_readers']);
  const other = parallel({ object: 'broker' as const, measure: 'topic_size', measures: ['topic_rate', 'topic_readers'] });
  assert.deepEqual(chosenAxes(withParallelAxes(other, axesCat)), ['broker_in', 'broker_disk']);
  assert.equal(withParallelAxes({ ...parallel(), form: 'line' }, axesCat).measures, undefined);
  // Two families only: the next measures complete the four.
  const two = { ...axesCat, measures: axesCat.measures.filter((m) => m.family === 'rate' || m.family === 'reading') };
  assert.deepEqual(chosenAxes(withParallelAxes(parallel(), two)), ['topic_rate', 'topic_readers', 'topic_bytes_in', 'topic_readers_lag']);
});

test('parallel axes: ticking adds at the end, never under 3 nor over 6, the first unticked leaves its place to the next', () => {
  const c = withParallelAxes(parallel(), axesCat);
  const without = toggleAxis(c, 'topic_disk');
  assert.equal(without.measure, 'topic_rate');
  assert.deepEqual(without.measures, ['topic_size', 'topic_readers']);
  assert.deepEqual(toggleAxis(without, 'topic_rate'), without);
  const six = toggleAxis(toggleAxis(c, 'topic_bytes_in'), 'topic_readers_lag');
  assert.deepEqual(chosenAxes(six), [...FOUR, 'topic_bytes_in', 'topic_readers_lag']);
  assert.deepEqual(toggleAxis(six, 'broker_in'), six);
});

test('changing the object of a quadrant or a parallel: the top 5 by the first measure, even for a few objects', () => {
  const from = withParallelAxes(parallel(), axesCat);
  const g = withObject(from, 'group', axesCat);
  assert.deepEqual(chosenAxes(g), ['group_read', 'group_lag']);
  assert.deepEqual(g.selection, { mode: 'top', n: 5, by: 'group_read' });
  const t = withObject(g, 'topic', axesCat);
  assert.deepEqual(chosenAxes(t), FOUR);
  assert.deepEqual(t.selection, { mode: 'top', n: 5, by: 'topic_disk' });
  const q = withObject({ ...from, form: 'quadrant', measures: undefined, measureY: 'topic_rate' }, 'broker', axesCat);
  assert.equal(q.measureY, undefined);
  assert.deepEqual(q.selection, { mode: 'top', n: 5, by: 'broker_in' });
  assert.deepEqual(withObject({ ...from, form: 'line' }, 'broker', axesCat).selection, { mode: 'all' });
});

// `axesCat` is a cluster with no agent (topic_cpu is not available); this one has it.
const agentCat: DashboardCatalogue = { ...axesCat, measures: axesCat.measures.map((m) => ({ ...m, available: true })) };

test('withCatalogue replaces an agent axis that is absent', () => {
  const c = parallel({ measure: 'topic_size', measures: ['topic_rate', 'topic_cpu', 'topic_readers'], selection: { mode: 'top', n: 5, by: 'topic_cpu' } });
  const out = withCatalogue(c, axesCat);
  const offered = axesOf(axesCat, 'topic').flatMap((g) => g.measures.map((m) => m.name));
  assert.ok(chosenAxes(out).length >= 3);
  assert.deepEqual(chosenAxes(out).filter((a) => !offered.includes(a)), []);
  assert.deepEqual(out.selection, { mode: 'top', n: 5, by: 'topic_size' });
});

test('withCatalogue replaces an absent measure and axes of a quadrant, and changes nothing of choices that are offered', () => {
  const c = { ...startChoices('a', axesCat), object: 'topic' as const, measure: 'topic_cpu', usual: true, selection: { mode: 'top' as const, n: 5, by: 'topic_cpu' } };
  const alone = withCatalogue(c, axesCat);
  assert.equal(alone.measure, 'topic_size');
  assert.deepEqual(alone.selection, { mode: 'top', n: 5, by: 'topic_size' });
  assert.equal(alone.usual, undefined);
  const q = { ...c, form: 'quadrant', measure: 'topic_rate', usual: undefined, measureY: 'topic_cpu', measureSize: 'topic_cpu', selection: { mode: 'all' as const } };
  const out = withCatalogue(q, axesCat);
  assert.equal(out.measure, 'topic_rate');
  assert.equal(out.measureY, 'topic_disk');
  assert.equal(out.measureSize, undefined);
  assert.equal(withCatalogue({ ...q, measureY: 'topic_size' }, axesCat).measureSize, undefined);
  for (const kept of [c, { ...q, usual: true, measureSize: 'topic_size' }]) assert.deepEqual(withCatalogue(kept, agentCat), kept);
});
