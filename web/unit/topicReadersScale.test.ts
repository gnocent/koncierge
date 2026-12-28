// Unit tests of the scale of the readers of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import { readScale } from '../src/pages/topic/readers/scale.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { keptSay, tickSay } = await import('../src/pages/topic/readers/say.ts');
const { fine, kilo, span } = await import('../src/lib/groupSay.ts');

const H = 3600, D = 86_400, x0 = 400, x1 = 1200;

test('now at the right, the oldest at the left, older is further left, marks apart', () => {
  for (const keep of [H, 36 * H, 7 * D, 90 * D, null]) {
    for (const worst of [0, 2, 57 * 60, 12 * D, 40 * D]) {
      for (const crowd of [false, true]) {
        const s = readScale({ keep, worst, crowd, x0, x1 });
        const at = `keep ${keep}, worst ${worst}, crowd ${crowd}`;
        assert.equal(s.x(0), x1, at);
        assert.ok(Math.abs(s.x(s.span) - x0) < 1e-6, at);
        assert.equal(s.x(s.span * 3), s.x(s.span), at);
        assert.ok(s.span > Math.max(keep ?? 0, worst), at);
        for (let age = 1; age < s.span; age *= 1.7) assert.ok(s.x(age) < s.x(age / 1.7), at);
        if (keep !== null) assert.ok(s.ticks.includes(keep), at);
        for (const [i, t] of s.ticks.entries()) {
          if (t !== keep) assert.ok(x1 - s.x(t) >= 60, `${at}: ${t} near now`);
          if (i) assert.ok(s.x(s.ticks[i - 1]) - s.x(t) >= 30, `${at}: ${s.ticks[i - 1]} and ${t}`);
        }
      }
    }
  }
});

test('a retention of over a year counts as none', () => {
  const long = readScale({ keep: 400 * D, worst: 0, crowd: false, x0, x1 });
  assert.equal(long.span, readScale({ keep: null, worst: 0, crowd: false, x0, x1 }).span);
  assert.ok(!long.ticks.includes(400 * D));
});

test('past the retention, the oldest keeps a margin', () => {
  assert.equal(readScale({ keep: 7 * D, worst: 12 * D, crowd: false, x0, x1 }).span, 12 * D * 1.06);
  assert.equal(readScale({ keep: 7 * D, worst: H, crowd: false, x0, x1 }).span, 7 * D * 1.02);
});

test('a whole hour is said without its minutes, a great count without its decimals', () => {
  assert.deepEqual([3600, 6 * 3600, 86_400, 60].map(tickSay), ['1 h', '6 h', span(86_400), span(60)]);
  assert.equal(keptSay(17_980_000), kilo(17_980_000));
  assert.equal(keptSay(9_123), fine(9_123));
});
