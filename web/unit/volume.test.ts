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
const { andBytes, inBytes, meanOf } = await import('../src/lib/volume.ts');
const plain = (s: string | undefined) => s?.replace(/[\u00a0\u2009\u202f]/g, ' ');

test('the bytes beside a rate are its messages times their mean size, and say that they are an estimate', () => {
  assert.equal(plain(inBytes(3560, 700)), '≈ 2,4 Mio/s');
  assert.equal(plain(andBytes('3 560 msg/s', 3560, 700)), '3 560 msg/s, ≈ 2,4 Mio/s');
});

test('no bytes without a mean size, nor for a rate that is not known or that is none', () => {
  for (const [rate, mean] of [[3560, undefined], [undefined, 700], [null, 700], [0, 700]] as const) {
    assert.equal(inBytes(rate, mean), undefined);
    assert.equal(andBytes('words', rate, mean), 'words');
  }
});

test('the mean size comes from the two rates of an object, unless one of them misses a topic', () => {
  assert.equal(meanOf({ rate: 200, bytes_rate: 50_000 }), 250);
  assert.equal(meanOf({ rate: 200, bytes_rate: 50_000, bytes_partial: true }), undefined);
  assert.equal(meanOf({ rate: 0, bytes_rate: 0 }), undefined);
  assert.equal(meanOf({ rate: 200 }), undefined);
});
