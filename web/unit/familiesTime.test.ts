// The rows of the families in time: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SaidFamily } from '../src/pages/families/says.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { familyLines, bysOf, MAX_ROWS } = await import('../src/pages/families/time.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^fboard\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars) };

const fam = (name: string, more: Partial<SaidFamily> = {}): SaidFamily => ({ name, topics: 1, partitions: 3, bytes: 100, rate: 10, read: 5, offline: 0, lag: 0, topic_state: 'ok', late: 0, groups: 1, readers: [{ group: 'g', rate: 5, age_s: 0 }], ...more });
const cells = (o: Record<string, (number | null)[]>) => new Map(Object.entries(o).map(([k, c]) => [k, { cells: c }]));
const rows = (families: SaidFamily[], more: Partial<Parameters<typeof familyLines>[0]> = {}) => familyLines({ families, axis: 'size', heat: {}, chosen: undefined, prefix: '', words, ...more });

test('the readings an axis asks for: a size also asks for what each gained', () => {
  assert.deepEqual(bysOf('produced'), ['produced', 'read']);
  assert.deepEqual(bysOf('size'), ['size', 'growth']);
  assert.deepEqual(bysOf('lag'), ['lag']);
});

test('a flow draws what is produced above and what is read below, and says its range', () => {
  const [r] = rows([fam('a')], { axis: 'produced', heat: { produced: cells({ a: [2, 8, 4] }), read: cells({ a: [1, 1, 1] }) } });
  assert.equal(r.draw?.kind, 'flows');
  assert.equal(r.right, 'time.range|2|8');
});

test('what is not measured stays unknown: no drawing, no 0', () => {
  const [r] = rows([fam('a', { rate: undefined })], { axis: 'produced' });
  assert.deepEqual([r.draw, r.value, r.right], [null, 'says.unmeasured', '']);
});

test('the oldest first by lag; nobody reads: said so', () => {
  const got = rows([fam('a'), fam('b', { readers: [{ group: 'g', age_s: 900 }], lag: 40, topic_state: 'late' })], { axis: 'lag', heat: { lag: cells({ b: [0, 900, 900] }) } });
  assert.deepEqual(got.map((r) => [r.key, r.tone, r.right]), [['b', 'bad', 'time.unread|40'], ['a', 'ok', 'time.unread|0']]);
  const [n] = rows([fam('a', { readers: [], read: 0 })], { axis: 'read' });
  assert.deepEqual([n.value, n.right], ['says.nobody', 'time.noReader']);
});

test('the bytes beside the messages come from the mean size of the family', () => {
  const [r] = rows([fam('a', { rate: 10, bytes_rate: 1000, read: 5, read_bytes_rate: 250 } as SaidFamily)]);
  assert.deepEqual(r.means, { produced: 100, read: 50 });
});

test('beyond the room, the others are added up and the chosen one keeps its line', () => {
  const many = Array.from({ length: 30 }, (_, i) => fam(`app.f${i}`, { bytes: 1000 - i }));
  const heat = { size: cells(Object.fromEntries(many.map((f) => [f.name, [1, 1]]))) };
  const got = rows(many, { heat, chosen: 'app.f29', prefix: 'app.' });
  assert.equal(got.length, MAX_ROWS);
  assert.equal(got[MAX_ROWS - 2].key, 'app.f29');
  assert.equal(got[MAX_ROWS - 2].name, 'f29');
  const last = got[MAX_ROWS - 1];
  assert.deepEqual([last.family, last.key, last.name], [true, '', 'time.others.other|4']);
  // The lines of the others are added up, column by column.
  const flows = rows(many, { axis: 'produced', heat: { produced: cells(Object.fromEntries(many.map((f) => [f.name, [1, 1]]))) } }).at(-1)!;
  assert.deepEqual([flows.key, flows.draw?.kind === 'flows' ? flows.draw.up : null], ['', [4, 4]]);
});

test('the line of the others keeps what is not measured', () => {
  const many = Array.from({ length: 30 }, (_, i) => fam(`f${i}`, { bytes: 1000 - i }));
  many[28] = fam('f28', { bytes: 2, states: { unmeasured: 1, ok: 2 } });
  const of = () => rows(many, { axis: 'lag' }).find((r) => r.key === '')!;
  assert.deepEqual([of().value, of().tone], ['says.unmeasured', 'mute']);
  many[28] = fam('f28', { bytes: 2, age_unknown: true });
  assert.deepEqual([of().value, of().tone], ['says.unmeasured', 'mute']);
});

test('the others: a sum with a family unmeasured is a floor', () => {
  const many = Array.from({ length: 30 }, (_, i) => fam(`app.f${i}`, { bytes: 1000 - i, lag: 2, bytes_rate: 3 }));
  many[29] = fam('app.f29', { bytes: 1, lag: undefined, bytes_rate: undefined });
  const other = (axis: 'lag' | 'produced') => rows(many, { axis }).at(-1)!;
  assert.match(other('lag').right, /^time\.unread\|≥ /);
  assert.match(other('produced').tip!, /^≥ .*\/s$/);
  assert.doesNotMatch(rows(many.slice(0, 29), { axis: 'lag' }).at(-1)!.right, /≥/);
});

test('the others keep the age each family said: a stopped reader left aside stays aside', () => {
  const many = Array.from({ length: 26 }, (_, i) => fam(`app.f${i}`, { readers: [{ group: 'g', age_s: 3000 }], topic_state: 'late' }));
  // Both fold into the others: one with a topic left to its stopped group, one whose stopped group lives beside a reader.
  many.push(fam('app.x', { readers: [{ group: 'x', age_s: 600, stopped: true }], states: { abandoned: 1 } }));
  many.push(fam('app.y', { readers: [{ group: 'y', age_s: 950400, stopped: true }, { group: 'z', age_s: 0 }] }));
  const other = rows(many, { axis: 'lag' }).at(-1)!;
  assert.equal(other.key, '');
  assert.match(other.value, /^10\s?min/);
});

test('the others: a gain has a figure only when each family is measured over the whole period', () => {
  const many = Array.from({ length: 30 }, (_, i) => fam(`app.f${i}`, { bytes: 1000 - i }));
  const heatOf = (starts: Record<string, number | null> = {}) => ({
    size: cells(Object.fromEntries(many.map((f) => [f.name, [f.name in starts ? starts[f.name] : 10, 20]]))),
    growth: new Map(many.map((f) => [f.name, { cells: [1, 1], mean: 10, share: 0.1 }])),
  });
  const whole = rows(many, { heat: heatOf() }).at(-1)!;
  assert.deepEqual([whole.key, whole.draw?.kind], ['', 'size']);
  assert.match(whole.value, /^\+/);
  // One of them is not measured at the start: what they hold together is said, not what they gained.
  const short = rows(many, { heat: heatOf({ 'app.f29': null }) }).at(-1)!;
  assert.deepEqual([short.key, short.draw, short.right], ['', null, '']);
  assert.match(short.value, /^[\d,]+\s(o|Kio)$/);
});

test('a family at a past date has no size: no bytes said', () => {
  const [row] = rows([fam('a', { past: true, bytes: 0 })], { heat: { size: cells({ a: [null, null] }) } });
  assert.deepEqual([row.value, row.right], ['–', '']);
});

test('a reader of unknown age beside one on time: not measured, and no unread count', () => {
  const [row] = rows([fam('a', { readers: [{ group: 'g', age_s: 0 }, { group: 'h' }], lag: 0 })], { axis: 'lag' });
  assert.deepEqual([row.value, row.tone, row.right], ['says.unmeasured', 'mute', '']);
});
