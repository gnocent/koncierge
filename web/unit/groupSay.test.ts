// The figures and the hours of the tabs of a consumer group. `npm run test:unit`.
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
const { about, between, count, DASH, fine, firstMeasure, hoursRead, kilo, list, onward, part, per, span, stretch, when } = await import('../src/lib/groupSay.ts');

const plain = (s: string) => s.replace(/[\u202f\u00a0]/g, ' ');

test('what is not measured is a dash, a real zero is a zero', () => {
  for (const say of [per, count, kilo, fine]) {
    assert.equal(say(null), DASH);
    assert.equal(say(undefined), DASH);
    assert.equal(say(0), '0');
  }
  assert.equal(part(null, 10), DASH);
  assert.equal(part(3, 0), DASH);
  assert.equal(between([null, undefined], String), DASH);
});

test('a period is named by its hours, or its days', () => {
  assert.deepEqual([86_340, 86_400, 86_640, 7320, 3540, 3 * 86_400 - 60].map(about), ['24 h', '24 h', '24 h', '2 h', '1 h', '3 j']);
  assert.deepEqual([span(86_400), span(90_000), span(10 * 86_400)].map((s) => s.replace(/\s/g, ' ')), ['1 j', '1 j 1 h', '10 j']);
  assert.equal(about(5400), span(5400));
  assert.equal(about(600), span(600));
});

test('a series says the hours it was collected for, not those of its columns', () => {
  const day = { from: 0, cols: 96, step: 900 }, now = 86_400_000;
  assert.equal(hoursRead(day, undefined, now), 24);
  assert.equal(hoursRead(day, 0, now), 24);
  assert.equal(hoursRead(day, now - 7_200_000, now), 2);
  assert.equal(about(hoursRead(day, now - 180_000, now) * 3600), span(180));
});

test('a disk over its limit from the first measure: since that day when it is less than a week old, more than a week else', () => {
  const now = Date.UTC(2026, 11, 26);
  assert.equal(firstMeasure(now - 60_000, now), now - 60_000);
  assert.equal(firstMeasure(now - 8 * 86_400_000, now), null);
  assert.equal(firstMeasure(undefined, now), null);
});

test('a period that holds in a minute is an hour, not « de 06:00 à 06:00 »', () => {
  const now = Date.UTC(2026, 11, 26, 7) / 1000, six = now - 3600;
  assert.equal(stretch(six, six + 30, now), 'à 06:00');
  assert.equal(stretch(six, six + 60, now), 'de 06:00 à 06:01');
  assert.equal(stretch(six - 86_400, six - 86_370, now), 'le 25/12 à 06:00');
});

test('« à partir » is followed by an hour, or by a day and an hour', () => {
  const now = Date.UTC(2026, 11, 26, 5) / 1000;
  assert.equal(onward(now + 3600, now), 'de 06:00');
  assert.equal(onward(now + 86_400, now), 'du 27/12 à 05:00');
});

test('a rate keeps one decimal under a hundred, as those beside it', () => {
  assert.equal(per(4.26), '4,3');
  assert.equal(per(4.26, 640), '4');
  assert.equal(plain(per(1840.4)), '1 840');
});

test('a count written short, and the figure of a crest', () => {
  assert.equal(plain(kilo(9800)), '9 800');
  assert.equal(kilo(41_230), '41 k');
  assert.equal(kilo(1_240_000), '1,2 M');
  assert.equal(kilo(12_400_000), '12 M');
  assert.equal(kilo(3_090_000_000), '3,1 Md');
  assert.equal(kilo(999_800_000), '1 Md');
  assert.equal(plain(fine(19_410)), '19 410');
  assert.equal(fine(1_818_000), '1,82 M');
});

test('a part that is not nothing never reads 0 %', () => {
  assert.equal(part(1, 1000), '< 1 %');
  assert.equal(part(0, 1000), '0 %');
  assert.equal(part(49, 100), '49 %');
});

test('a range: one figure when both are written the same way', () => {
  assert.equal(between([2.4, 5.3, null], (v) => per(v)), '2,4 à 5,3');
  assert.equal(between([1, 2], String), '1 ou 2');
  assert.equal(between([3, 3], String), '3');
  assert.equal(between([2.41, 2.44], (v) => per(v)), '2,4');
  assert.equal(list(['p0', 'p5', 'p7']), 'p0, p5 et p7');
});

test('the hour alone today, the date before it on another day', () => {
  const now = Date.UTC(2026, 11, 23, 12) / 1000;
  assert.equal(when(now - 3600, now), '11:00');
  assert.equal(when(now - 3 * 86400, now), 'le 20/12 à 12:00');
});

test('the billion is « bn » in English', async () => {
  const { prefs } = (await import(PREFS)) as { prefs: { lang: string } };
  prefs.lang = 'en';
  assert.equal(kilo(3_090_000_000), '3.1 bn');
  prefs.lang = 'fr';
});

test('a period in a sentence says its day once, and never « de le »', () => {
  const at = (d: number, h: number, m: number) => Date.UTC(2026, 11, d, h, m) / 1000;
  const now = at(26, 3, 0);
  assert.equal(plain(stretch(at(26, 1, 0), at(26, 2, 30), now)), 'de 01:00 à 02:30');
  assert.equal(plain(stretch(at(25, 18, 43), at(25, 21, 58), now)), 'le 25/12 de 18:43 à 21:58');
  assert.equal(plain(stretch(at(25, 23, 10), at(26, 1, 0), now)), 'du 25/12 à 23:10 au 26/12 à 01:00');
});
