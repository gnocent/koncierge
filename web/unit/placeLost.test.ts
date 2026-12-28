// What the physical view no longer says when a reading is missing, old or of the past: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
const API = "data:text/javascript,export const api = globalThis.fakeApi ??= {}; export class ApiError extends Error {}";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (/\/api(\.ts)?$/.test(specifier)) return { url: API, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
Object.assign(globalThis, { $state: Object.assign((v: unknown) => v, { raw: (v: unknown) => v }) });
const fake = ((globalThis as { fakeApi?: Record<string, unknown> }).fakeApi ??= {});
const { BoardReading } = await import('../src/pages/place/board/read.svelte.ts');
const { Reading } = await import('../src/lib/reading.svelte.ts');
const { placeTopline } = await import('../src/pages/place/board/placeTop.ts');
const { topline, unreadOf } = await import('../src/pages/place/map/top.ts');
const { facts } = await import('../src/pages/place/board/facts.ts');

const words = { t: (k: string, v: object = {}) => [k, ...Object.values(v)].join('|'), tn: (k: string, n: number, v: object = {}) => [`${k}.${n <= 1 ? 'one' : 'other'}`, ...Object.values(v)].join('|') };
const cell = (value: number) => ({ value, estimated: false, uneven: false });
const read = { bytes_in: cell(10), bytes_out: cell(20) };
type B = { map?: object; cells?: object };
const broker = (b: B, i: number) => ({ id: i + 1, lost: false, replicas: 6, leaders: 2, followers: 4, out_of_isr: 0, disk_total: 100, disk_usable: 60, ...b.map });
function cluster(brokers: B[]) {
  const half = Math.ceil(brokers.length / 2);
  const rack = (name: string, from: number, to: number) => ({ name, machines: [{ name: `m${name}`, brokers: brokers.slice(from, to).map((b, i) => broker(b, i + from)) }] });
  const lot = { broker: { measures: [{ id: 'bytes_in', median: 10 }], brokers: brokers.map((b, i) => ({ id: i + 1, cells: b.cells ?? read })) } };
  return facts({ racks: [rack('a', 0, half), rack('b', half, brokers.length)] } as never, lot as never);
}
const counts = { brokers: 4, topics: 3, partitions: 90, offline: 0, under_replicated: 0, under_min_isr: 0, groups: 1 };
const stale: B = { map: { stale_since: 1 } };

test('a failed map and a past date leave no effect of a stop', async () => {
  let fail = false, asked = 0;
  const api = {
    map: async () => { if (fail) throw new Error('x'); return { counts, racks: [] }; },
    issues: async () => ({ items: [] }),
    brokerLot: async () => ({ measures: [], brokers: [] }),
    exposureAll: async () => (asked++, { brokers: [], racks: [], machines: [] }),
    grid: async () => ({ rows: [] }),
  };
  const r = new BoardReading(api as never);
  const once = async (at?: number) => { const stop = r.watch('c', at, { win: null, axis: 'flow' }); await r.poll.settled; stop(); };
  await once(1);
  assert.deepEqual([asked, r.exposure], [0, null]);
  await once();
  assert.equal(r.lost, false);
  assert.ok(r.exposure);
  fail = true;
  await once();
  assert.deepEqual([r.lost, r.exposure], [true, null]);
});

test('a played stop is emptied by a failed reading and by another date', async () => {
  let fail = false, hold = false;
  Object.assign(fake, {
    issues: async () => ({ items: [] }),
    map: async () => { if (hold) return new Promise(() => {}); if (fail) throw new Error('x'); return { racks: [] }; },
    exposure: async () => ({ scope: 'rack', name: 'a' }),
  });
  const r = new Reading();
  const once = async (at?: number) => { const stop = r.watch('c', at, { scope: 'rack', name: 'a' }); await r.poll.settled; stop(); };
  await once();
  assert.ok(r.exposure);
  fail = true;
  await once();
  assert.equal(r.exposure, null);
  fail = false;
  await once(1);
  assert.ok(r.exposure);
  hold = true;
  r.watch('c', undefined, { scope: 'rack', name: 'a' })();
  assert.equal(r.exposure, null);
});

test('a broker of the place not read: nothing says it may be stopped', () => {
  const input = { facts: cluster([stale, {}, {}, {}]), kind: 'rack' as const, name: 'a', counts, loss: { offline_added: 0, under_min_isr_added: 0 } as never, words };
  assert.doesNotMatch(placeTopline(input)!.verdict.texte, /canStop/);
});

test('copies missing and a broker not read come before « too few neighbours »', () => {
  const said = (brokers: B[], under: number) => topline({ facts: cluster(brokers), counts: { ...counts, under_replicated: under }, messages: null, narrow: false, words }).verdict;
  assert.equal(said([{}, {}], 9).niveau, 'warn');
  assert.equal(said([stale, {}], 0).niveau, 'mute');
});

test('a sum short of a broker is said « at least », with how many are not read', () => {
  const f = cluster([{ cells: {} }, {}, {}, {}]);
  assert.equal(unreadOf(f.brokers, 'bytes_in'), 1);
  const items = topline({ facts: f, counts, messages: 5, narrow: false, words }).items;
  for (const id of ['produced', 'read']) {
    const item = items.find((i) => i.id === id)!;
    assert.match(item.valeur, /^pb\.atLeast\|/);
    assert.match(item.libelle, /pb\.brokersUnread\.one\|1$/);
  }
});

test('a disk at 99.6 % is not said full', () => {
  const input = { facts: cluster([{ map: { disk_usable: 0.4 } }, {}, {}, {}]), kind: 'machine' as const, name: 'ma', counts, words };
  assert.equal(placeTopline(input)!.items.at(-1)!.valeur, '> 99 %');
});
