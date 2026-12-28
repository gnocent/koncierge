// What a family says on an axis: `npm run test:unit`. The words are echoed: key, then values.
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
const { commonPrefix, says } = await import('../src/pages/families/says.ts');
const { familyCatch } = await import('../src/pages/families/catch.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^fboard\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars) };
const fam = (more: Partial<SaidFamily> = {}): SaidFamily => ({ name: 'a', topics: 2, partitions: 6, bytes: 1000, rate: 10, read: 5, offline: 0, topic_state: 'ok', late: 0, groups: 1, readers: [{ group: 'g', rate: 5, age_s: 600 }], ...more });

test('the lag: the unread messages, said when the family is late and not when it is on time', () => {
  const r = says(fam({ lag: 62187 }), 'lag', words);
  assert.deepEqual([r.tone, r.under, r.few], ['bad', 'says.unreadN|62 187', 'says.unreadN|62 187']);
  assert.deepEqual([says(fam({ lag: 0, readers: [{ group: 'g', rate: 5, age_s: 0 }] }), 'lag', words).few], ['']);
});

test('the other axes say one short word: the gain of the size, nothing of the rate, how many times it is read', () => {
  assert.equal(says(fam({ rate: 10, read: 19, bytes_rate: 1000 }), 'produced', words).few, '');
  assert.equal(says(fam({ rate: 10, read: 19 }), 'read', words).few, 'says.timesShort|1,9');
});

test('a growth says what it is measured over: a day, less in a cluster just followed', () => {
  const under = (more: Partial<SaidFamily>) => says(fam({ bytes: 1300, grown: 300, ...more }), 'size', words).under;
  assert.match(under({}), /\|24 h/);
  assert.match(under({ over: '19 min' }), /\|19 min/);
});

test('what is not measured never reads as good: no growth is not stable, an unknown age is not on time', () => {
  assert.equal(says(fam(), 'size', words).few, 'grownUnmeasured');
  const r = says(fam({ readers: [{ group: 'g', rate: 5 }] }), 'lag', words);
  assert.deepEqual([r.big, r.tone], ['says.unmeasured', 'm']);
});

test('at a date the bytes are not kept: the partitions, never 0 bytes nor stable', () => {
  const f = fam({ past: true, bytes: 0, grown: undefined });
  assert.equal(says(f, 'size', words).big, 'partitions.other|6');
});

test('the prefix that most names share is said once, not one that half or one name holds', () => {
  assert.equal(commonPrefix(['cdc.a', 'cdc.b', 'cdc.c', 'payments.events', '_schemas']), 'cdc.');
  assert.equal(commonPrefix(['cdc.a', 'cdc.b', 'web.c', 'web.d']), '');
  assert.equal(commonPrefix(['cdc.a']), '');
});

const { oldestOf, readsIn, relOf, trouble } = await import('../src/pages/families/says.ts');

test('the reads in trouble of a family are late from five minutes, to watch from one, else stopped: never « late » beside « none late »', () => {
  const of = (readers: SaidFamily['readers'], more: Partial<SaidFamily> = {}) => readsIn(fam({ readers, ...more }));
  assert.equal(of([{ group: 'g', age_s: 600 }]), 'late');
  assert.equal(of([], { late: 1 }), 'late');
  assert.equal(of([{ group: 'g', age_s: 75 }]), 'watched');
  assert.equal(of([{ group: 'g', age_s: 2 }, { group: 'old', age_s: 94_347, stopped: true }]), 'halted');
});

test('the age and the count of the late ones come from all the readers; a stopped one is left out beside a living one', () => {
  const r = says(fam({ oldest_age_s: 259200, live_readers: 40, late_readers: 8 }), 'lag', words);
  assert.deepEqual([r.tone, r.under], ['bad', 'says.unreadN|0']);
  assert.equal(oldestOf(fam({ readers: [{ group: 'g', age_s: 0 }, { group: 'old', age_s: 1_000_000, stopped: true }] })), 0);
  assert.equal(says(fam({ oldest_age_s: 0, age_unknown: true, readers: [{ group: 'g', age_s: 0 }] }), 'lag', words).big, 'says.unmeasured');
  // Topics not measured beside sound ones: not on time.
  assert.equal(says(fam({ states: { ok: 1, unmeasured: 34 }, readers: [{ group: 'g', age_s: 0 }] }), 'lag', words).big, 'says.unmeasured');
});

test('under the min ISR is a fault of replication, not of reading', () => {
  const f = fam({ topic_state: 'under_min_isr', states: { under_min_isr: 2 }, readers: [{ group: 'g', age_s: 3 }] });
  assert.equal(trouble(f, words), 'says.underIsr.other|2');
});

test('without a size to start from there is no share, and never stable', () => {
  const f = fam({ bytes: 500, grown: 500 });
  assert.equal(relOf(f), undefined);
  assert.match(says(f, 'size', words).few, /\+500/);
});

test('a topic left to a stopped reader gives the family its age, on the drawing as in the table', () => {
  const f = fam({ topic_state: 'abandoned', states: { abandoned: 1, ok: 1 }, oldest_age_s: 3, live_readers: 2, late_readers: 0, readers: [{ group: 'old', age_s: 1_012_501, stopped: true }, { group: 'g', age_s: 3 }] });
  assert.equal(oldestOf(f), 1_012_501);
  assert.equal(says(f, 'lag', words).tone, 'bad');
});

test('while a consumer group is stopped on unread messages, nothing says that a family is being read', () => {
  const word = (state: string, stopped: boolean, more = {}) => familyCatch(fam({ catchup: { state, ...more } as never, readers: [{ group: 'g', stopped }] as never }));
  for (const state of ['keeping_pace', 'up_to_date', 'eta']) {
    assert.equal(word(state, true, { eta_ms: 180_000 }), '', state);
    assert.notEqual(word(state, false, { eta_ms: 180_000 }), '', state);
  }
  // What stays true of a stopped one is said.
  assert.notEqual(word('never', true), '');
  assert.equal(word('stopped', true), 'arrêté');
});
