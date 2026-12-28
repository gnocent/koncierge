import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Input } from '../src/pages/topic/live/bands.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { drawing, marks, storeBand, usualCells } = await import('../src/pages/topic/live/bands.ts');
const { partitions, readers } = await import('../src/pages/topic/live/facts.ts');

const words = { t: (k: string) => k, tn: (k: string) => k } as unknown as Input['words'];
const base: Input = { n: 2, from: 0, step: 60, made: [10, 10], read: {}, behind: {}, parts: partitions(null, []), readers: readers([]), advanced: {}, at: null, words };

test('the last column of the lag is of now, of the date of the view, or of the column pointed at', () => {
  const list = readers([{ group: 'g', members: 1, behind: { age: 90_000 } }]);
  const head = (o: Partial<Input>) => drawing({ ...base, readers: list, behind: { g: [90, 90] }, ...o }).bands.find((b) => b.id === 'lag')!.section!.cols.at(-1)!.words;
  assert.deepEqual([head({}), head({ dated: true }), head({ at: 0 })], ['tlive.lag.now', 'tlive.lag.then', 'tlive.lag.then']);
});

test('without a reader the lower half is empty and said so', () => {
  const d = drawing(base);
  assert.equal(d.lines.flow.low, undefined);
  assert.deepEqual(d.bands.map((b) => b.id), ['flow', 'groups']);
  assert.equal(d.bands[1].lanes![0].id, 'free');
});

test('a share group without a series draws nothing and is never up to date', () => {
  const d = drawing({ ...base, readers: readers([{ group: 's', members: 1, rate_unknown: true }]) });
  assert.equal(d.lines['group:s'].wanted, undefined);
  const lag = d.bands.find((b) => b.id === 'lag')!.lanes![0];
  assert.deepEqual(lag.cells!.map((c) => c.words), ['–', 'tlive.lag.unknown']);
});

test('the usual is unknown where no hour holds the column', () => {
  assert.equal(usualCells([], 0, 60, 2), undefined);
  assert.deepEqual(usualCells([{ t: 0, v: 5 }], 3540, 60, 2), [5, null]);
});

test('what is kept: a column without a measure stays unknown, the change starts at the first one', async () => {
  const { keptCells } = await import('../src/pages/topic/live/bands.ts');
  const out = keptCells([{ t: 7000, v: 300 }, { t: 10000, v: 360 }], 3, 0, 4000, 3);
  assert.deepEqual(out.bytes, [null, 100, 120]);
  assert.deepEqual(out.delta, [null, 0, 20]);
});

test('the choice by default: the stopped reader, the latest, the hot partitions, what is kept', async () => {
  const { chosen, groupRows } = await import('../src/pages/topic/live/side.ts');
  const none = partitions(null, []);
  const list = readers([{ group: 'late', members: 1, lag: 9, behind: { age: 120_000 } }, { group: 'gone', members: 0, lag: 5 }])!.all;
  assert.deepEqual(chosen(null, list, none), { kind: 'group', group: 'gone' });
  assert.deepEqual(chosen('group:late', list, none), { kind: 'group', group: 'late' });
  assert.deepEqual(chosen('group:other', [], none), { kind: 'kept' });
  const rows = groupRows(readers([{ group: 's', members: 1, rate_unknown: true }])!.all[0], { worst: null, over: '24 h', t: ((k: string) => k) as never });
  assert.ok(!rows.some((r) => r.value === '0' || r.value === 'tlive.lag.upToDate'));
});

test('the worst of the period is never shorter than the delay of now, which the series does not hold yet', async () => {
  const { groupRows } = await import('../src/pages/topic/live/side.ts');
  const of = (age: number, worst: number | null) => {
    const rows = groupRows(readers([{ group: 'g', members: 1, lag: 9, behind: { age } }])!.all[0], { worst, over: '24 h', t: ((k: string) => k) as never });
    return ['tlive.side.lag', 'tlive.side.worst'].map((l) => rows.find((x) => x.label === l)!.value);
  };
  const [now, worst] = of(300_000, 180);
  assert.equal(worst, now);
  assert.equal(of(300_000, 0)[1], now);
  assert.notEqual(of(300_000, 7200)[1], now);
  assert.deepEqual(of(2000, 0), ['tlive.lag.upToDate', 'tlive.lag.none']);
});

test('what is written on what is kept stays in its band: under a curve that goes down, above one that goes up', async () => {
  const { keptFrame } = await import('../src/pages/topic/live/bands.ts');
  for (const delta of [[0, -30], [0, 200, 208], [0, 0], [null, 0, -5, 3]]) {
    const f = keptFrame(delta, 100, 58);
    assert.ok(f.textY - 12 >= 100 && f.textY <= 158, `${delta}: ${f.textY}`);
    const down = delta.at(-1)! < 0;
    for (const v of delta) {
      if (v === null) continue;
      const at = f.base - v * f.k;
      assert.ok(down ? at >= 100 && at <= f.textY - 13 : at >= f.textY + 4 && at <= 158, `${delta}: the curve crosses the words`);
    }
  }
});

