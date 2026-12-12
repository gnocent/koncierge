#!/usr/bin/env node
// Guards the split of the web catalogues by domain (v29, lot S0), so that two lots never add to the same file:
//   - web/src/lib/i18n/<domain>.ts : a translation key, and the first segment of a key (`action.`, `settings.`...),
//     is defined in one file only;
//   - web/src/lib/api/<domain>.ts  : a member of an object `api` (`export const xxxApi = {...}`) is defined in one file only.
// Plain Node, no dependency. A directory that does not exist yet is not an error: the check says so and passes.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const errors = [];
let checked = 0;

const tsFiles = (dir) => readdirSync(dir).filter((f) => f.endsWith('.ts')).sort();

/** The keys of the literal `const fr = {` of a file (null when it has none), evaluated like web/e2e/catalogue-checks.ts does. */
function frKeys(file) {
  const lines = readFileSync(file, 'utf8').split('\n');
  const from = lines.findIndex((l) => /^(export )?const fr\b[^=]*= \{\s*$/.test(l));
  if (from < 0) return null;
  const to = lines.findIndex((l, i) => i > from && /^}/.test(l));
  if (to < 0) throw new Error(`${file}: the literal of fr is not closed`);
  return Object.keys(new Function(`return {${lines.slice(from + 1, to).join('\n')}}`)());
}

// Translations.
const i18nDir = join(root, 'web/src/lib/i18n');
if (!existsSync(i18nDir)) {
  console.log('front-check: web/src/lib/i18n/ does not exist yet, translations not checked');
} else {
  const keyOwner = new Map();
  const prefixOwner = new Map();
  for (const f of tsFiles(i18nDir)) {
    const keys = frKeys(join(i18nDir, f));
    if (!keys) continue;
    checked++;
    for (const k of keys) {
      if (keyOwner.has(k) && keyOwner.get(k) !== f) errors.push(`i18n: the key "${k}" is in ${keyOwner.get(k)} and in ${f}`);
      keyOwner.set(k, keyOwner.get(k) ?? f);
      const p = k.split('.')[0];
      if (prefixOwner.has(p) && prefixOwner.get(p) !== f && !errors.some((e) => e.startsWith(`i18n: the prefix "${p}.`))) {
        errors.push(`i18n: the prefix "${p}." is in ${prefixOwner.get(p)} and in ${f}`);
      }
      prefixOwner.set(p, prefixOwner.get(p) ?? f);
    }
  }
}

// API functions.
const apiDir = join(root, 'web/src/lib/api');
if (!existsSync(apiDir)) {
  console.log('front-check: web/src/lib/api/ does not exist yet, API members not checked');
} else {
  const owner = new Map();
  for (const f of tsFiles(apiDir)) {
    const lines = readFileSync(join(apiDir, f), 'utf8').split('\n');
    let inObject = false;
    for (const l of lines) {
      if (/^export const \w+(: [^=]+)? = \{\s*$/.test(l)) inObject = true;
      else if (/^}/.test(l)) inObject = false;
      else if (inObject) {
        const m = l.match(/^ {2}(?:async\s+)?([A-Za-z_$][\w$]*)\s*[:(<]/);
        if (!m) continue;
        if (owner.has(m[1]) && owner.get(m[1]) !== f) errors.push(`api: the member "${m[1]}" is defined in ${owner.get(m[1])} and in ${f}`);
        owner.set(m[1], owner.get(m[1]) ?? f);
      }
    }
    checked++;
  }
}

if (errors.length) {
  for (const e of errors) console.error(`front-check: ${e}`);
  process.exit(1);
}
console.log(`front-check: ok (${checked} file(s) checked)`);
