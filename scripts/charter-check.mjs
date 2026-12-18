#!/usr/bin/env node
// Guards the scales of the v34 charter (type, spacing, radius, one tab bar) in web/src.
//   node scripts/charter-check.mjs <file...>   lists the deviations of the given files (exit 0, information only)
//   node scripts/charter-check.mjs             the ratchet over web/src against web/charter-off.txt (npm run check)
//   node scripts/charter-check.mjs --init      writes web/charter-off.txt: the files that deviate today
//   node scripts/charter-check.mjs --self-test  the verdicts of reading, on cases held in strings
// Plain Node, no dependency, like front-check.mjs.
import { execFileSync } from 'node:child_process';
import { readdirSync, writeFileSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const web = join(root, 'web');
const frameDir = 'src/components/frame/';

const SIZES = new Set(['12', '13', '15', '18', '24']);
const space = /^(0(px|rem|em|%)?|auto|inherit|var\(--s[1-5]\)|calc\(\s*-1\s*\*\s*var\(--s[1-5]\)\s*\)|calc\(\s*var\(--s[1-5]\)\s*\*\s*-1\s*\))$/;
const radius = /^(0(px|rem|em|%)?|inherit|var\(--r[12]\)|50%|999px)$/;
const fontSize = /^(var\(--t[1-6]\)|inherit)$/;

/** The terms of a value, split on whitespace (or a slash for a radius) outside parentheses. */
function terms(value, slash = false) {
  const out = [];
  let depth = 0;
  let cur = '';
  for (const c of value.trim()) {
    if (c === '(') depth++;
    if (c === ')') depth--;
    if (depth === 0 && (/\s/.test(c) || (slash && c === '/'))) {
      if (cur) out.push(cur);
      cur = '';
    } else cur += c;
  }
  if (cur) out.push(cur);
  return out;
}

/** The verdict on one declaration: null when it conforms, else the rule broken. */
export function judge(prop, rawValue) {
  const value = rawValue.replace(/!important/i, '').trim();
  if (prop === 'font') return 'size';
  if (prop === 'font-size') return fontSize.test(value) ? null : 'size';
  if (prop === 'border-radius') return terms(value, true).every((t) => radius.test(t)) ? null : 'radius';
  return terms(value).every((t) => space.test(t)) ? null : 'spacing';
}

const PROP = '(font-size|font|padding(?:-[a-z]+)*|margin(?:-[a-z]+)*|row-gap|column-gap|gap|border-radius)';
const declaration = new RegExp(`(?<![\\w-])${PROP}\\s*:\\s*([^;{}]*)`, 'g');

const blank = (s) => s.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '));
const lineAt = (text, at) => text.slice(0, at).split('\n').length;

/** Level colours (0.42): the tokens --ok/--warn/--bad/--mute only, no fallback, no legacy name, no hard-coded level hex. */
const levelRules = [
  [/var\(\s*--(danger|warn-bg|red|grey)\b/g, (m) => `var(--${m[1]})`],
  [/var\(\s*--(ok|warn|bad)[\w-]*\s*,\s*#/g, (m) => m[0]],
  [/#(d43b3b|c0392b|b42318|f0a93b|d97706|2e9468|ef5f5f|3fb384|e8a933)\b/gi, (m) => m[0]],
];
const levelExempt = new Set(['src/app.css', 'src/lib/heat-palette.css']);

/** The deviations of one file: [{ line, rule, text }]. `path` is relative to web/. */
export function deviations(path, source) {
  const out = [];
  if (!levelExempt.has(path)) {
    for (const [re, text] of levelRules) for (const m of blank(source).matchAll(re)) out.push({ line: lineAt(source, m.index), rule: 'level', text: text(m) });
  }
  const css = (text, base) => {
    for (const m of blank(text).matchAll(declaration)) {
      const rule = judge(m[1], m[2]);
      if (rule) out.push({ line: lineAt(source, base + m.index), rule, text: `${m[1]}: ${m[2].trim()}` });
    }
  };
  if (path.endsWith('.css')) {
    css(source, 0);
    return out;
  }
  for (const m of source.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)) css(m[1], m.index + m[0].indexOf('>') + 1);
  const markup = source.replace(/<style[^>]*>[\s\S]*?<\/style>/g, (m) => m.replace(/[^\n]/g, ' '));
  for (const m of markup.matchAll(/\sstyle=(["'])([\s\S]*?)\1/g)) css(m[2], m.index + m[0].indexOf(m[1]) + 1);
  for (const m of markup.matchAll(/\sstyle:(font-size|font|padding[a-z-]*|margin[a-z-]*|row-gap|column-gap|gap|border-radius)(?=[=\s/>])(?:=(?:"([^"]*)"|'([^']*)'))?/g)) {
    const literal = m[2] ?? m[3];
    const rule = literal === undefined || /[{}]/.test(literal) ? (m[1].startsWith('font') ? 'size' : m[1] === 'border-radius' ? 'radius' : 'spacing') : judge(m[1], literal);
    if (rule) out.push({ line: lineAt(source, m.index + 1), rule, text: `style:${m[1]}` });
  }
  for (const m of markup.matchAll(/\sfont-size=(?:"([\d.]+)"|\{([\d.]+)\})/g)) {
    if (!SIZES.has(m[1] ?? m[2])) out.push({ line: lineAt(source, m.index + 1), rule: 'size', text: `font-size="${m[1] ?? m[2]}"` });
  }
  if (!path.startsWith(frameDir)) {
    for (const m of markup.matchAll(/\sclass=(["'])([^"']*)\1|\srole="tablist"/g)) {
      if (m[0].includes('tablist') || /(^|\s)tabs(\s|$)/.test(m[2])) out.push({ line: lineAt(source, m.index + 1), rule: 'tabs', text: m[0].trim() });
    }
  }
  return out;
}

function walk(dir, out = []) {
  for (const f of readdirSync(dir).sort()) {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(svelte|css)$/.test(f)) out.push(p);
  }
  return out;
}

const rel = (p) => relative(web, resolve(p)).split('\\').join('/');

/**
 * The ratchet, a pure function. `deviating`: files (relative to web/) with at least one deviation;
 * `listed`: the lines of the working list; `ref`: the list of HEAD, or null without git (the list of HEAD, cut down to the one of the fork point from `v34` when that branch exists).
 * 1. a file out of the list is checked; 2. a listed file that conforms (or is gone) fails while its line stays;
 * 3. the working list is included in the one of HEAD: it can only shorten.
 */
export function ratchet({ deviating, listed, ref, existing }) {
  const errors = [];
  const list = new Set(listed);
  for (const f of deviating) if (!list.has(f)) errors.push({ kind: 'new', file: f });
  for (const f of listed) {
    if (!existing.has(f)) errors.push({ kind: 'gone', file: f });
    else if (!deviating.has(f)) errors.push({ kind: 'stale', file: f });
  }
  if (ref) for (const f of listed) if (!ref.has(f)) errors.push({ kind: 'added', file: f });
  return errors;
}

/** The list a working list must stay within: the one of HEAD and the one of the fork point from the v34 branch (the intersection), or only the one there is. */
export function limit(head, base) {
  if (!head) return base ?? null;
  if (!base) return head;
  return new Set([...head].filter((f) => base.has(f)));
}

/** Cases held in strings: [name, file, source, expected rules]. */
const readingCases = [
  ['conform', 'src/a.svelte', '<style>\n.a { font-size: var(--t2); padding: var(--s2) 0 auto; margin: calc(-1 * var(--s1)); gap: var(--s3); border-radius: var(--r1); }\n.b { border-radius: 50%; }\n</style>', []],
  ['size', 'src/a.svelte', '<style>\n.a { font-size: 0.8rem; }\n</style>', ['size']],
  ['spacing', 'src/a.svelte', '<div style="padding: 7px 0"></div>', ['spacing']],
  ['radius', 'src/b.css', '.a { border-radius: 8px; }', ['radius']],
  ['tabs', 'src/a.svelte', '<div class="row tabs" role="tablist"></div>', ['tabs', 'tabs']],
  ['style: directive of another property is not read as its prefix', 'src/a.svelte', '<b style:font-weight="700" style:gap-x="3px"></b>', []],
  ['style: directive with a deviation', 'src/a.svelte', '<b style:font-size="9px"></b>', ['size']],
  ['level: --danger', 'src/a.svelte', '<style>\n.a { color: var(--danger, #b42318); }\n</style>', ['level', 'level']],
  ['level: --warn-bg', 'src/a.svelte', '<style>\n.a { background: var(--warn-bg); }\n</style>', ['level']],
  ['level: --red', 'src/a.svelte', '<style>\n.a { color: var(--red); }\n</style>', ['level']],
  ['level: --grey', 'src/a.svelte', '<style>\n.a { fill: var(--grey); }\n</style>', ['level']],
  ['level: fallback on a level token', 'src/a.svelte', '<style>\n.a { fill: var(--bad, #c0392b); }\n</style>', ['level', 'level']],
  ['level: hard-coded hex', 'src/a.svelte', '<circle fill="#d43b3b" />', ['level']],
  ['level: exempt in app.css', 'src/app.css', ':root { --x: #d43b3b; --y: var(--grey); }', []],
  ['level: tokens are fine', 'src/a.svelte', '<style>\n.a { color: var(--bad-ink); fill: var(--mute); background: var(--mute-hatch); }\n</style>', []],
  ['tabs allowed in the frame', 'src/components/frame/Tabs.svelte', '<div class="tabs"></div>', []],
];

function selfTest() {
  let failed = 0;
  const expect = (name, ok) => {
    console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}`);
    if (!ok) failed++;
  };
  for (const [name, file, source, rules] of readingCases) {
    expect(name, JSON.stringify(deviations(file, source).map((d) => d.rule)) === JSON.stringify(rules));
  }
  const set = (...a) => new Set(a);
  const kinds = (o) => ratchet(o).map((e) => `${e.kind}:${e.file}`).join(',');
  const base = { deviating: set('a'), listed: ['a'], ref: set('a'), existing: set('a', 'b') };
  expect('ratchet: nothing to say', kinds(base) === '');
  expect('ratchet: a file out of the list is checked', kinds({ ...base, deviating: set('a', 'b') }) === 'new:b');
  expect('ratchet rule 2: a listed file that conforms', kinds({ ...base, deviating: set() }) === 'stale:a');
  expect('ratchet rule 2: a listed file that is gone', kinds({ ...base, existing: set('b') }) === 'gone:a');
  expect('ratchet rule 3: a line added to the reference', kinds({ ...base, deviating: set('a', 'b'), listed: ['a', 'b'] }) === 'added:b');
  expect('limit: a line added then committed is out of the fork-point list', [...limit(set('a', 'b'), set('a'))].join() === 'a');
  expect('limit: one list only', limit(set('a'), null).has('a') && limit(null, set('b')).has('b') && limit(null, null) === null);
  expect('ratchet rule 3: skipped without git', kinds({ ...base, deviating: set('a', 'b'), listed: ['a', 'b'], ref: null }) === '');
  return failed;
}

const listFile = join(web, 'charter-off.txt');
const readList = (text) => text.split('\n').filter(Boolean);

const gitOut = (...args) => execFileSync('git', args, { cwd: root, stdio: ['ignore', 'pipe', 'ignore'] }).toString();

function listAt(rev) {
  try {
    return new Set(readList(gitOut('show', `${rev}:web/charter-off.txt`)));
  } catch {
    return null;
  }
}

function reference() {
  let base = null;
  try {
    base = listAt(gitOut('merge-base', 'HEAD', 'v34').trim());
  } catch {}
  return limit(listAt('HEAD'), base);
}

function scan() {
  const found = new Map();
  for (const p of walk(join(web, 'src'))) {
    const f = rel(p);
    const d = deviations(f, readFileSync(p, 'utf8'));
    if (d.length) found.set(f, d);
  }
  return found;
}

function main(args) {
  if (args[0] === '--self-test') process.exit(selfTest() ? 1 : 0);
  if (args[0] === '--init') {
    const files = [...scan().keys()].sort();
    writeFileSync(listFile, files.join('\n') + '\n');
    console.log(`charter-check: ${files.length} file(s) written to web/charter-off.txt`);
    return;
  }
  if (args.length === 0) {
    const found = scan();
    let listed = [];
    try {
      listed = readList(readFileSync(listFile, 'utf8'));
    } catch {}
    const ref = reference();
    const existing = new Set(walk(join(web, 'src')).map(rel));
    const errors = ratchet({ deviating: new Set(found.keys()), listed, ref, existing });
    const say = {
      new: 'is not in web/charter-off.txt and deviates',
      stale: 'conforms now: remove its line from web/charter-off.txt',
      gone: 'no longer exists: remove its line from web/charter-off.txt',
      added: 'is not in the list of HEAD: the list can only shorten',
    };
    for (const e of errors) {
      console.log(`charter-check: ${e.file} ${say[e.kind]}`);
      if (e.kind === 'new') for (const d of found.get(e.file).slice(0, 5)) console.log(`  ${e.file}:${d.line} ${d.rule} ${d.text}`);
    }
    if (!ref) console.log('charter-check: no git reference for web/charter-off.txt, the rule of the shortening list is skipped');
    console.log(`charter-check: ${errors.length ? 'FAILED' : 'ok'} (${listed.length} file(s) still listed)`);
    process.exit(errors.length ? 1 : 0);
  }
  for (const a of args) {
    const found = deviations(rel(a), readFileSync(a, 'utf8'));
    for (const d of found) console.log(`${rel(a)}:${d.line} ${d.rule} ${d.text}`);
    console.log(`charter-check: ${rel(a)}: ${found.length} deviation(s)`);
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
export { walk, rel, web, declaration, blank };
