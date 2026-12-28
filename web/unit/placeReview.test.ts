// What a reading of the physical view says when it is late, of another date or failed: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
const API = "data:text/javascript,export const api = {}; export const healthApi = {}; export class ApiError extends Error {}";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (/\/api(\/health)?(\.ts)?$/.test(specifier)) return { url: API, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
Object.assign(globalThis, { $state: Object.assign((v: unknown) => v, { raw: (v: unknown) => v }) });
const { BoardReading } = await import('../src/pages/place/board/read.svelte.ts');
const { topline, pending } = await import('../src/pages/place/map/top.ts');
const { placeTopline } = await import('../src/pages/place/board/placeTop.ts');
const { facts } = await import('../src/pages/place/board/facts.ts');
type Api = ConstructorParameters<typeof BoardReading>[0];

const map = { counts: { partitions: 8 }, racks: [{ name: 'a', machines: [{ name: 'm1', brokers: [{ id: 1, lost: false }] }] }] };
const fake = (more: object = {}) => ({
  map: async () => ({ ...map }),
  issues: async () => ({ items: [] }),
  brokerLot: async (_c: string, by: string) => ({ by, measures: [], odd: [] }),
  exposureAll: async () => ({ brokers: [] }),
  grid: async () => ({ rows: [{ key: '1', cells: [1] }] }),
  ...more,
}) as unknown as Api;
const reading = async (r: InstanceType<typeof BoardReading>, at?: number) => {
  const stop = r.watch('c', at, { win: null, axis: 'flow' });
  await r.poll.settled;
  stop();
};

test('a reading given up after its delay drops the map of another date, and says so live', async (t) => {
  let hang = false;
  const r = new BoardReading(fake({
    map: (_c: string, _at: number | undefined, signal: AbortSignal) =>
      hang ? new Promise((_, no) => signal.addEventListener('abort', () => no(new Error('aborted')))) : Promise.resolve({ ...map }),
  }));
  await reading(r);
  hang = true;
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const [at, kept] of [[undefined, true], [7, false]] as const) {
    const stop = r.watch('c', at, { win: null, axis: 'flow' });
    t.mock.timers.tick(60_000);
    await r.poll.settled;
    stop();
    assert.equal(!!r.map, kept);
    assert.equal(r.lost, true);
    assert.equal(r.exposure, null);
  }
});

test('the columns of the former date are not kept when one of the new date fails', async () => {
  let fail = false;
  const r = new BoardReading(fake({ grid: async () => { if (fail) throw new Error('x'); return { rows: [] }; } }));
  await reading(r);
  assert.ok(r.grids!.memory);
  fail = true;
  await reading(r, 7);
  assert.equal(r.grids!.memory, null);
  assert.equal(r.grids!.leaders, null);
});

test('the date drawn is known; the hour of the rates kept when they fail', async () => {
  let fail = false;
  const r = new BoardReading(fake({ brokerLot: async (_c: string, by: string) => { if (fail) throw new Error('x'); return { by, measures: [], odd: [] }; } }));
  await reading(r);
  assert.equal(r.date, undefined);
  const at = r.lotAt;
  assert.ok(at);
  fail = true;
  await reading(r);
  assert.equal(r.lotAt, at);
  const stop = r.watch('c', 7, { win: null, axis: 'flow' });
  assert.notEqual(r.date, 7, 'the former map is still drawn');
  await r.poll.settled;
  stop();
  assert.equal(r.date, 7);
  assert.equal(r.lotAt, null);
});

const said = (key: string, vars: Record<string, string | number> = {}) => [key.slice(3), ...Object.values(vars)].join('|');
const words = { t: said, tn: (key: string, n: number, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars) };
const counts = { brokers: 3, topics: 13, partitions: 189, replicas: 567, offline: 0, under_replicated: 0, under_min_isr: 0, groups: 4 };
const cell = (value: number) => ({ value, estimated: false, uneven: false });
const rack = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: [1, 2, 3].map((id) => ({ id, lost: false, replicas: 6, out_of_isr: 0, leaders: 2, disk_total: 100, disk_usable: 60 })) }] }] };
const lot = { broker: { measures: [{ id: 'bytes_in', median: 10 }], brokers: [1, 2, 3].map((id) => ({ id, cells: { bytes_in: cell(10), bytes_out: cell(20) } })) } };
const read = facts(rack as never, lot as never);
const input = { facts: read, counts, messages: 100, narrow: false, words };
const place = { facts: read, kind: 'rack' as const, name: 'a', counts, words };

test('a map of another date says it is being read, with no figure', () => {
  const top = pending(topline(input), words.t);
  assert.deepEqual([top.verdict.niveau, top.verdict.nom, top.about], ['mute', 'reading', undefined]);
  assert.ok(top.items.every((i) => i.valeur === '–' && i.indisponible && !/\d/.test(i.libelle)));
});

test('rates not read again: said with their hour, never green', () => {
  for (const top of [topline({ ...input, ratesOld: { at: 0 } }), placeTopline({ ...place, ratesOld: { at: 0 } })!]) {
    assert.deepEqual([top.verdict.niveau, top.verdict.nom], ['warn', 'ratesNotRead']);
    assert.match(top.verdict.texte, /^ratesOf\|00:00 ; /);
  }
  assert.equal(topline({ ...input, counts: { ...counts, offline: 1 }, ratesOld: { at: 0 } }).verdict.niveau, 'bad');
});

test('an incomplete reading: the partitions are a floor, never all up to date', () => {
  const [first] = topline({ ...input, incomplete: 'partial' }).items;
  assert.match(first.valeur, /^atLeast\|topics/);
  assert.match(first.libelle, /^atLeast\|partitions/);
});

test('a rack or a machine says the quorum lost and the reading incomplete, as the map does', () => {
  const judged = (more: object) => placeTopline({ ...place, ...more })!.verdict;
  assert.deepEqual([judged({ quorum: 'lost' }).niveau, judged({ quorum: 'lost' }).nom], ['bad', 'lost']);
  assert.deepEqual([judged({ incomplete: 'partial' }).niveau, judged({ incomplete: 'partial' }).nom], ['warn', 'partial']);
});

test('a first reading of a host with a reading failed is not a green one', async () => {
  const hostApi = {
    broker: async () => ({ id: 1, log_dirs: [] }),
    hostMetrics: async () => ({ items: [] }),
    grid: async () => { throw new Error('x'); },
    brokerLot: async () => ({ by: 'machine', measures: [] }),
  };
  const { api } = await import(API);
  const { healthApi } = await import(API);
  Object.assign(api, hostApi);
  Object.assign(healthApi, { disks: async () => ({ items: [] }) });
  const { read: host } = await import('../src/pages/health/machine/read.ts');
  const asked = { cluster: 'c', host: 'm', ids: [1], agent: true, at: undefined, win: null };
  const signal = new AbortController().signal;
  const first = await host(asked, null, signal);
  assert.equal(first.partial, true);
  assert.equal((await host(asked, first, signal)).partial, true);
  Object.assign(api, { grid: async () => null });
  assert.equal((await host(asked, first, signal)).partial, false);
});
