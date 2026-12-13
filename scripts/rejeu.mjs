#!/usr/bin/env node
// The sorted replay of `make verif` (v33, T0a). A red phase is not yet a regression: this script replays each red case alone, on a
// fresh server, and sorts it. Usage: node scripts/rejeu.mjs PHASE... (among test race e2e: the phases that came out red).
//   confirmed     red again at the replay (or not replayed: a replay never lasts more than 30 minutes in all)
//   unstable      green at the replay; it must be listed in scripts/unstable.tsv (date, test, supposed cause, state: a row whose
//                 state is "fixed" no longer covers it), otherwise the phase stays red
// Every case is written to bin/verif/rejeu.tsv (phase, class, key, detail) and a verdict by phase to the standard output:
//   RESULT<TAB>phase<TAB>red|unstable<TAB>number of unstable cases
// Exit 1 as soon as one case is confirmed. A lack of data is never a green: a report that is absent, a log without a red case, a
// run in error are confirmed.
import { spawnSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { young } from './lots.mjs';

const logs = 'bin/verif';
const budgetMs = Number(process.env.KONCIERGE_REJEU_BUDGET_S || 1800) * 1000;
const t0 = Date.now();
const left = () => budgetMs - (Date.now() - t0);
const listed = new Set(
  (existsSync('scripts/unstable.tsv') ? readFileSync('scripts/unstable.tsv', 'utf8').split('\n') : [])
    .filter((l) => l.trim() && !l.startsWith('#'))
    .map((l) => l.split('\t'))
    .filter((c) => (c[3] || '').trim() !== 'fixed')
    .map((c) => c[1]),
);
const cases = []; // {phase, cls, key, detail}
let notRun = 0; // cases of the e2e reports that did not run (serial suites stopped by a red case)
const add = (phase, cls, key, detail = '') => cases.push({ phase, cls, key, detail });

// ---- browser: the JSON reports of the runs of the e2e phase (verif.sh: bin/verif/e2e-runs.txt)
// state of a case: red (failed), notrun (skipped without being annotated skip or fixme: a serial suite stopped by a red case),
// annotated (skip or fixme, said by the author: not a case that did not run), green
function stateOf(s) {
  if (s.ok === false) return 'red';
  const t = (s.tests || [])[0];
  if (t && t.status === 'skipped') {
    const annotated = t.expectedStatus === 'skipped' || (t.annotations || []).some((a) => a.type === 'skip' || a.type === 'fixme');
    return annotated ? 'annotated' : 'notrun';
  }
  return 'green';
}
function walk(suite, titles, out) {
  const here = suite.file && suite.title === suite.file ? titles : [...titles, suite.title];
  for (const s of suite.specs || []) out.push({ file: s.file, key: `${s.file} › ${[...here, s.title].join(' › ')}`, ok: s.ok, state: stateOf(s) });
  for (const c of suite.suites || []) walk(c, here, out);
}
export function readReport(path) {
  if (!existsSync(path)) return { error: 'no report (run interrupted or absent)' };
  try {
    const j = JSON.parse(readFileSync(path, 'utf8'));
    const specs = [];
    for (const s of j.suites || []) walk(s, [], specs);
    return { specs, errors: (j.errors || []).map((e) => String(e.message || e).split('\n')[0]) };
  } catch (e) {
    return { error: `unreadable report: ${e.message}` };
  }
}
// The cases of one replayed file. `start`: [{key, state}] red or not run at the start; `replay`: readReport() of the replay.
//   red at the start      green at the replay: unstable; otherwise confirmed
//   not run at the start  confirmed unless green at the replay (a case annotated skip or fixme at the replay is not "not run":
//                         it is left alone); one that comes back green is no case, it only counts in the "not run" figure
// A case red at the replay that was neither red nor listed at the start is confirmed too.
export function sortFile(start, replay) {
  const out = [];
  const state = new Map((replay.specs || []).map((x) => [x.key, x.state]));
  const startKeys = new Set(start.map((x) => x.key));
  for (const { key, state: was } of start) {
    if (replay.error) { out.push({ cls: 'confirmed', key, detail: replay.error }); continue; }
    const now = state.get(key);
    if (was === 'red') out.push(now === 'green' ? { cls: 'unstable', key, detail: 'green at the replay' } : { cls: 'confirmed', key, detail: `${now || 'absent'} at the replay` });
    else if (now === 'red') out.push({ cls: 'confirmed', key, detail: 'not run at the start, red at the replay' });
    else if (now !== 'green' && now !== 'annotated') out.push({ cls: 'confirmed', key, detail: `not run at the start, ${now || 'absent'} at the replay` });
  }
  for (const [key, now] of state) if (now === 'red' && !startKeys.has(key)) out.push({ cls: 'confirmed', key, detail: 'red at the replay, green at the start' });
  // An error outside a test at the replay (a setup, a server that fell) is not a green, whatever the target says.
  if (replay.errors?.length) {
    const detail = `error outside a test at the replay: ${replay.errors[0]}`;
    for (const c of out) if (c.cls === 'unstable') Object.assign(c, { cls: 'confirmed', detail });
    if (!out.length) out.push({ cls: 'confirmed', key: 'replay', detail });
  }
  return out;
}

// The reports of the e2e phase: the lines of bin/verif/e2e-runs.txt (written by scripts/verif.sh, one JSON report by line: the young
// run and the rest, or one by lot); without that file, the two runs of before. A report that is missing or unreadable (a lot that was
// killed, a server that did not come up) is a confirmed case, never a green.
export function expectedRuns(dir = logs) {
  const f = `${dir}/e2e-runs.txt`;
  if (!existsSync(f)) return [`${dir}/e2e-young.json`, `${dir}/e2e-rest.json`];
  return readFileSync(f, 'utf8').split('\n').map((l) => l.trim()).filter(Boolean);
}
// The red or not-run cases of every expected report: {files: file -> [{key, state}], bad: [{key, detail}], notRun}.
export function collectBrowser(runs) {
  const files = new Map(); // file -> [{key, state}] of the cases red or not run at the start
  const bad = [];
  let notRun = 0;
  for (const run of runs) {
    const r = readReport(run);
    if (r.error) { bad.push({ key: run, detail: r.error }); continue; }
    if (r.errors.length) bad.push({ key: run, detail: `run error: ${r.errors[0]}` });
    notRun += r.specs.filter((s) => s.state === 'notrun').length;
    for (const s of r.specs) if (s.state === 'red' || s.state === 'notrun') files.set(s.file, [...(files.get(s.file) || []), { key: s.key, state: s.state }]);
  }
  return { files, bad, notRun };
}

function replayBrowser() {
  const got = collectBrowser(expectedRuns());
  const files = got.files;
  notRun += got.notRun;
  for (const b of got.bad) add('e2e', 'confirmed', b.key, b.detail);
  if (!cases.length && !files.size) add('e2e', 'confirmed', 'e2e', 'red phase with no red case in the reports');
  let n = 0;
  const starts = files;
  for (const file of files.keys()) {
    const out = `${process.cwd()}/${logs}/rejeu-e2e-${++n}.json`;
    let replay = { error: 'not replayed (the 30 minutes are spent)' };
    if (left() > 0) {
      const env = { ...process.env, PLAYWRIGHT_JSON_OUTPUT_NAME: out };
      // a pass on its own ports (VERIF_E2E_PORT0) replays on its own ports too: two passes at once no longer meet on 18094
      if (process.env.VERIF_E2E_PORT0) env.KONCIERGE_E2E_PORT_BASE = String(Number(process.env.VERIF_E2E_PORT0) + 990);
      // the file alone, on a fresh server; a young spec in the young mode (no wait for `large` and `wide`, which would age the server)
      if (young().has(file)) env.KONCIERGE_E2E_YOUNG = 'only';
      else delete env.KONCIERGE_E2E_YOUNG;
      delete env.KONCIERGE_E2E_TZ;
      spawnSync('npx', ['playwright', 'test', `e2e/${file}`, '--workers=1'], { cwd: 'web', env, stdio: 'ignore', timeout: left() });
      replay = readReport(out);
    }
    for (const c of sortFile(starts.get(file), replay)) add('e2e', c.cls, c.key, c.detail);
  }
}

// ---- Go: the logs of the phases test and race (go test, without -v)
// A top-level "--- FAIL: TestX" belongs to the "FAIL<TAB>pkg" that follows. Confirmed without a replay: a build or setup that failed,
// a panic (a timeout too), a block with no named test (a data race among them). Otherwise `go test -run '^TestX$' -count=3` alone,
// with the flags of the phase; a green replay of a test that had shown "WARNING: DATA RACE" stays confirmed.
const goFlags = { test: [], race: ['-race', '-short', '-gcflags=modernc.org/...=-d=checkptr=0'] };
function replayGo(phase) {
  const log = `${logs}/${phase}.log`;
  if (!existsSync(log)) return add(phase, 'confirmed', phase, 'no log');
  const before = cases.length;
  let tests = [], panic = false, race = false;
  const todo = [];
  for (const line of readFileSync(log, 'utf8').split('\n')) {
    let m;
    if ((m = /^--- FAIL: (\S+)/.exec(line))) tests.push(m[1]);
    else if (/^(panic: |fatal error: )/.test(line)) panic = true;
    else if (line.includes('WARNING: DATA RACE')) race = true;
    else if ((m = /^FAIL\t(\S+)(?:\s+\[(build|setup) failed\])?/.exec(line))) {
      const pkg = m[1];
      if (m[2]) add(phase, 'confirmed', pkg, `${m[2]} failed`);
      else if (panic) add(phase, 'confirmed', pkg, 'panic or fatal error');
      else if (!tests.length) add(phase, 'confirmed', pkg, race ? 'data race, no named test' : 'no named test');
      else for (const t of tests) todo.push({ pkg, t, race });
      tests = []; panic = false; race = false;
    } else if (/^ok\s/.test(line)) { tests = []; panic = false; race = false; }
  }
  for (const { pkg, t, race } of todo) {
    const key = `${pkg}.${t}`;
    if (left() <= 0) { add(phase, 'confirmed', key, 'not replayed (the 30 minutes are spent)'); continue; }
    const r = spawnSync('go', ['test', ...goFlags[phase], '-run', `^${t}$`, '-count=3', '-timeout', '120m', pkg], { stdio: 'ignore', timeout: left() });
    if (r.status !== 0) add(phase, 'confirmed', key, 'red at the replay');
    else if (race) add(phase, 'confirmed', key, 'green at the replay, but a data race had been reported');
    else add(phase, 'unstable', key, 'green at the replay (3 runs)');
  }
  if (cases.length === before) add(phase, 'confirmed', phase, 'red phase with no red test found in its log');
}

// ---- report
if (process.argv[1] === fileURLToPath(import.meta.url)) main();
function main() {
const phases = process.argv.slice(2);
for (const p of phases) {
  if (p === 'e2e') replayBrowser();
  else if (p in goFlags) replayGo(p);
}

for (const c of cases) if (c.cls === 'unstable') c.detail += listed.has(c.key) ? ', listed' : ', NOT listed in scripts/unstable.tsv';
const lines = cases.map((c) => `${c.phase}\t${c.cls}\t${c.key}\t${c.detail}`);
writeFileSync(`${logs}/rejeu.tsv`, lines.join('\n') + (lines.length ? '\n' : ''));
for (const c of cases) console.log(`${c.cls.padEnd(9)} ${c.phase} ${c.key}${c.detail ? ` (${c.detail})` : ''}`);
if (phases.includes('e2e')) console.log(`e2e: ${notRun} case(s) did not run at the start`);
let rc = 0;
for (const p of phases) {
  const mine = cases.filter((c) => c.phase === p);
  const bad = mine.length === 0 || mine.some((c) => c.cls !== 'unstable' || !listed.has(c.key));
  if (bad) rc = 1;
  console.log(`RESULT\t${p}\t${bad ? 'red' : 'unstable'}\t${mine.filter((c) => c.cls === 'unstable').length}`);
}
process.exit(rc);
}
