// The rows of the table of the settings of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Setting, SettingsFacts } from '../src/pages/topic/settings/facts.ts';
import type { Words } from '../src/pages/topic/settings/top.ts';

const PREFS = "data:text/javascript,export const prefs = globalThis.prefsOfTest ??= { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { settingRows } = await import('../src/pages/topic/settings/table.ts');

const words = { t: (k: string) => k, tn: (k: string) => k } as unknown as Words;
const set = (key: string, mine: boolean, over: Partial<Setting> = {}) => ({ key, value: '1', source: '', mine, same: false, origin: mine ? 'topic' : 'kafka', ok: true, level: null, ...over }) as Setting;
const settings = [
  set('retention.bytes', true, { ok: false, level: 'warn', default: { name: 'log.retention.bytes', value: '-1', source: '' } }),
  set('segment.bytes', true, { same: true }),
  set('x.unjudged', false, { ok: null }),
];
const facts = { settings, mine: settings.slice(0, 2), rest: settings.slice(2), partitions: [] } as unknown as SettingsFacts;
const rows = (over: { only?: 'set' | 'default'; q?: string } = {}) => settingRows({ facts, words, ...over });

test('the order of the facts, a default only when known, strong when it leaves it', () => {
  assert.deepEqual(rows().map((r) => r.key), ['retention.bytes', 'segment.bytes', 'x.unjudged']);
  assert.deepEqual(rows().map((r) => r.def), ['-1', '–', '–']);
  assert.deepEqual(rows().map((r) => r.strong), [true, false, false]);
  assert.deepEqual(rows().map((r) => r.ok), [false, true, null]);
  assert.equal(rows()[2].says, '');
});

test('one side, then a search on the name, whatever its case', () => {
  assert.deepEqual(rows({ only: 'default' }).map((r) => r.key), ['x.unjudged']);
  assert.deepEqual(rows({ only: 'set', q: ' SEGMENT ' }).map((r) => r.key), ['segment.bytes']);
  assert.deepEqual(rows({ q: 'nothing' }), []);
});
