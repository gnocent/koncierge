// Every function of the table of the rights has its two texts, and no text is left without a function. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { en, fr } from '../src/lib/i18n/platform.ts';

const source = readFileSync(new URL('../../internal/selfwatch/functions.go', import.meta.url), 'utf8');
const ids = [...source.matchAll(/\{ID: "([^"]+)"/g)].map((m) => m[1]);

test('rights functions: each one has its name and its effect in French and in English', () => {
  assert.ok(ids.length > 30, `only ${ids.length} functions read in functions.go`);
  for (const [lang, cat] of Object.entries({ fr, en })) {
    const keys = Object.keys(cat).filter((k) => /^kr\.(fn|eff)\./.test(k));
    assert.deepEqual(keys.sort(), ids.flatMap((id) => [`kr.fn.${id}`, `kr.eff.${id}`]).sort(), lang);
  }
});
