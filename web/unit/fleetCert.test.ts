// What the fleet says of its certificates: the end of the first one. `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Issue } from '../src/lib/api/home.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { point } = await import('../src/pages/fleet/says.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key, ...Object.values(vars)].join('|');
const words = { t: said, tn: (key: string, n: number, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars), title: () => '' };
const DAY = 86_400_000;
const NOW = 1_800_000_000_000;
const cert = (ends: number[]) => ({ kind: 'cert_expiring', total: ends.length, items: ends.map((e, i) => ({ name: `c${i}`, not_after: e })) }) as unknown as Issue;

test('the first end of the certificates is said in days', () => {
  assert.equal(point(cert([NOW + 12 * DAY + 3_600_000, NOW + 20 * DAY]), words, NOW).text, 'park.point.cert_expiring.soon.other|2|12 j');
  assert.equal(point(cert([NOW + 12 * DAY]), words, NOW).text, 'park.point.cert_expiring.soon.one|1|12 j');
});

test('a certificate that has ended is said so', () => {
  assert.equal(point(cert([NOW - 3 * DAY, NOW + DAY]), words, NOW).text, 'park.point.cert_expiring.ended.other|2|3 j');
});

test('without an end, the count alone', () => {
  assert.equal(point({ kind: 'cert_expiring', total: 2 } as unknown as Issue, words, NOW).text, 'park.point.cert_expiring.other|2');
});
