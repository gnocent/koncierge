// What the column of the Events screen says of what is chosen: `npm run test:unit`.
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
const { detailOf } = await import('../src/pages/events/detail.ts');

const words = { t: (k: string, p?: Record<string, unknown>) => (p ? `${k} ${Object.values(p).join(' ')}` : k), tn: (k: string, n: number) => `${k} ${n}`, tk: (k: string) => k } as unknown as Parameters<typeof detailOf>[3];
const answer = (more: object) => ({ alerts: [], operations: [], ...more }) as unknown as Parameters<typeof detailOf>[0];
const value = (d: ReturnType<typeof detailOf>, label: string) => (d && d !== 'gone' ? d.rows.find((r) => r.label === label)?.value : undefined);

test('the cause by default, its cut count told as a floor', () => {
  const a = answer({ moment: { at: 1000, from: 0, to: 9000, kind: 'brokers', brokers: [7], alerts: 2, episodes: [1], still_open: 1, partitions: 44, leaders: 12, groups: ['a', 'b', 'c', 'd', 'e', 'f'], groups_total: 9, at_least: true } });
  const d = detailOf(a, undefined, 9000, words);
  assert.ok(d && d !== 'gone' && d.of === 'cause' && d.broker === 7 && d.title === 'broker 7');
  assert.equal(value(d, 'evb.detail.partitions'), 'evb.tall.atLeast 44');
  assert.equal(value(d, 'evb.detail.leaders'), 'evb.tall.atLeast 12');
  assert.equal(value(d, 'evb.detail.groups'), 'a, b, c, d, e evb.tall.others 4');
  assert.equal(value(d, 'evb.detail.still'), 'evb.detail.of 1 3');
});

test('nothing chosen and no cause; a choice out of the period', () => {
  assert.equal(detailOf(answer({ moment: { from: 0, to: 9 } }), undefined, 9, words), null);
  assert.equal(detailOf(answer({}), 'alert:5', 9, words), 'gone');
  assert.equal(detailOf(answer({}), 'gesture:5', 9, words), 'gone');
});

test('a gesture seen only as a change keeps its address in the journal', () => {
  const d = detailOf(answer({ gestures: { items: [{ id: 0, change_id: 'x1', ts: 5, actor: 'ops', action: 'a' }] } }), 'gesture:x1', 9, words);
  assert.ok(d && d !== 'gone' && d.of === 'gesture' && d.entry === 'c:x1');
});

test('who was told is said by the names of the channels, once each, never by their identifiers', () => {
  const d = detailOf(answer({ moment: { at: 5, from: 0, to: 9, kind: 'alert', alerts: 1, channels: ['mail', 'team:sales:mail', 'team:sales:webhook'] } }), undefined, 9000, words);
  const told = (d as Exclude<typeof d, 'gone' | null>).rows.find((r) => r.label === 'evb.detail.notified');
  assert.equal(told?.value, 'chan.name.mail, sales');
});
