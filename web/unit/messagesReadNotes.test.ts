// What a reading says above its list: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Input } from '../src/pages/messages/read/notes.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { notesOf, searchesHidden } = await import('../src/pages/messages/read/notes.ts');

const t = ((k: string) => k) as never;
const base: Input = { bounded: false, filtered: false, page: null, log: [{ partition: 0, start: 7, end: 9, groups: [{ group: 'g', offset: 8, lag: 1 }] }] as never, masking: null, user: 'u', words: { t, tn: t } };
const ids = (more: Partial<Input>) => notesOf({ ...base, ...more }).map((n) => n.testid);
const page = (offsets: number[], more = {}) => ({ items: offsets.map((offset) => ({ offset })), ...more }) as never;

test('the partition where the consumer group waits the longest is said, only there', () => {
  assert.deepEqual(ids({ group: 'g', partition: 0 }), ['messages-why']);
  assert.deepEqual(ids({ group: 'g', partition: 1 }), []);
});

test('an offset gone, values that are not JSON and the start of the log', () => {
  assert.deepEqual(ids({ partition: 0, askedFrom: 3, page: page([8, 7], { not_json: 1 }) }), ['messages-gone', 'messages-not-json']);
  assert.deepEqual(ids({ partition: 0, askedFrom: 7, page: page([7]) }), []);
  assert.deepEqual(ids({ partition: 0, bounded: true, page: page([]) }), ['messages-log-start']);
});

test('the masking says what is shown in the clear, and what is not searched', () => {
  const masking = (unmasked: boolean) => ({ rules: [{ method: 'partial', category: 'pii' }], unmasked, exempt_by: unmasked ? 'user' : null }) as never;
  assert.deepEqual(ids({ masking: masking(true) }), ['masking-clear']);
  assert.deepEqual(ids({ masking: masking(false), filtered: true, page: page([]) }), ['masking-banner', 'masking-no-match']);
});

test('the masking explains an empty reading only when a condition looks into what a rule hides', () => {
  const rules = [{ field: 'value.customer.email' }, { field: 'key' }, { field: 'headers.x-user' }] as never;
  assert.equal(searchesHidden(rules, { field: 'customer.email=x' }), true);
  assert.equal(searchesHidden(rules, { field: 'customer.name=x' }), false);
  assert.equal(searchesHidden(rules, { key: 'x' }), true);
  assert.equal(searchesHidden(rules, { header: 'x-trace-id=x' }), false);
  assert.equal(searchesHidden(rules, { header: 'x-user=x' }), true);
  assert.equal(searchesHidden(rules, { value: 'x' }), true);
});

test('messages merged by date say it, and holes in the last offsets are counted', () => {
  const two = { items: [{ offset: 3, partition: 0 }, { offset: 9, partition: 1 }], last: { offsets: 5 }, stopped: 'end' } as never;
  assert.deepEqual(ids({ merged: true, page: two }), ['messages-order', 'messages-last-note']);
  assert.deepEqual(ids({ page: page([8, 7], { last: { offsets: 2 } }) }), []);
});

test('a reading stopped by its bytes says that a higher cap changes nothing', () => {
  assert.deepEqual(ids({ partition: 0, page: page([7], { stopped: 'bytes' }) }), ['messages-budget']);
  assert.deepEqual(ids({ partition: 0, page: page([7], { stopped: 'limit' }) }), []);
});

test('an offset is said removed only when it is before the start of the log: compaction is not retention', () => {
  const log = [{ partition: 0, start: 0, end: 200, groups: [] }] as never;
  assert.deepEqual(ids({ partition: 0, askedFrom: 100, log, page: page([105]) }), []);
});
