// The bytes beside the messages in the bubbles of a topic's history and of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { rateLine, rateCell } = await import('../src/pages/topic/past/bytes.ts');
const { said } = await import('../src/pages/group/activity/read.ts');
const plain = (s: string | undefined) => s?.replace(/[\u00a0\u2009\u202f]/g, ' ');

test('a line of the history of a topic says its bytes beside its messages, and nothing without a mean size', () => {
  const l = rateLine('made', 'red', 'Écrit', 1000, 1024);
  assert.match(plain(l.value)!, /msg\/s$/);
  assert.match(plain(l.also)!, /^≈ .*o\/s$/);
  assert.equal(rateLine('made', 'red', 'Écrit', 1000, undefined).also, undefined);
  assert.equal(rateLine('made', 'red', 'Écrit', null, 1024).value, null);
  assert.equal(rateLine('made', 'red', 'Écrit', null, 1024).also, undefined);
});

test('a cell of the column of the history says both units, the messages alone without a mean size', () => {
  assert.match(plain(rateCell(1000, 1024))!, /msg\/s, ≈ .*o\/s$/);
  assert.equal(plain(rateCell(1000, undefined)), '1 000 msg/s');
});

const { sizeOf } = await import('../src/lib/groupModel.ts');
const { drawing } = await import('../src/pages/topic/live/bands.ts');
const { partitions, readers } = await import('../src/pages/topic/live/facts.ts');
type Of = Parameters<typeof sizeOf>[0];
/** Partitions read at 2 msg/s and produced at 3, in two columns, each with the mean size of its topic. */
const part = (mean?: number, read: number | null = 2) => ({ mean, read, produced: 3, readCells: [read, read], producedCells: [3, 3] });
const sum = (rows: ReturnType<typeof part>[], more: Partial<Of> = {}) => ({ rows, partitions: rows.length, ...more }) as unknown as Of;

test('the size of the messages of partitions is that of each topic, weighed by what is read or produced of it', () => {
  // One size: whatever is read.
  assert.deepEqual(sizeOf(sum([part(100), part(100, null)]), 'read'), { mean: 100, short: false });
  // Two sizes, as much of each; then four times more of the great one.
  assert.deepEqual(sizeOf(sum([part(100), part(1000)]), 'read'), { mean: 550, short: false });
  assert.deepEqual(sizeOf(sum([part(100), part(1000, 8)]), 'read'), { mean: 820, short: false });
  assert.deepEqual(sizeOf(sum([part(100), part(1000, 8)]), 'produced'), { mean: 550, short: false });
});

test('in a column of the curve, the size is that of the column', () => {
  const small = { ...part(100), readCells: [9, 1] }, great = { ...part(1000), readCells: [1, 9] };
  assert.deepEqual([0, 1].map((i) => sizeOf(sum([small, great]), 'read', i)!.mean), [190, 910]);
});

test('a topic of no known size is counted without being weighed: the bytes are a floor', () => {
  assert.deepEqual(sizeOf(sum([part(100), part(undefined)]), 'read'), { mean: 50, short: true });
  // It reads nothing: nothing is missing.
  assert.deepEqual(sizeOf(sum([part(100), part(undefined, 0)]), 'read'), { mean: 100, short: false });
});

test('no size known, or a rate not measured: no bytes, and never 0', () => {
  assert.equal(sizeOf(sum([part(undefined)]), 'read'), null);
  assert.equal(sizeOf(sum([]), 'read'), null);
  assert.equal(said(2, null).also, undefined);
  assert.equal(said(null, { mean: 100, short: false }).also, undefined);
  assert.equal(said(null, { mean: 100, short: false }).value, null);
});

test('a large group: the rows have no column, or are a page of them; the size is then the one the server says', () => {
  const sizes = { read: { mean: 700, short: false } };
  const bare = (mean: number) => ({ ...part(mean), readCells: [null, null], producedCells: [null, null] });
  assert.deepEqual(sizeOf(sum([bare(100), bare(1000)], { sizes }), 'read', 0), sizes.read);
  // Now, the rows say it.
  assert.equal(sizeOf(sum([bare(100), bare(1000)], { sizes }), 'read')!.mean, 550);
  // Every rate is there, and nothing that is read has a known size: the size of the window is that of other messages.
  assert.equal(sizeOf(sum([part(undefined, 50), part(700, 0)], { sizes }), 'read'), null);
  // The most behind only, all of one topic: it is not the size of what the member reads.
  assert.deepEqual(sizeOf(sum([part(100)], { partitions: 40, sizes }), 'read'), sizes.read);
  assert.equal(sizeOf(sum([part(100)], { partitions: 40 }), 'read'), null);
  assert.equal(sizeOf(sum([bare(100), bare(1000)], { sizes }), 'produced', 0), null);
});

