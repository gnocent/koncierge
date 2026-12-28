// A cast, `'a.key' as Key`, and a key built from a code, `a.key.${code}`, pass the type check without existing: the screen then writes the
// key, or the code of the server, as it comes (v0.59). `npm run test:unit`.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { test } from 'node:test';

const src = new URL('../src/', import.meta.url);
const keys = new Set<string>();
for (const file of readdirSync(new URL('lib/i18n/', src))) for (const key of Object.keys((await import(new URL(`lib/i18n/${file}`, src).href)).fr ?? {})) keys.add(key);
const all = [...keys];

test('every text asked for by its key, or by the start of its key, has its words', () => {
  const missing: string[] = [];
  for (const file of readdirSync(src, { recursive: true, encoding: 'utf8' })) {
    if (!/\.(ts|svelte)$/.test(file) || file.startsWith('lib/i18n/')) continue;
    const text = readFileSync(new URL(file, src), 'utf8');
    for (const [, key] of text.matchAll(/'([\w-]+(?:\.[\w-]+)+)' as (?:Key|Parameters<typeof tn?>\[0\])/g)) if (!keys.has(key) && !keys.has(`${key}.other`)) missing.push(`${file} ${key}`);
    for (const [, start] of text.matchAll(/\bt(?:n|k|nk)?\(`([\w.-]+\.)\$\{/g)) if (!all.some((key) => key.startsWith(start))) missing.push(`${file} ${start}…`);
  }
  assert.deepEqual(missing, []);
});
