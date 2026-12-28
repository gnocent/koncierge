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

const { holesOf } = await import('../src/pages/broker/past/lanes.ts');
const { nearLanes, wordSpots } = await import('../src/pages/broker/past/near.ts');

const words = { t: ((k: string) => k) as never, tn: ((k: string, n: number) => `${k}:${n}`) as never };
const brokers = [1, 2, 3, 4].map((id) => ({ id, machine: id < 3 ? 'a' : 'b' }));
const changes = {
  changes: [{ id: 'm', kind: 'moved' as const, from: 0, to: 5, received: 8, peers: [{ broker: 2, count: 8, from: 0, to: 5 }] }],
  neighbours: [
    { broker: 2, same_machine: true, same_rack: true, changes: [{ kind: 'moved' as const, from: 0, to: 5, count: 8 }] },
    { broker: 3, same_machine: false, same_rack: false, changes: [{ kind: 'stop' as const, from: 7, to: 7, count: 5 }] },
  ],
} as never;

test('the neighbours: the machine line by line, the others together, then the groups', () => {
  const lanes = nearLanes({ id: 1, brokers, changes, open: false, words });
  assert.deepEqual(lanes.map((l) => l.id), ['near-2', 'near-others', 'near-groups']);
  assert.equal(lanes[0].bars[0].words, 'bpast.near.gives:8');
  assert.equal(lanes[1].bars[0].words, 'bpast.near.lead:1');
  assert.equal(lanes[2].right, 'bpast.near.none');
});

test('unfolded, each neighbour has its line', () => {
  assert.deepEqual(nearLanes({ id: 1, brokers, changes, open: true, words }).map((l) => l.id), ['near-2', 'near-3', 'near-others', 'near-groups']);
});

test('what stands before the first measure is a hole, told once', () => {
  const cells = (first: number) => Array.from({ length: 96 }, (_, i) => (i < first ? null : 0));
  const s = { written: cells(48), read: cells(48), replicas: cells(48), leaders: cells(48), isr: cells(48), used: cells(48), copy: cells(72) };
  const holes = holesOf(null, s, null, 0, 960, words);
  assert.deepEqual(holes.map((h) => [h.from, h.to, h.bands, h.words]), [[0, 480, ['kafka', 'leaders', 'disk'], undefined], [0, 720, ['copy'], 'bpast.before']]);
});

test('short gaps beside a long stretch never measured are told in that stretch, not on the readings', () => {
  const cells = (first: number) => Array.from({ length: 96 }, (_, i) => (i < first ? null : 0));
  const s = { written: cells(90), read: cells(90), replicas: cells(90), leaders: cells(90), isr: cells(90), used: cells(90), copy: cells(90) };
  const chronicle = { items: [{ source: 'gap', type: 'gap', ts_lo: 930, ts: 940 }] } as never;
  const holes = holesOf(chronicle, s, null, 0, 960, words);
  assert.deepEqual(holes.map((h) => h.words).filter(Boolean), ['bpast.before ; bpast.hole']);
});

test('the words of a bar never stand over another bar nor over other words: in it, at its right, at its left, or nowhere', () => {
  const at = (x0: number, x1: number, wide: number) => ({ x0, x1, wide });
  // In a bar wide enough, else at its right.
  assert.deepEqual(wordSpots([at(100, 300, 90), at(400, 407, 90)], 0, 600), [{ x: 109, end: false, muted: false }, { x: 414, end: false, muted: true }]);
  // Bars at its right: at its left; bars on both sides: nowhere.
  assert.deepEqual(wordSpots([at(200, 207, 90), at(220, 227, 0)], 0, 600), [{ x: 193, end: true, muted: true }, null]);
  assert.deepEqual(wordSpots([at(200, 207, 90), at(220, 227, 0), at(150, 157, 0)], 0, 600), [null, null, null]);
  // Words already there hold their place, the ends of the drawing too.
  assert.deepEqual(wordSpots([at(100, 107, 90), at(190, 197, 90)], 0, 250), [{ x: 93, end: true, muted: true }, null]);
  assert.deepEqual(wordSpots([at(20, 27, 90), at(560, 567, 90)], 0, 600), [{ x: 34, end: false, muted: true }, { x: 553, end: true, muted: true }]);
});
