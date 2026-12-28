#!/usr/bin/env node
// Guards the data-testid of the v33 (v34, lot S0): none may disappear while the screens are rearranged.
//   node scripts/testids-check.mjs              every identifier of web/e2e/testids-v33.txt is still in web/src (npm run check)
//   node scripts/testids-check.mjs --init       writes the reference from the current code
//   node scripts/testids-check.mjs --self-test  the extraction and the verdict, on cases held in strings
// An identifier built from a template is kept as its fixed prefix followed by `*`. Patterns read, in web/src:
//   data-testid="…" and data-testid={…}; testid="…" and testid={…} (property of a component);
//   testid: '…' and xTestid: '…' (entry of a brick, in .svelte or .ts); "testid": "…" (lib/tree/*.json).
// Plain Node, no dependency.
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const src = join(root, 'web/src');
const refFile = join(root, 'web/e2e/testids-v33.txt');

/** The identifier at the start of a value (after `=` or `:`), or null when nothing is fixed in it. */
function fixed(text) {
  let m = /^\{\s*`([^`$]*)(\$\{|`)/.exec(text);
  if (m) return m[1] === '' ? null : m[2] === '`' ? m[1] : `${m[1]}*`;
  m = /^`([^`$]*)(\$\{|`)/.exec(text);
  if (m) return m[1] === '' ? null : m[2] === '`' ? m[1] : `${m[1]}*`;
  m = /^\{\s*(['"])([^'"]*)\1/.exec(text);
  if (m) return m[2];
  m = /^(["'])([^"']*)\1/.exec(text);
  if (!m) return null;
  if (m[2].startsWith('$')) return null;
  const braced = m[2].indexOf('{');
  if (braced >= 0) return braced === 0 ? null : `${m[2].slice(0, braced)}*`;
  return m[2];
}

export function extract(source) {
  const ids = new Set();
  const patterns = [/data-testid=/g, /(?<![-\w])testid=/g, /(?<=[a-z])Testid=/g, /(?<=[a-z])Testid:\s*/g, /(?<![-\w"])testid:\s*/g, /"testid":\s*/g];
  for (const re of patterns) {
    for (const m of source.matchAll(re)) {
      const id = fixed(source.slice(m.index + m[0].length, m.index + m[0].length + 200));
      if (id) ids.add(id);
    }
  }
  return ids;
}

/** The identifiers of the reference that the current set no longer holds. */
export const missing = (reference, current) => [...reference].filter((id) => !current.has(id));

// The zone registry (lib/zones) cites identifiers in selectors: it is not a place where an identifier lives.
const zonesDir = join(src, 'lib/zones');

function walk(dir, out = []) {
  for (const f of readdirSync(dir).sort()) {
    const p = join(dir, f);
    if (p === zonesDir) continue;
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(svelte|ts|json)$/.test(f)) out.push(p);
  }
  return out;
}

function scan() {
  const all = new Set();
  for (const p of walk(src)) for (const id of extract(readFileSync(p, 'utf8'))) all.add(id);
  return all;
}

function selfTest() {
  let failed = 0;
  const expect = (name, ok) => {
    console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}`);
    if (!ok) failed++;
  };
  const got = (s) => [...extract(s)].sort().join(' ');
  expect('data-testid string', got('<b data-testid="tab-a">') === 'tab-a');
  expect('data-testid template: fixed prefix', got('<b data-testid={`row-${i}`}>') === 'row-*');
  expect('data-testid template without prefix, and a variable: nothing', got('<b data-testid={`${n}-x`} data-testid={id}>') === '');
  expect('component property', got('<Curve testid="heat-in" /> <X testid={`pre-${k}`} />') === 'heat-in pre-*');
  expect('entry of a brick', got("const a = { testid: 'sort-x' }; const t: { testid: string } = 1;") === 'sort-x');
  expect('entry of a brick, template', got('const a = { testid: `org-by-${m}` };') === 'org-by-*');
  expect('json', got('{ "testid": "tab-journal" }') === 'tab-journal');
  expect('a missing identifier is refused', missing(new Set(['a', 'b']), new Set(['a'])).join() === 'b');
  expect('an added identifier is allowed', missing(new Set(['a']), new Set(['a', 'c'])).length === 0);
  return failed;
}

const arg = process.argv[2];
if (arg === '--self-test') process.exit(selfTest() ? 1 : 0);
const current = scan();
if (arg === '--init') {
  writeFileSync(refFile, [...current].sort().join('\n') + '\n');
  console.log(`testids-check: ${current.size} identifier(s) written to web/e2e/testids-v33.txt`);
} else {
  const reference = new Set(readFileSync(refFile, 'utf8').split('\n').filter(Boolean));
  const lost = missing(reference, current);
  for (const id of lost) console.log(`testids-check: "${id}" is no longer in web/src`);
  console.log(`testids-check: ${lost.length ? 'FAILED' : 'ok'} (${reference.size} identifier(s) of the v33)`);
  process.exit(lost.length ? 1 : 0);
}
