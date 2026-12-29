// The detail of each place of the path of a write and the bands in time, on every case of `writesCase` (broker 3): `npm run test:unit`.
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
const steps = await import('../src/pages/health/broker/writeSteps.ts');
const bands = await import('../src/pages/health/broker/writeBands.ts');
const { fr } = await import('../src/lib/i18n/writes.ts');
const { CASES, ONE, writesCase } = await import('../e2e/writes-cases.ts');

const CAT = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), CAT[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars: Record<string, string | number> = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const AT = Date.UTC(2026, 11, 28, 13, 5);
const flat = (s: string) => s.replaceAll('\u00a0', ' ');

test('every place of every case says its detail without a hole or a 0 that is not known', () => {
  for (const kind of CASES) {
    const w = writesCase(kind, AT);
    const b = w.brokers!.find((x) => x.id === ONE)!;
    for (const place of steps.PLACES) {
      const d = steps.stepDetail(place, b, w, words, AT);
      assert.ok(d.title && !d.title.startsWith('?'), `${kind}/${place}`);
      for (const r of d.rows) assert.ok(!r.label.startsWith('?') && !r.value.includes('NaN') && !r.value.includes('undefined'), `${kind}/${place}/${r.id}: ${r.value}`);
    }
    assert.ok(steps.PLACES.includes(steps.defaultPlace(b)));
  }
});

test('the copies of broker 3 wait for broker 5: who, since when, its time at home, the others, the partitions, acks', () => {
  const w = writesCase('slow', AT);
  const b = w.brokers!.find((x) => x.id === 3)!;
  assert.equal(steps.defaultPlace(b), 'copies');
  const rows = Object.fromEntries(steps.stepDetail('copies', b, w, words, AT).rows.map((r) => [r.id, r]));
  assert.equal(rows.waits.value, 'broker 5');
  assert.equal(rows.waits.tone, 'warn');
  assert.equal(flat(rows.home.value), '25 ms');
  assert.equal(rows.home.tone, 'warn');
  assert.match(flat(rows.others.value), /< 1 ms/);
  assert.match(rows.partitions.value, /^\d+ sur \d+$/);
  assert.equal(rows.producers.value, 'acks=all');
  assert.ok(rows.since);
  const five = w.brokers!.find((x) => x.id === 5)!;
  assert.equal(steps.defaultPlace(five), 'leader');
  assert.equal(steps.stepDetail('leader', five, w, words, AT).resources, true);
});

test('acks=1: the copies are not waited for, and nothing else is said of them', () => {
  const w = writesCase('leader', AT);
  const b = w.brokers!.find((x) => x.id === ONE)!;
  const d = steps.stepDetail('copies', b, w, words, AT);
  assert.deepEqual(d.rows.map((r) => r.id), ['producers']);
  assert.match(flat(d.rows[0].value), /acks=1/);
});

test('the queue, the response and the producers', () => {
  const w = writesCase('queue', AT);
  const b = w.brokers!.find((x) => x.id === ONE)!;
  const q = steps.stepDetail('queue', b, w, words, AT).rows.map((r) => r.id);
  assert.deepEqual(q, ['queued', 'places', 'threads', 'busy', 'cpu']);
  assert.deepEqual(steps.stepDetail('response', b, w, words, AT).rows.map((r) => r.id), ['threads', 'busy', 'cpu']);
  assert.deepEqual(steps.stepDetail('network', b, w, words, AT).rows.map((r) => r.id), ['threads', 'busy']);
  assert.deepEqual(steps.stepDetail('producers', b, w, words, AT).rows.map((r) => r.id), ['oneLot', 'lots', 'throttled']);
  const un = writesCase('queueUnknown', AT).brokers!.find((x) => x.id === ONE)!;
  assert.ok(!steps.stepDetail('queue', un, writesCase('queueUnknown', AT), words, AT).rows.some((r) => r.id === 'cpu'));
});

// A grid of the metrics of one broker on 4 columns.
const grid = (rows: Record<string, (number | null)[]>) => ({ from: 0, step: 1, cols: 4, rows: Object.entries(rows).map(([k, cells]) => ({ key: `3|${k}`, cells })) }) as never;
const span = { from: 0, step: 1000, n: 4 };

test('the bands: the steps stacked, a hole is not 0, amber from `since`', () => {
  const b = { id: 3, state: 'slow', step: 'copies', since: 2000, mean_ms: 40, steps: { copies: 39 } } as never;
  const g = grid({ produce_queue_ms: [1, 1, 1, 1], produce_local_ms: [1, 1, 1, null], produce_remote_ms: [1, 1, 30, 30], produce_response_queue_ms: [0, 0, 0, 0], produce_send_ms: [0, 0, 0, 0], request_handler_idle: [0.9, 0.9, 0.1, 0.1] });
  const m = bands.bandsOf(g, b, span);
  assert.equal(m.steps, true);
  assert.equal(m.since, 2);
  assert.equal(m.lines.cols[2]!.total, 32);
  // The column where the leader is not measured stacks nothing for it.
  assert.equal(m.lines.cols[3]!.steps.leader, null);
  assert.equal(m.threads, true);
  assert.equal(m.requests[2], 0.9);
  assert.equal(m.network.every((v) => v === null), true);
  assert.equal(m.lots.every((v) => v === null), true);
  assert.equal(m.scale, 60);
  const none = bands.bandsOf(null, b, span);
  assert.equal(none.steps, false);
  assert.equal(none.threads, false);
  assert.equal(bands.bandsOf(g, { ...b, state: 'ok' } as never, span).since, null);
});

test('the copies of a broker under the limit that waits: the broker it waits for, not in amber', () => {
  const b = { id: 2, state: 'ok', mean_ms: 15, usual_ms: 2, waits_for: 5, steps: { queue: 0.5, leader: 1, copies: 13, response: 0.5 }, followers: [{ broker: 5, partitions: 3 }, { broker: 6, partitions: 3 }] } as never as import('../src/lib/api/writes.ts').WriteBroker;
  const w = { at: AT, live: true, state: 'slow', brokers: [b, { id: 5, state: 'slow', steps: { leader: 25 } }, { id: 6, state: 'ok', steps: { leader: 0.4 } }] } as never as import('../src/lib/api/writes.ts').Writes;
  const rows = Object.fromEntries(steps.stepDetail('copies', b, w, words, AT).rows.map((r) => [r.id, r]));
  assert.equal(rows.waits.value, 'broker 5');
  assert.equal(rows.waits.tone, undefined);
  assert.equal(rows.home.tone, undefined);
  const lots = (n: number) => steps.stepDetail('producers', { id: 2, state: 'ok', lots: n } as never, w, words, AT).rows.find((r) => r.id === 'lots')!.value;
  assert.equal(flat(lots(0.4)), '0,4 lot/s');
  assert.equal(flat(lots(9.96)), '10 lots/s');
  const quota = (advice?: unknown) => steps.stepDetail('producers', { id: 2, state: 'ok', throttle_ms: 5, advice } as never, w, words, AT).rows.find((r) => r.id === 'throttled')!.tone;
  assert.equal(quota(), undefined);
  assert.equal(quota({ code: 'quota', broker: 2 }), 'warn');
});
