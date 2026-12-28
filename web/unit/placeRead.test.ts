// The reading of the board of the physical view: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
const API = "data:text/javascript,export const api = {}; export class ApiError extends Error {}";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (/\/api(\.ts)?$/.test(specifier)) return { url: API, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
// The runes, as plain values: nothing here is drawn.
Object.assign(globalThis, { $state: Object.assign((v: unknown) => v, { raw: (v: unknown) => v }) });
const { BoardReading, gridRequests, topologyKey } = await import('../src/pages/place/board/read.svelte.ts');
type Api = ConstructorParameters<typeof BoardReading>[0];

const map = (leaders = 4) => ({ counts: { partitions: 8, offline: 0, under_min_isr: 0 }, racks: [{ name: 'a', machines: [{ name: 'm1', brokers: [{ id: 1, lost: false, leaders, followers: 4, out_of_isr: 0 }] }] }] });

test('the grids ask each broker and each machine', () => {
  const r = gridRequests([0, 2], ['m1']);
  assert.deepEqual(r.find((x) => x.name === 'leaders')!.keys, ['0', '2']);
  assert.deepEqual(r.find((x) => x.name === 'memory')!.keys, ['m1|memory_used_ratio|', 'm1|cpu_busy|']);
  assert.equal(r.find((x) => x.name === 'est')!.keys.length, 8);
});

test('a moved leader changes the topology, a new reading of the same does not', () => {
  assert.equal(topologyKey(map() as never), topologyKey(map() as never));
  assert.notEqual(topologyKey(map() as never), topologyKey(map(3) as never));
});

test('the last reading is kept when one fails, the stops are asked at every reading', async () => {
  let fail = false, stops = 0;
  const api = {
    map: async () => map(),
    issues: async () => ({ items: [] }),
    brokerLot: async (_c: string, by: string) => { if (fail) throw new Error('x'); return { by, measures: [], odd: [] }; },
    exposureAll: async () => { stops++; return { brokers: [] }; },
    grid: async () => ({ rows: [] }),
    saturation: async () => ({ items: [] }),
  } as unknown as Api;
  const r = new BoardReading(api);
  const read = async () => { const stop = r.watch('c', undefined, { win: null, axis: 'flow' }); await r.poll.settled; stop(); };
  await read();
  assert.equal(r.lot.rack?.by, 'rack');
  fail = true;
  await read();
  assert.equal(r.lot.rack?.by, 'rack');
  assert.equal(r.lotFailed, true);
  assert.equal(stops, 2);
});

test('a change of date keeps the map drawn until the new one is read, and nothing of the former date after it', async () => {
  let fail = false;
  const seen: unknown[] = [];
  const r = new BoardReading({
    map: async (_c: string, at?: number) => { seen.push(r.map); if (fail) throw new Error('x'); return { ...map(at ?? 4), at }; },
    issues: async () => { if (fail) throw new Error('x'); return { items: [] }; },
    brokerLot: async (_c: string, by: string) => ({ by, measures: [], odd: [] }),
    exposureAll: async () => ({ brokers: [] }),
    grid: async () => ({ rows: [] }),
    saturation: async () => ({ items: [] }),
  } as unknown as Api);
  const read = async (at?: number, cluster = 'c') => { const stop = r.watch(cluster, at, { win: null, axis: 'flow' }); const cost = r.exposure; await r.poll.settled; stop(); return cost; };
  await read();
  assert.ok(r.exposure);
  assert.equal(await read(7), null);
  assert.ok(seen[1], 'the map of now is still drawn while that of 7 is read');
  assert.equal((r.map as never as { at: number }).at, 7);
  fail = true;
  await read(8);
  assert.deepEqual([r.map, r.issues, r.grids, r.lost, r.lot], [null, null, null, true, {}]);
  fail = false;
  await read(8);
  await read(undefined, 'd');
  assert.equal(seen.at(-1), null);
});