test('a line of a member says « ≈ », and « ≥ » when a topic of it has no known size', () => {
  assert.match(plain(said(4, sizeOf(sum([part(100), part(1000)]), 'read')).also)!, /^≈ .*o\/s$/);
  assert.match(plain(said(4, sizeOf(sum([part(100), part(undefined)]), 'read')).also)!, /^≥ .*o\/s$/);
});

test('the bands of a topic say the bytes of a partition and of a consumer group beside their messages', () => {
  const words = { t: (k: string, o?: Record<string, unknown>) => (o?.v === undefined ? k : `${o.v} ${k}`), tn: (k: string) => k } as never;
  const base = { n: 2, from: 0, step: 60, made: [10, 10], read: { g: [5, 5] }, behind: {}, parts: partitions(null, []), readers: readers([{ group: 'g', members: 1, rate: 5 }]), advanced: {}, at: null, words };
  const flow = (size?: number) => drawing({ ...base, size } as never).bands.find((b) => b.id === 'flow')!.read!(0, undefined, undefined) as { value: string | null; also?: string }[];
  assert.ok(flow(100).every((l) => plain(l.also)!.startsWith('≈ ')));
  // The figure in messages does not change with the unit of the screen.
  assert.deepEqual(flow(100).map((l) => l.value), flow().map((l) => l.value));
  assert.ok(flow().every((l) => l.also === undefined));
});

const { inPairs, paced } = await import('../src/lib/groupBytes.ts');
const { gapSaid } = await import('../src/pages/group/activity/read.ts');
const { curveBytes } = await import('../src/lib/flowpanel.ts');
const { fewest } = await import('../src/lib/readout.ts');

test('what parts of a consumer group read of what is produced for them, in bytes: a floor when a size is missing, nothing when a rate is', () => {
  const one = (mean: number | undefined, read: number | null, produced: number | null = 3000) => ({ of: sum([part(mean)]), read, produced });
  assert.equal(plain(paced([one(1024, 1000)])), '≈ 1 000 Kio/s lus sur ≈ 2,9 Mio/s produits');
  // Each with its own size, added up.
  assert.equal(plain(paced([one(1024, 1, 1), one(3072, 1, 1)])), '≈ 4 Kio/s lus sur ≈ 4 Kio/s produits');
  assert.equal(plain(paced([one(1024, 1, 1), one(undefined, 1, 1)])), '≥ 1 Kio/s lus sur ≥ 1 Kio/s produits');
  // Nothing read is measured: 0, without « ≈ ».
  assert.equal(plain(paced([one(1024, 0, 1)])), '0 o/s lus sur ≈ 1 Kio/s produits');
  // The figure compares the partitions whose two rates are known: so do its bytes.
  const two = sum([part(100, 100), { ...part(10_000, 100), produced: null }] as never);
  assert.equal(plain(paced([{ of: inPairs(two), read: 1024, produced: 1024 }])), '≈ 100 Kio/s lus sur ≈ 100 Kio/s produits');
  assert.equal(inPairs({ ...two, partitions: 40 }).rows.length, 2);
  for (const none of [[], [one(undefined, 1, 1)], [one(1024, null, 1)], [one(1024, 1, 1), one(1024, null, 1)]]) assert.equal(paced(none), undefined);
});

test('in the flow, the curves of a broker and of a rack weigh what each of the two sides carries', () => {
  const flow = { broker_load: [
    { id: 1, rack: 'a', rate: 100, bytes_rate: 100_000, read: 50, read_bytes_rate: 25_000 },
    { id: 2, rack: 'a', rate: 100, bytes_rate: 300_000, read: 50, read_bytes_rate: 25_000, read_bytes_partial: true },
    { id: 3, rack: 'b', rate: 100, read: 0 },
  ] } as never;
  const of = (key: 'produced' | 'read' | 'lag', kind: string, id: string, name: string) => curveBytes(flow, key, { kind, id, name } as never);
  assert.deepEqual(of('produced', 'broker', 'b:1', '1'), { msgBytes: 1000, bytesFloor: false });
  assert.deepEqual(of('read', 'broker', 'b:1', '1'), { msgBytes: 500, bytesFloor: false });
  assert.deepEqual(of('produced', 'rack', 'r:a', 'a'), { msgBytes: 2000, bytesFloor: false });
  assert.deepEqual(of('read', 'rack', 'r:a', 'a'), { msgBytes: 500, bytesFloor: true });
  assert.deepEqual([of('produced', 'broker', 'b:3', '3'), of('lag', 'broker', 'b:1', '1')], [{}, {}]);
  // A topic keeps the size of its own messages.
  assert.equal(curveBytes(flow, 'produced', { kind: 'topic', id: 't:x', name: 'x', mean_size: 300 } as never).msgBytes, 300);
});

