// The units of the sizes follow the language: octets in French, bytes in English. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => (specifier.endsWith('/prefs.svelte') ? { url: PREFS, shortCircuit: true } : next(specifier, context)),
});
const { byteUnit, bytes, bytesFit, sinceSaid, fullRate } = await import('../src/lib/format.ts');
const { prefs } = (await import(PREFS)) as { prefs: { lang: string } };

// 9,95 KiB, and what rounds to it.
const NINE = 10189;

test('French writes octets, with its comma', () => {
  prefs.lang = 'fr';
  assert.deepEqual([0, 1023, 1024, NINE, 1.5 * 1024 ** 2, 1024 ** 3, 1024 ** 4, 1024 ** 5].map(bytes), ['0 o', `${(1023).toLocaleString('fr-FR')} o`, '1 Kio', '10 Kio', '1,5 Mio', '1 Gio', '1 Tio', '1 Pio']);
  assert.equal(bytes(-1), '—');
  assert.equal(bytes(undefined), '—');
  assert.equal(byteUnit(2), 'Mio');
});

test('less than an octet is never written as nothing', () => {
  prefs.lang = 'fr';
  assert.deepEqual([bytes(0.4), bytes(0.5), bytes(0)], ['< 1 o', '1 o', '0 o']);
});

test('a series of figures is written in one unit of the language, chosen at each call', () => {
  prefs.lang = 'fr';
  const fit = bytesFit([NINE, 0, undefined], '/s');
  assert.deepEqual([fit(NINE), fit(0), fit(1), fit(-1)], ['9,95 Kio/s', '0 Kio/s', '< 0,01 Kio/s', '—']);
  prefs.lang = 'en';
  assert.deepEqual([fit(NINE), fit(0)], ['9.95 KiB/s', '0 KiB/s']);
});

test('the language changed during the page changes the units', () => {
  prefs.lang = 'fr';
  assert.equal(bytes(1536), '1,5 Kio');
  prefs.lang = 'en';
  assert.deepEqual([bytes(0), bytes(1023), bytes(1536), byteUnit(2)], ['0 B', '1,023 B', '1.5 KiB', 'MiB']);
});

test('a date inside a sentence has its words, the day of the view the hour alone', () => {
  const at = Date.UTC(2026, 11, 23, 23, 25);
  const dated = (day: string, time: string) => `le ${day} à ${time}`;
  assert.equal(sinceSaid(at, Date.UTC(2026, 11, 24, 8), dated), 'le 23/12 à 23:25');
  assert.equal(sinceSaid(at, Date.UTC(2026, 11, 23, 23, 50), dated), '23:25');
});

test('a rate in full: the digits of a large one, the decimal of a small one, which is not 0', () => {
  prefs.lang = 'fr';
  const said = (n: number) => fullRate(n).replace(/[\u00a0\u202f]/g, ' ');
  assert.deepEqual([0, 0.02, 0.3, 4.24, 12.4, 12345.6].map(said), ['0', '< 0,1', '0,3', '4,2', '12', '12 346']);
});
