// The words of the pill of the health of Koncierge: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
const I18N = `data:text/javascript,export const t = (k, v) => k + ' ' + JSON.stringify(v ?? {}); export const tk = (k) => k; export const tn = (k, n, v) => t(k + (n <= 1 ? '.one' : '.other'), { n, ...v });`;
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (specifier === './i18n') return { url: I18N, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { summarize } = await import('../src/lib/healthText.ts');

const resources = { used_ratio: 0.4, volume_free: 60, projection_days: 9.4, projection_at_most: true, clusters: [] };
const full = (level: 'warn' | 'bad', reason: string) => summarize({ verdict: { level, code: 'resources' }, clusters: [], resources: { ...resources, reasons: [reason] } } as never);

test('a day that is an upper bound is said so in the title and in its line', () => {
  for (const [level, reason, title] of [['warn', 'projection_warn', /^kh\.title\.warn\.projection\.atmost\.other .*"n":10/], ['bad', 'projection', /^kh\.title\.bad\.projection\.atmost /]] as const) {
    const s = full(level, reason);
    assert.match(s.title, title);
    assert.match(s.lines[0], /^kh\.line\.projection\.atmost /);
  }
});

test('agents that refuse the password lack no right of Kafka', () => {
  const right = { operation: 'Authenticate', resource: 'Agent' };
  const cells = [{ source: 'agents', state: 'denied', level: 'warn', age_ms: 5000, right, rights: [right] }];
  const s = summarize({ verdict: { level: 'warn', code: 'source_denied' }, clusters: [{ id: 'a', name: 'k-a', cells }], resources } as never);
  assert.match(s.lines[0], /^kh\.line\.denied\.agents .*"cluster":"k-a"/);
});
