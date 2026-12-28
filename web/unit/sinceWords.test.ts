// « depuis » is always followed by an hour or a date, never by a length of time: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
// The modules of the application import without an extension, and read the preferences of the browser.
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { prefs } = await import(PREFS);
const { trendView } = await import('../src/lib/lagtrendText.ts');
const { proofText } = await import('../src/lib/verdict.ts');
const { aboutClock, aroundClock } = await import('../src/lib/format.ts');

const now = Date.UTC(2026, 11, 22, 17, 2);
const since = Date.UTC(2026, 11, 22, 6, 58, 17);
const dayBefore = Date.UTC(2026, 11, 21, 6, 58);
const rising = (at: number) => trendView({ state: 'catching_up', trend: 'rising', net_pct: 28, net_rate: 100, produced: 1000, read: 720, since: at } as never, now)!;
const growing = (at: number) => proofText({ code: 'lag_growing', values: { topic: 'orders', since: at }, text: '' } as never, now);
const flat = (s: string) => s.replace(/\s/g, ' ');

test('the slope and the verdict say the hour the rise began, the date before it on another day', () => {
  assert.equal(flat(rising(since).main), '+28 % depuis 06:58');
  assert.ok(rising(since).tip.endsWith(' Hausse constatée depuis 06:58.'));
  assert.equal(flat(rising(dayBefore).main), '+28 % depuis le 21/12 à 06:58');
  assert.ok(rising(dayBefore).tip.endsWith(' Hausse constatée depuis le 21/12 à 06:58.'));
  assert.equal(growing(since), 'Le retard de orders monte depuis 06:58.');
  assert.equal(growing(dayBefore), 'Le retard de orders monte depuis le 21/12 à 06:58.');
});

test('an end expected on another day says its day', () => {
  assert.equal(aroundClock(now + 3_600_000, now), 'vers 18:02');
  assert.equal(aroundClock(now + 10 * 3_600_000, now), 'vers le 23/12 à 03:02');
  assert.equal(aboutClock(now, 10 * 3_600_000), 'vers le 23/12 à 03:02');
});

test('English says « since » the hour', () => {
  prefs.lang = 'en';
  assert.match(rising(since).main, /^\+28 % since 06:58/);
  assert.match(growing(since), /^The lag of orders has been growing since 06:58/);
  prefs.lang = 'fr';
});
