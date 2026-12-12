#!/usr/bin/env node
// Checks the documentation: every relative link of README.md, README_fr.md and docs/**/*.md points to a file that exists,
// every page stays short (80 lines, 60 for a folder README), and docs/en and docs/fr hold the same pages.
//   node scripts/docs-links.mjs        exit 0 when all is right, 1 otherwise (each problem on one line)
import { readdirSync, readFileSync, existsSync, statSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';

const root = resolve(dirname(new URL(import.meta.url).pathname), '..');
const pages = [];
const walk = (d) => {
  for (const f of readdirSync(d)) {
    const p = join(d, f);
    if (statSync(p).isDirectory()) walk(p);
    else if (f.endsWith('.md')) pages.push(p);
  }
};
walk(join(root, 'docs'));
const all = [join(root, 'README.md'), join(root, 'README_fr.md'), ...pages];
const problems = [];
for (const file of all) {
  const text = readFileSync(file, 'utf8');
  const rel = relative(root, file);
  const lines = text.trimEnd().split('\n').length;
  const cap = file.endsWith('README.md') && rel.startsWith('docs/') ? 60 : 80;
  if (rel.startsWith('docs/') && lines > cap) problems.push(`${rel}: ${lines} lines (cap ${cap})`);
  const body = text.replace(/```[\s\S]*?```/g, '');
  for (const m of body.matchAll(/\]\(([^)\s]+)\)/g)) {
    const target = m[1];
    if (/^(https?:|mailto:|#)/.test(target)) continue;
    const path = resolve(dirname(file), decodeURI(target.split('#')[0]));
    if (!existsSync(path)) problems.push(`${rel}: broken link ${target}`);
  }
}
const under = (lang) => pages.filter((p) => p.includes(`/docs/${lang}/`)).map((p) => relative(join(root, 'docs', lang), p)).sort();
const en = under('en');
const fr = under('fr');
if (fr.length > 0) {
  for (const p of en) if (!fr.includes(p)) problems.push(`docs/fr/${p}: missing (exists in docs/en)`);
  for (const p of fr) if (!en.includes(p)) problems.push(`docs/en/${p}: missing (exists in docs/fr)`);
}
for (const p of problems) console.log(p);
console.log(`${all.length} pages, ${problems.length} problem(s)`);
process.exit(problems.length ? 1 : 0);
