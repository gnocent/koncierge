#!/usr/bin/env node
// The lots of the e2e phase (v33, T0b step 14): the specs of web/e2e shared among N servers that run at the same time.
//   node scripts/lots.mjs --n N [--slots FILE]     the composition of the N lots, with the seconds of each (the specs that suppose a young
//                                                  server, web/e2e/young-server.txt, are apart: they have a server of their own)
//   ... --lot K                                    only the specs of lot K (1..N), one per line
//   ... --young                                    only the young specs, one per line
//   ... --only a.spec.ts,b.spec.ts                 narrows the specs considered (the trial variable VERIF_E2E_SPECS of verif.sh)
//   node scripts/lots.mjs --check [--slots FILE]   every spec in one lot and only one at N = 1 to 5, the same composition twice, and a
//                                                  gap between lots under 15 % at 3 and 5
//   node scripts/lots.mjs --assign REPORT... [--slots FILE]
//                                                  rewrites the slots from the times of one or more runs (JSON reports of Playwright, or
//                                                  the list log of a run): an explicit gesture, with its own commit
// Composition: scripts/e2e-slots.tsv (spec, slot 0..14, seconds) puts each spec in one of 15 slots; lot = slot modulo N, so that the
// neighbours of a spec at a given N are the same from one run to the next. A spec that is not in the file goes to the slot given by a
// hash of its name (stable, no gesture needed) and counts for 0 s. `--assign` shares the specs among the 15 slots by their durations
// (the longest first, in the lightest slot), then renames the slots so that the lots stay even at N = 2 to 5.
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

const SLOTS = 15;
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const e2e = join(root, 'web/e2e');

export const young = () =>
  new Set(
    readFileSync(join(e2e, 'young-server.txt'), 'utf8')
      .split('\n')
      .map((l) => l.trim())
      .filter((l) => l && !l.startsWith('#')),
  );
export const allSpecs = () => readdirSync(e2e).filter((f) => f.endsWith('.spec.ts')).sort();

// A stable hash of a name (FNV-1a), for the specs that the slots file does not know.
export function hashSlot(name) {
  let h = 2166136261;
  for (const c of name) h = Math.imul(h ^ c.charCodeAt(0), 16777619) >>> 0;
  return h % SLOTS;
}
export function readSlots(path) {
  const m = new Map();
  if (!existsSync(path)) return m;
  for (const l of readFileSync(path, 'utf8').split('\n')) {
    if (!l.trim() || l.startsWith('#')) continue;
    const [spec, slot, sec] = l.split('\t');
    m.set(spec, { slot: Number(slot), sec: Number(sec) || 0 });
  }
  return m;
}
// {young: [...], lots: [{specs, sec}]} for N lots over `specs` (default: every spec of web/e2e).
export function compose(n, slots, specs = allSpecs()) {
  const y = young();
  const lots = Array.from({ length: n }, () => ({ specs: [], sec: 0 }));
  const apart = [];
  for (const s of specs) {
    if (y.has(s)) { apart.push(s); continue; }
    const k = (slots.get(s)?.slot ?? hashSlot(s)) % n;
    lots[k].specs.push(s);
    lots[k].sec += slots.get(s)?.sec ?? 0;
  }
  return { young: apart, lots };
}

// ---- --assign: the durations of a run (JSON report of Playwright, or list log) by spec file
function durations(paths) {
  const sec = new Map();
  const add = (f, s) => sec.set(f, (sec.get(f) || 0) + s);
  for (const p of paths) {
    const text = readFileSync(p, 'utf8');
    if (p.endsWith('.json')) {
      const walk = (suite) => {
        for (const s of suite.specs || []) for (const t of s.tests || []) for (const r of t.results || []) add(s.file, (r.duration || 0) / 1000);
        for (const c of suite.suites || []) walk(c);
      };
      for (const s of JSON.parse(text).suites || []) walk(s);
    } else {
      for (const l of text.split('\n')) {
        const m = /^\s*[✓✘]\s+\d+ \[[^\]]+\] › e2e\/(\S+?\.spec\.ts):\d+:\d+ .*\(([\d.]+)(ms|s|m)\)\s*$/.exec(l);
        if (m) add(m[1], Number(m[2]) * { ms: 0.001, s: 1, m: 60 }[m[3]]);
      }
    }
  }
  return sec;
}
// The spread of the lots at N, (max - min) / mean, for the slot totals in this order.
const spread = (tot, n) => {
  const l = Array(n).fill(0);
  tot.forEach((t, i) => (l[i % n] += t));
  const mean = l.reduce((a, b) => a + b, 0) / n;
  return mean ? (Math.max(...l) - Math.min(...l)) / mean : 0;
};
function assign(paths, out) {
  const sec = durations(paths);
  const y = young();
  const specs = [...sec.keys()].filter((s) => !y.has(s) && existsSync(join(e2e, s)));
  if (!specs.length) throw new Error('no spec time found in the reports');
  specs.sort((a, b) => sec.get(b) - sec.get(a) || a.localeCompare(b));
  const bins = Array.from({ length: SLOTS }, () => ({ specs: [], t: 0 }));
  for (const s of specs) {
    const b = bins.reduce((m, x) => (x.t < m.t ? x : m));
    b.specs.push(s);
    b.t += sec.get(s);
  }
  // rename the slots (swap two at a time, always the same pseudo-random sequence) to even out the lots at N = 2 to 5
  let order = bins.map((b, i) => i);
  const cost = (o) => Math.max(...[2, 3, 4, 5].map((n) => spread(o.map((i) => bins[i].t), n)));
  let best = cost(order);
  let seed = 12345;
  const rnd = (k) => ((seed = (Math.imul(seed, 1103515245) + 12345) >>> 0) % k);
  for (let i = 0; i < 20000; i++) {
    const a = rnd(SLOTS), b = rnd(SLOTS);
    if (a === b) continue;
    [order[a], order[b]] = [order[b], order[a]];
    const c = cost(order);
    if (c < best) best = c;
    else [order[a], order[b]] = [order[b], order[a]];
  }
  const lines = ['# e2e slots (scripts/lots.mjs --assign): spec<TAB>slot (0-14)<TAB>seconds of the run that shared them. lot = slot modulo N.'];
  order.forEach((bi, slot) => bins[bi].specs.sort().forEach((s) => lines.push(`${s}\t${slot}\t${sec.get(s).toFixed(1)}`)));
  writeFileSync(out, lines.join('\n') + '\n');
  console.log(`${specs.length} specs in ${SLOTS} slots, worst spread over N = 2..5: ${(best * 100).toFixed(1)} %`);
}

