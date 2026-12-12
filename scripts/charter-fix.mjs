#!/usr/bin/env node
// Rewrites the off-scale values charter-check lists to the token of the same value, or the closest.
//   node scripts/charter-fix.mjs [--dry] [path...]   lists what would be rewritten and what stays ambiguous (default; writes nothing; no path: web/src)
//   node scripts/charter-fix.mjs --write <dir|file...>   rewrites those files only, lists what it leaves; never edits web/charter-off.txt
//   add --colors to also look at colour properties (opt-in: charter-check does not read them)
//   node scripts/charter-fix.mjs --self-test
// It reads the declarations with charter-check's own expressions and verdict (judge), so both see the same values.
import { mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { judge, deviations, walk, rel, web, declaration, blank } from './charter-check.mjs';

// ---- Conversion table (px values of web/src/app.css; keep in step with it) ----
// A px (or rem, x14: `html { font-size: 14px }` in web/src/app.css) term becomes the token of the same value; else the closest one when within `max` px;
// two tokens at the same distance, a distance over `max`, or any other unit (%, em, vh, calc, var) stays ambiguous.
const TABLE = {
  size: { props: /^font-size$/, tokens: { 12: '--t1', 13: '--t2', 15: '--t3', 18: '--t4', 24: '--t5' }, max: 2 },
  spacing: { props: /^(padding|margin|row-gap|column-gap|gap)(-[a-z]+)*$/, tokens: { 4: '--s1', 8: '--s2', 12: '--s3', 16: '--s4', 24: '--s5' }, max: 2 },
  radius: { props: /^border-radius$/, tokens: { 6: '--r1', 10: '--r2' }, max: 2 },
};
// Weight: charter-check reads none, so none is rewritten. `font` shorthand: always ambiguous.
// A negative margin term becomes calc(-1 * var(--sN)) (margin only). Colour (--colors): only a hex identical to a token.
const COLORS = { '#ffffff': '--surface', '#f3f5fa': '--bg', '#171d2b': '--text', '#4655d4': '--accent', '#0ea5c6': '--accent-2', '#e8590c': '--orange', '#d64545': '--red', '#9aa3b2': '--grey', '#5a6478': '--muted' };
const COLOR_PROPS = /^(color|background-color|border(-[a-z]+)?-color|fill|stroke)$/;

const family = (prop) => Object.values(TABLE).find((f) => f.props.test(prop));

/** The size of 1rem in this product (web/src/app.css, `html, body { font-size: 14px }`). */
const ROOT_PX = 14;

/** One term -> { to } (rewrite) or { why } (ambiguous), or null when it conforms. */
export function convertTerm(prop, term) {
  if (term.startsWith('!') || judge(prop, term) === null) return null;
  const f = family(prop);
  const m = /^(-?\d*\.?\d+)(px|rem)$/.exec(term);
  if (!f || !m) return { why: f ? `unit or form out of the table (${term})` : 'property out of the table' };
  const px = parseFloat(m[1]) * (m[2] === 'rem' ? ROOT_PX : 1);
  const neg = px < 0;
  if (neg && !/^margin/.test(prop)) return { why: `negative value (${term})` };
  const dist = Object.keys(f.tokens).map((k) => [Math.abs(Math.abs(px) - k), k]).sort((a, b) => a[0] - b[0]);
  if (dist[1] && dist[1][0] === dist[0][0]) return { why: `${term} is as far from ${f.tokens[dist[0][1]]} as from ${f.tokens[dist[1][1]]}` };
  if (dist[0][0] > f.max) return { why: `${term} is more than ${f.max}px from the scale` };
  const v = `var(${f.tokens[dist[0][1]]})`;
  return { to: neg ? `calc(-1 * ${v})` : v };
}

/** The value cut into [separator|term] parts, split on whitespace (or slash for a radius) outside parentheses. */
function parts(value, slash) {
  const out = [];
  let depth = 0, cur = '', sep = false;
  for (const c of value) {
    if (c === '(') depth++;
    if (c === ')') depth--;
    const isSep = depth === 0 && (/\s/.test(c) || (slash && c === '/'));
    if (isSep !== sep && cur) { out.push({ sep, text: cur }); cur = ''; }
    sep = isSep;
    cur += c;
  }
  if (cur) out.push({ sep, text: cur });
  return out;
}

/** The plan for one file: { edits:[{start,end,text}], rewrites:[{line,from,to}], ambiguous:[{line,text,why}] }. */
export function plan(path, source, { colors = false } = {}) {
  const edits = [], rewrites = [], ambiguous = [];
  const line = (at) => source.slice(0, at).split('\n').length;
  const css = (text, base) => {
    for (const m of blank(text).matchAll(declaration)) {
      const prop = m[1], raw = text.slice(m.index + m[0].length - m[2].length, m.index + m[0].length);
      const at = base + m.index + m[0].length - m[2].length;
      if (prop === 'font') { if (judge(prop, raw)) ambiguous.push({ line: line(at), text: `${prop}: ${raw.trim()}`, why: 'font shorthand' }); continue; }
      if (!judge(prop, raw)) continue;
      let changed = false;
      const next = parts(raw, prop === 'border-radius').map((p) => {
        if (p.sep) return p.text;
        const r = convertTerm(prop, p.text);
        if (!r) return p.text;
        if (r.why) { ambiguous.push({ line: line(at), text: `${prop}: ${raw.trim()}`, why: r.why }); return p.text; }
        changed = true;
        return r.to;
      }).join('');
      if (changed) { edits.push({ start: at, end: at + raw.length, text: next }); rewrites.push({ line: line(at), from: `${prop}: ${raw.trim()}`, to: `${prop}: ${next.trim()}` }); }
    }
    if (!colors) return;
    for (const m of blank(text).matchAll(/(?<![\w-])([a-z-]+)\s*:\s*(#[0-9a-fA-F]{3,6})(?![\w-])/g)) {
      if (!COLOR_PROPS.test(m[1])) continue;
      const hex = m[2].length === 4 ? '#' + [...m[2].slice(1)].map((c) => c + c).join('') : m[2];
      const at = base + m.index + m[0].length - m[2].length, token = COLORS[hex.toLowerCase()];
      if (token) { edits.push({ start: at, end: at + m[2].length, text: `var(${token})` }); rewrites.push({ line: line(at), from: `${m[1]}: ${m[2]}`, to: `${m[1]}: var(${token})` }); }
      else ambiguous.push({ line: line(at), text: `${m[1]}: ${m[2]}`, why: 'colour not identical to a token' });
    }
  };
  if (path.endsWith('.css')) css(source, 0);
  else {
    for (const m of source.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)) css(m[1], m.index + m[0].indexOf('>') + 1);
    const markup = source.replace(/<style[^>]*>[\s\S]*?<\/style>/g, (m) => m.replace(/[^\n]/g, ' '));
    for (const m of markup.matchAll(/\sstyle=(["'])([\s\S]*?)\1/g)) css(m[2], m.index + m[0].indexOf(m[1]) + 1);
  }
  // What charter-check still reads after the rewrite and is not already listed: other forms (style: directives, font-size attributes).
  const after = apply(source, edits);
  const seen = new Set(ambiguous.map((a) => a.line));
  for (const d of deviations(path, after)) {
    if (d.rule === 'tabs' || (seen.has(d.line) && !d.text.startsWith('style:') && !d.text.startsWith('font-size="'))) continue;
    if (!ambiguous.some((a) => a.line === d.line && a.text === d.text)) ambiguous.push({ line: d.line, text: d.text, why: 'form not rewritten (directive, attribute or dynamic)' });
  }
  return { edits, rewrites, ambiguous: dedupe(ambiguous) };
}

function dedupe(list) {
  const seen = new Set();
  return list.filter((a) => !seen.has(a.line + a.text + a.why) && seen.add(a.line + a.text + a.why));
}

export function apply(source, edits) {
  let out = source;
  for (const e of [...edits].sort((a, b) => b.start - a.start)) out = out.slice(0, e.start) + e.text + out.slice(e.end);
  return out;
}

function files(targets) {
  const set = new Set();
  for (const t of targets) for (const p of statSync(t).isDirectory() ? walk(t) : [resolve(t)]) set.add(p);
  return [...set].sort();
}

function run({ write, targets, colors }) {
  let nRew = 0, nAmb = 0;
  for (const p of files(targets)) {
    if (!/\.(svelte|css)$/.test(p)) continue;
    const f = rel(p), source = readFileSync(p, 'utf8');
    const r = plan(f, source, { colors });
    for (const x of r.rewrites) console.log(`${f}:${x.line}  ${x.from} → ${x.to}`);
    for (const x of r.ambiguous) console.log(`${f}:${x.line}  ambiguous  ${x.text}  (${x.why})`);
    nRew += r.rewrites.length;
    nAmb += r.ambiguous.length;
    if (write && r.edits.length) writeFileSync(p, apply(source, r.edits));
  }
  console.log(`charter-fix: ${nRew} value(s) ${write ? 'rewritten' : 'rewritable'}, ${nAmb} ambiguous left`);
}

function selfTest() {
  let failed = 0;
  const expect = (name, ok) => { console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}`); if (!ok) failed++; };
  const fix = (src, o) => { const r = plan('src/a.svelte', src, o); return { out: apply(src, r.edits), r }; };
  expect('exact value', fix('<style>.a { font-size: 13px; }</style>').out === '<style>.a { font-size: var(--t2); }</style>');
  expect('close value, other terms kept', fix('<style>.a { padding: 7px 0 auto; }</style>').out === '<style>.a { padding: var(--s2) 0 auto; }</style>');
  expect('close value rewritten', fix('<style>.a { border-radius: 11px; }</style>').out === '<style>.a { border-radius: var(--r2); }</style>');
  expect('inline style attribute', fix('<i style="margin: -4px 5px"></i>').out === '<i style="margin: calc(-1 * var(--s1)) var(--s1)"></i>');
  expect('rem counts 14 px: 0.9rem is 12.6 px, the closest is --t2 (13), not --t3 (15)', fix('<style>.a { font-size: 0.9rem; }</style>').out === '<style>.a { font-size: var(--t2); }</style>');
  expect('rem counts 14 px: 1rem is as far from --s3 as from --s4', fix('<style>.a { padding: 1rem; }</style>').r.ambiguous.length === 1 && fix('<style>.a { padding: 1rem; }</style>').r.edits.length === 0);
  expect('ambiguous: tie between two tokens', fix('<style>.a { gap: 6px; }</style>').r.ambiguous.length === 1 && fix('<style>.a { gap: 6px; }</style>').r.edits.length === 0);
  expect('ambiguous: too far from the scale', fix('<style>.a { font-size: 40px; }</style>').r.ambiguous.length === 1);
  expect('ambiguous: font shorthand', fix('<style>.a { font: 14px serif; }</style>').r.ambiguous.length === 1);
  expect('colour identical to a token', fix('<style>.a { color: #171D2B; }</style>', { colors: true }).out === '<style>.a { color: var(--text); }</style>');
  expect('colour not identical stays', fix('<style>.a { color: #171d2c; }</style>', { colors: true }).r.ambiguous.length === 1);
  expect('colour untouched without --colors', fix('<style>.a { color: #171d2b; }</style>').r.edits.length === 0);
  expect('conforming source: nothing', fix('<style>.a { padding: var(--s2) 0; font-size: var(--t2); }</style>').r.edits.length === 0);
  const dir = mkdtempSync(join(tmpdir(), 'charter-fix-'));
  try {
    mkdirSync(join(dir, 'in'));
    mkdirSync(join(dir, 'out'));
    const src = '<style>.a { font-size: 12px; }</style>';
    writeFileSync(join(dir, 'in/a.svelte'), src);
    writeFileSync(join(dir, 'out/b.svelte'), src);
    const log = console.log;
    console.log = () => {};
    try { run({ write: true, targets: [join(dir, 'in')], colors: false }); } finally { console.log = log; }
    expect('--write rewrites the given dir', readFileSync(join(dir, 'in/a.svelte'), 'utf8').includes('var(--t1)'));
    expect('--write leaves a file out of scope', readFileSync(join(dir, 'out/b.svelte'), 'utf8') === src);
  } finally { rmSync(dir, { recursive: true, force: true }); }
  return failed;
}

function main(args) {
  if (args.includes('--self-test')) process.exit(selfTest() ? 1 : 0);
  const write = args.includes('--write'), colors = args.includes('--colors');
  const targets = args.filter((a) => !a.startsWith('--'));
  if (write && !targets.length) { console.error('charter-fix: --write needs a directory or files'); process.exit(2); }
  run({ write, colors, targets: targets.length ? targets : [join(web, 'src')] });
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