test('the lines a bubble does not show have their range in both units, in messages alone when one has no bytes', () => {
  const lines = Array.from({ length: 8 }, (_, i) => ({ key: `p${i}`, colour: 'red', name: `p${i}`, value: `${i + 1} msg/s`, also: `≈ ${i + 1} Kio/s`, rank: i, bytes: i + 1 }));
  assert.equal(plain(fewest(lines).more), 'et 2 autres, de 1 à 2 msg/s, de ≈ 1 à ≈ 2 Kio/s');
  assert.equal(fewest(lines.map((l, i) => (i ? l : { ...l, also: undefined }))).more, 'et 2 autres, de 1 à 2 msg/s');
  // The fewest messages may be the most bytes.
  const crossed = lines.map((l, i) => (i ? l : { ...l, also: '≈ 9 Kio/s', bytes: 9 }));
  assert.equal(plain(fewest(crossed).more), 'et 2 autres, de 1 à 2 msg/s, de ≈ 2 à ≈ 9 Kio/s');
  // No message has no bytes beside it: 0 in the range, and none when all are at 0.
  const still = lines.map((l, i) => (i ? l : { ...l, value: '0 msg/s', also: undefined, bytes: 0 }));
  assert.equal(plain(fewest(still).more), 'et 2 autres, de 0 à 2 msg/s, de 0 à ≈ 2 Kio/s');
  assert.equal(fewest(lines.map((l) => ({ ...l, value: '0 msg/s', also: undefined, bytes: 0 }))).more, 'et 2 autres, de 0 à 0 msg/s');
});

type Gap = Parameters<typeof gapSaid>[1];
/** Partitions in one column: what is produced and what is read of each, and its mean size; `past`, a position past the end. */
const gap = (parts: [produced: number | null, read: number | null, mean?: number, past?: boolean][], more: Partial<Gap> = {}) =>
  ({ rows: parts.map(([p, r, mean, past]) => ({ mean, past: past ? 1 : 0, producedCells: [p], readCells: [r] })), partitions: parts.length, ...more }) as unknown as Gap;

test('what is not read is weighed with its own messages: those of the gap, not the mean of all that is produced', () => {
  const also = (v: number, of: Gap, past = false) => plain(gapSaid(v, of, 0, past).also);
  // The messages of 100 bytes are all read, those of 10 000 bytes are not: what is not read is these.
  const two = gap([[900, 900, 100], [100, 0, 10_240]]);
  assert.equal(also(100, two), '≈ 1 000 Kio/s');
  assert.equal(plain(gapSaid(100, two, 0).value!), '100 msg/s');
  // Nothing is read, and one of the two cannot be: each gap has its own messages.
  const apart = gap([[100, 0, 1024], [10, 0, 10_240, true]]);
  assert.equal(also(100, apart), '≈ 100 Kio/s');
  assert.equal(also(10, apart, true), '≈ 100 Kio/s');
  // A size that is not known, or more bytes read than produced: the messages only.
  for (const g of [gap([[900, 900, 100], [100, 0]]), gap([[100, 0, 10], [100, 150, 1000]])]) assert.equal(also(50, g), undefined);
  // It is not known, and nothing of it is between the curves.
  assert.equal(also(5, gap([[5, 0, 1024], [70, 70]])), '≈ 5 Kio/s');
});

test('a large consumer group has no column by partition: what it does not read has bytes only when all its messages have one size', () => {
  const size = (mean: number, short = false) => ({ mean, short });
  const also = (sizes: Gap['sizes'], parts: Parameters<typeof gap>[0] = []) => plain(gapSaid(5, gap(parts, { partitions: 60, sizes }), 0).also);
  assert.equal(also({ read: size(1024), produced: size(1024), one: true } as Gap['sizes']), '≈ 5 Kio/s');
  // The two means of the window may be equal, when all that is produced ends up read: they are not those of the column.
  assert.equal(also({ read: size(1024), produced: size(1024) } as Gap['sizes']), undefined);
  assert.equal(also({ read: size(621), produced: size(1090) } as Gap['sizes']), undefined);
  assert.equal(also({ read: size(1024, true), produced: size(1024, true) } as Gap['sizes']), undefined);
  assert.equal(also({ produced: size(1024) } as Gap['sizes']), undefined);
  // All its partitions are there, without columns, and they have one size.
  assert.equal(plain(gapSaid(5, gap(Array.from({ length: 60 }, () => [null, null, 1024])), 0).also), '≈ 5 Kio/s');
});