// ---- --check
function check(slotsFile) {
  const slots = readSlots(slotsFile);
  const all = allSpecs();
  let bad = 0;
  const fail = (m) => { bad++; console.log(`FAIL ${m}`); };
  for (let n = 1; n <= 5; n++) {
    const c = compose(n, slots);
    const seen = new Map();
    for (const s of [...c.young, ...c.lots.flatMap((l) => l.specs)]) seen.set(s, (seen.get(s) || 0) + 1);
    const missing = all.filter((s) => !seen.has(s)), twice = [...seen].filter(([, k]) => k > 1).map(([s]) => s);
    if (missing.length || twice.length || seen.size !== all.length) fail(`N=${n}: missing [${missing}], twice [${twice}]`);
    if (JSON.stringify(compose(n, readSlots(slotsFile))) !== JSON.stringify(c)) fail(`N=${n}: two compositions differ`);
    const secs = c.lots.map((l) => l.sec), mean = secs.reduce((a, b) => a + b, 0) / n;
    const gap = mean ? (Math.max(...secs) - Math.min(...secs)) / mean : 0;
    if ((n === 3 || n === 5) && gap >= 0.15) fail(`N=${n}: gap between lots ${(gap * 100).toFixed(1)} % (>= 15 %)`);
    console.log(`N=${n}: ${all.length} specs once each (${c.young.length} young apart), lots ${secs.map((s) => (s / 60).toFixed(1) + ' min').join(' ')}, gap ${(gap * 100).toFixed(1)} %`);
  }
  const unknown = [...slots.keys()].filter((s) => !all.includes(s));
  if (unknown.length) console.log(`note: ${unknown.length} spec(s) of the slots file no longer exist: ${unknown.join(' ')}`);
  console.log(bad ? 'CHECK FAILED' : 'CHECK OK');
  return bad ? 1 : 0;
}

function main() {
  const a = process.argv.slice(2);
  const opt = (k) => (a.includes(k) ? a[a.indexOf(k) + 1] : undefined);
  const slotsFile = opt('--slots') || join(root, 'scripts/e2e-slots.tsv');
  if (a.includes('--check')) process.exit(check(slotsFile));
  if (a.includes('--assign')) {
    const paths = a.slice(a.indexOf('--assign') + 1).filter((x, i, l) => !x.startsWith('--') && l[i - 1] !== '--slots');
    return assign(paths, slotsFile);
  }
  const n = Number(opt('--n'));
  if (!Number.isInteger(n) || n < 1) { console.error('lots: --n N (an integer, 1 or more), --check or --assign'); process.exit(2); }
  const only = opt('--only');
  const c = compose(n, readSlots(slotsFile), only ? only.split(/[,\s]+/).filter(Boolean) : allSpecs());
  if (a.includes('--young')) return console.log(c.young.join('\n'));
  if (opt('--lot')) return console.log(c.lots[Number(opt('--lot')) - 1].specs.join('\n'));
  c.lots.forEach((l, i) => console.log(`lot ${i + 1}: ${l.specs.length} specs, ${(l.sec / 60).toFixed(1)} min: ${l.specs.join(' ')}`));
  if (c.young.length) console.log(`young (a server of their own): ${c.young.join(' ')}`);
}
if (process.argv[1] === fileURLToPath(import.meta.url)) main();