test('a reader that loses messages says since when, at the earliest', async () => {
  const { groupRows } = await import('../src/pages/topic/live/side.ts');
  const o = { worst: null, over: '24 h', t: ((k: string) => k) as never };
  for (const members of [0, 1]) {
    const r = readers([{ group: 'g', members, lag: 5, lost_messages: 2 }])!.all[0];
    assert.equal(groupRows(r, { ...o, lostSince: '19/12' }).find((x) => x.label === 'tlive.side.losingSince')?.value, 'tlive.side.atEarliest');
    assert.ok(!groupRows(r, o).some((x) => x.label === 'tlive.side.losingSince'));
  }
});

test('the age of the lag says it is a floor, and the slowest is not said up to date when one is not measured', () => {
  const d = drawing({ ...base, readers: readers([{ group: 'g', members: 1, lag: 9, undated: 1, behind: { age: 90_000 } }]) });
  assert.equal(d.bands.find((b) => b.id === 'lag')!.lanes![0].cells![1].words, 'tlive.flow.atLeast');
  const two = readers([{ group: 'fast', members: 1, lag: 0, rate: 9 }, { group: 'blind', members: 1, lag: 9 }]);
  assert.deepEqual(storeBand({ bytes: [1], during: '7 j' }, two, '24 h', null, words).rows!.at(-1)!.values, ['–']);
});

test('the bundle says « none stands out » only on a measured axis', () => {
  const timeline = { step: 60, items: [{ partition: 0, produced: [60] }, { partition: 1, produced: [60] }] } as never;
  const now = [{ id: 0, rate: 1 }, { id: 1, rate: 1 }];
  const sub = (axis?: never) => drawing({ ...base, parts: partitions(timeline, now, axis) }).bands.find((b) => b.id === 'partitions')!.lanes![0].sub;
  assert.equal(sub(), undefined);
  assert.equal(sub({ values: [] } as never), 'tlive.parts.alike');
});

test('the alerts marked are the episodes of the topic and of its readers', () => {
  const event = (source: string, relation: string, ts: number) => ({ source, relation, ts, object: {} });
  const out = marks({ from: 0, to: 100, groups: null, advanced: {}, lostFrom: {}, said: String, words, events: [event('episode', 'self', 10), event('episode', 'read_by', 20), event('episode', 'cluster', 30), event('alert', 'self', 40)] });
  assert.deepEqual(out.map((m) => [m.at, m.fold!(1), m.fold!(3)]), [[20, 'tlive.mark.alert', 'tlive.mark.alerts'], [10, 'tlive.mark.alert', 'tlive.mark.alerts']]);
});

test('a column where a reader that has a series is missing is a floor, under the cursor too', () => {
  const list = readers([{ group: 'a', members: 1, lag: 0, rate: 1 }, { group: 'b', members: 1, lag: 0, rate: 1 }]);
  const read = (at: number | null) => drawing({ ...base, readers: list, read: { a: [5, 5], b: [5, null] }, at }).bands[0].rows!.at(-1)!.values[1];
  assert.equal(read(1), 'tlive.flow.atLeast');
  assert.equal(read(0), '10');
  assert.equal(read(null), '2');
  const unread = readers([{ group: 'a', members: 1 }, { group: 'b', members: 1 }]);
  assert.equal(drawing({ ...base, readers: { ...unread!, read: { total: null, atLeast: true } }, read: { a: [5, 5], b: [5, null] } }).bands[0].rows!.at(-1)!.values[1], 'tlive.flow.atLeast');
});

test('what is kept is said from the true start of its measure', () => {
  assert.equal(storeBand({ bytes: [1], during: '7 j' }, null, '24 h', null, words).sub, 'tlive.kept.since');
  assert.equal(storeBand({ bytes: [1], during: '7 j', since: '09:40' }, null, '24 h', null, words).sub, 'tlive.kept.sinceTime');
});

test('the period compared is one line on the flow and on each lag, on their scales', () => {
  const list = readers([{ group: 'g', members: 1, lag: 0, rate: 1 }]);
  const d = drawing({ ...base, readers: list, behind: { g: [1, 1] }, past: { made: [20, null], behind: { g: [900, 900] } } });
  assert.deepEqual(d.lines.flow.past, [20, null]);
  assert.deepEqual([d.lines['lag:g'].past, d.oldest], [[900, 900], 900]);
  assert.equal(drawing(base).lines.flow.past, undefined);
});

test('under the cursor the consumer groups and their lag say the values of its column', () => {
  const d = drawing({ ...base, made: [10, 20], read: { g: [5, 20] }, behind: { g: [600, 0] }, readers: readers([{ group: 'g', members: 1 }]), at: 0 });
  const of = (id: string) => d.bands.find((b) => b.id === id)!.lanes![0].cells!.map((c) => c.words);
  assert.equal(of('groups')[1], '5');
  assert.match(of('groups')[0], /^50/);
  assert.notEqual(of('lag')[1], 'tlive.lag.upToDate');
});

test('in bytes a rate is messages times a mean size: said about, in the bubble and at the right', () => {
  const list = readers([{ group: 'g', members: 1, rate: 5 }]);
  const flow = drawing({ ...base, size: 100, readers: list, read: { g: [5, 5] } }).bands.find((b) => b.id === 'flow')!;
  const said = flow.read!(0, undefined, undefined) as { value: string | null; also?: string }[];
  // The bubble says both: the messages, then their bytes.
  assert.ok(said.length && said.every((l) => l.value === 'tlive.top.msg' && l.also!.startsWith('≈ ')), JSON.stringify(said));
  assert.ok(flow.rows[0].values.every((v) => v.includes('≈ ')), JSON.stringify(flow.rows[0].values));
});
