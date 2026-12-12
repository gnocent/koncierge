#!/usr/bin/env node
// The table of the measures of a run (scripts/verif.sh, phase `measure`; web/e2e/measure.ts writes the lines).
//   node scripts/measures.mjs <run.tsv> <history.tsv>
// A line: date, commit, name, value, limit, reference (ms; the reference may be empty). The table gives for each name the value,
// the limit, the reference, the median of its last 5 values in the history and OVER when the value passes the limit; the run is
// then added to the history (bin/measures.tsv, kept by the tree, which `make verif` does not empty). Last line: "MEASURED (n over)".
// A name of the last pass of the history that this run lacks is shown MISSING, a malformed line is said (MALFORMED, and counted in the verdict).
// A run that wrote nothing is an error, said; a time over its limit is not: the exit is 0 in both cases.
import { appendFileSync, existsSync, readFileSync } from 'node:fs';

const [runFile, historyFile] = process.argv.slice(2);
if (!runFile || !historyFile) {
  console.log('MEASURE ERROR: usage: measures.mjs <run.tsv> <history.tsv>');
  process.exit(0);
}
// A line that is not date, commit, name, a number of ms, a number of ms (and a reference) is not read, and said: never a silent "0 over".
const malformed = [];
const read = (f) => {
  if (!existsSync(f)) return [];
  const out = [];
  readFileSync(f, 'utf8').split('\n').forEach((l, i) => {
    if (!l) return;
    const c = l.split('\t');
    const ok = c.length >= 5 && c[2] !== '' && Number.isFinite(Number(c[3])) && Number.isFinite(Number(c[4])) && (c[5] === undefined || c[5] === '' || Number.isFinite(Number(c[5])));
    if (!ok) return malformed.push(`${f}:${i + 1}`);
    out.push({ date: c[0], commit: c[1], name: c[2], value: Number(c[3]), limit: Number(c[4]), reference: c[5] === '' || c[5] === undefined ? null : Number(c[5]) });
  });
  return out;
};
const run = read(runFile);
if (run.length === 0) {
  console.log('MEASURE ERROR: no measure was written (the specs tagged @measure did not run, or wrote nothing)');
  process.exit(0);
}
const history = read(historyFile);
// The last pass of the history: its lines of the same commit within 30 minutes of the last one. A name it measured that this run did
// not is MISSING (a spec that no longer measures, or fell before its measure).
const lastLine = history[history.length - 1];
const lastPass = lastLine ? history.filter((h) => h.commit === lastLine.commit && Date.parse(lastLine.date) - Date.parse(h.date) < 30 * 60000) : [];
const missing = [...new Set(lastPass.map((h) => h.name))].filter((n) => !run.some((m) => m.name === n));
const median = (xs) => {
  if (xs.length === 0) return null;
  const s = [...xs].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : Math.round((s[m - 1] + s[m]) / 2);
};
const cells = (v) => (v === null ? '-' : String(v));
const rows = run.map((m) => {
  const last5 = history.filter((h) => h.name === m.name).slice(-5).map((h) => h.value);
  return { m, med: median(last5), over: m.value > m.limit };
});
const w = Math.max(4, ...rows.map((r) => r.m.name.length));
console.log(`${'name'.padEnd(w)}  ${'value'.padStart(7)}  ${'limit'.padStart(7)}  ${'reference'.padStart(9)}  ${'median 5'.padStart(8)}`);
for (const { m, med, over } of rows) {
  console.log(`${m.name.padEnd(w)}  ${String(m.value).padStart(7)}  ${String(m.limit).padStart(7)}  ${cells(m.reference).padStart(9)}  ${cells(med).padStart(8)}${over ? '  OVER' : ''}`);
}
for (const n of missing) console.log(`${n.padEnd(w)}  MISSING (measured by the last pass of the history, not by this one)`);
if (malformed.length) console.log(`MALFORMED: ${malformed.length} line(s) ignored: ${malformed.slice(0, 10).join(' ')}`);
appendFileSync(historyFile, run.map((m) => [m.date, m.commit, m.name, m.value, m.limit, m.reference ?? ''].join('\t') + '\n').join(''));
console.log(`MEASURED (${[`${rows.filter((r) => r.over).length} over`, missing.length && `${missing.length} missing`, malformed.length && `${malformed.length} malformed`].filter(Boolean).join(', ')})`);
