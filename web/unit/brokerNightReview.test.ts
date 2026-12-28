// What the night's review found on the screens of a broker: `npm run test:unit`.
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
const restarts = await import('../src/pages/broker/restarts/top.ts');
const { steps } = await import('../src/pages/broker/restarts/steps.ts');
const settings = await import('../src/pages/broker/settings/top.ts');
const past = await import('../src/pages/broker/past/top.ts');
const table = await import('../src/pages/broker/restarts/table.ts');

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, reason: (c: string) => c, num: String, short: String, duration: String, since: String, clock: String, date: String } as never;
const ready = { unit: '3', kind: 'broker', brokers: [3], at: 9, ready: { verdict: 'yes', reasons: [], quorum: 'kept', counts: { partitions: 5, leaders: 2, under_min: 2 } }, groups: 1, unread: 7 } as never;
const runs = { at: 9, live: true, state: 'live', from: 1, items: [] } as never;

test('restarts that no longer answer: the hour of the reading, no yes, no gesture', () => {
  const top = restarts.topline({ id: 3, by: 'broker', ready, runs, failed: true, lost: false, stale: '05:00', words })!;
  assert.equal(top.verdict.niveau, 'mute');
  assert.match(top.verdict.nom, /brst\.top\.stale .*05:00/);
  assert.ok(top.items.every((i) => !i.niveau));
  const got = steps({ id: 3, by: 'broker', ready, runs, away: { at: 9, demotions: [] } as never, lost: false, shut: 'sans réponse', words });
  assert.equal(got.cards[0].acts.find((a) => a.kind === 'remove')?.off, 'sans réponse');
});

test('settings that no longer answer: the hour of the reading, never « set like the others »', () => {
  const s = { at: 9, live: true, read_at: 8, counts: { same: 3 }, complete: true, settings: [] } as never;
  const gaps = { at: 9, live: true, tracked: 30, brokers: 3, compared: [1, 2, 3], gaps: [] } as never;
  const top = settings.topline({ id: 3, settings: s, gaps, failed: true, stale: '05:00', words })!;
  assert.equal(top.verdict.niveau, 'mute');
  assert.match(top.verdict.nom, /bset\.top\.stale .*05:00/);
});

test('a broker of the map that was not compared is said, and it is not green', () => {
  const s = { at: 9, live: true, read_at: 8, counts: { same: 3 }, complete: true, settings: [] } as never;
  const gaps = { at: 9, live: true, tracked: 30, brokers: 5, compared: [1, 2, 3, 4, 6], gaps: [] } as never;
  const top = settings.topline({ id: 3, settings: s, gaps, failed: false, onMap: [1, 2, 3, 4, 5, 6], words })!;
  assert.equal(top.verdict.niveau, 'note');
  assert.match(top.verdict.texte!, /bset\.top\.brokerUnread .*"1"/);
  const alone = { at: 9, live: true, tracked: 30, brokers: 1, compared: [3], gaps: [] } as never;
  assert.doesNotMatch(settings.topline({ id: 3, settings: s, gaps: alone, failed: false, onMap: [3, 5], words })!.verdict.nom, /alone/);
});

test('history: a reading cut after a first one is old', () => {
  assert.equal(past.staleOf(null, false, 100), null);
  assert.equal(past.staleOf(null, true, 100), 100);
  assert.equal(past.staleOf(50, true, 100), 50);
});

const ok = (value: unknown): PromiseSettledResult<unknown> => ({ status: 'fulfilled', value });
const ko: PromiseSettledResult<unknown> = { status: 'rejected', reason: new Error('x') };

test('history: every reading kept from before is old, the copy, the lot and the issues too', () => {
  for (const name of ['copy', 'lot', 'issues']) {
    const got = past.keepRead({ changes: ok(1), [name]: ko }, { [name]: 'avant' }, { [name]: 40 }, 100);
    assert.equal(got.stale, 40);
    assert.equal(got.values[name], 'avant');
  }
});

test('history: a reading that failed with nothing kept is named', () => {
  const got = past.keepRead({ changes: ok(1), leaders: ko, chronicle: ko }, null, {}, 100);
  assert.deepEqual(got.unread, ['leaders', 'chronicle']);
  assert.equal(got.values.leaders, null);
  const h = 3_600_000;
  const top = past.topline({
    changes: { changes: [], total: 0, counts: {}, window: {} } as never, from: 0, to: 24 * h, lost: null, written: 1, read: 1, estimated: false,
    leaders: { was: 1, now: 1, most: 1 }, replicas: { was: 1, now: 1, most: 1 }, isr: { was: 0, now: 0, most: 0 }, disk: { was: 0.1, now: 0.1, most: 0.1 },
    size: 1, dir: null, limits: { warn: 0.8, bad: 0.9 }, words, unread: true,
  });
  assert.notEqual(top.verdict.niveau, 'ok');
});

test('table of an absence: a minimum not read is not « none »', () => {
  assert.equal(table.underMinCell(0, 3, 'aucun', String), '—');
  assert.equal(table.underMinCell(0, undefined, 'aucun', String), 'aucun');
  assert.equal(table.underMinCell(2, 3, 'aucun', String), '2');
});
