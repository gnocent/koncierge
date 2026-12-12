#!/usr/bin/env node
// Trial of the sorting of scripts/rejeu.mjs on the JSON reports of Playwright (v33, T0b step 9). Four specs are written in a
// temporary directory of web/ (no server): a and b are in a serial suite, so a red `a` leaves `b` not run; c is annotated fixme (it
// is not "not run"); d is alone. Each scenario is a run at the start and a replay, judged by sortFile. Usage: node scripts/rejeu-essai.mjs
import { spawnSync } from 'node:child_process';
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { collectBrowser, expectedRuns, readReport, sortFile } from './rejeu.mjs';

const dir = 'web/.rejeu-essai';
const web = `${process.cwd()}/web`;
rmSync(dir, { recursive: true, force: true });
mkdirSync(dir, { recursive: true });
writeFileSync(`${dir}/playwright.config.ts`, "import { defineConfig } from '@playwright/test';\nexport default defineConfig({ testDir: '.', workers: 1, retries: 0, reporter: [['json']] });\n");
writeFileSync(`${dir}/serial.spec.ts`, `import { test, expect } from '@playwright/test';
test.describe.configure({ mode: 'serial' });
test('a', () => { expect(process.env.FAIL_A).toBeUndefined(); });
test('b', () => { expect(process.env.FAIL_B).toBeUndefined(); });
test.fixme('c', () => {});
`);
writeFileSync(`${dir}/alone.spec.ts`, "import { test, expect } from '@playwright/test';\ntest('d', () => { expect(process.env.FAIL_D).toBeUndefined(); });\n");

let n = 0;
function run(env) {
  const out = `${process.cwd()}/${dir}/r${++n}.json`;
  spawnSync('npx', ['playwright', 'test', '-c', '.rejeu-essai/playwright.config.ts'], { cwd: web, env: { ...process.env, ...env, PLAYWRIGHT_JSON_OUTPUT_NAME: out }, stdio: 'ignore' });
  return readReport(out);
}
const startOf = (r) => r.specs.filter((s) => s.state === 'red' || s.state === 'notrun').map((s) => ({ key: s.key, state: s.state }));
const short = (list) => list.map((c) => `${c.cls}:${c.key.split(' › ').pop()}`).join(' ');

const scenarios = [
  { name: 'red then green', start: { FAIL_A: '1' }, replay: {}, want: 'unstable:a' },
  { name: 'red then red', start: { FAIL_A: '1' }, replay: { FAIL_A: '1' }, want: 'confirmed:a confirmed:b' },
  { name: 'not run then red', start: { FAIL_A: '1' }, replay: { FAIL_B: '1' }, want: 'unstable:a confirmed:b' },
  { name: 'not run then green', start: { FAIL_A: '1', FAIL_D: '1' }, replay: {}, want: 'unstable:d unstable:a' },
];
let bad = 0;
for (const sc of scenarios) {
  const start = run(sc.start);
  const notRun = start.specs.filter((s) => s.state === 'notrun').length;
  const got = short(sortFile(startOf(start), run(sc.replay)));
  const ok = notRun >= 1 && got === sc.want;
  if (!ok) bad++;
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${sc.name}: ${notRun} not run at the start (c, fixme, is not counted), sorted [${got}], expected [${sc.want}]`);
}
// a start whose file cannot be read is confirmed, whatever it holds
const lost = short(sortFile([{ key: 'x › y', state: 'red' }], { error: 'no report' }));
if (lost !== 'confirmed:y') { bad++; console.log(`FAIL no report: [${lost}]`); } else console.log('ok   no report: confirmed');
// an error outside a test at the replay, the target green: confirmed
const errored = short(sortFile([{ key: 'x › y', state: 'red' }], { specs: [{ key: 'x › y', state: 'green' }], errors: ['global setup failed'] }));
if (errored !== 'confirmed:y') { bad++; console.log(`FAIL error at the replay: [${errored}]`); } else console.log('ok   error outside a test at the replay: confirmed');
// several reports (one by lot): the cases of all of them, and a lot that was killed (no report) is confirmed
run({ FAIL_A: '1' });
run({ FAIL_D: '1' });
const listFile = `${dir}/e2e-runs.txt`;
const reports = [1, 2].map((k) => `${dir}/r${n - 2 + k}.json`);
writeFileSync(listFile, reports.join('\n') + '\n');
const two = collectBrowser(expectedRuns(dir));
const names = [...two.files.keys()].sort().join(' ');
if (two.bad.length || names !== 'alone.spec.ts serial.spec.ts') { bad++; console.log(`FAIL two lots: [${names}] bad [${two.bad.map((b) => b.key)}]`); } else console.log('ok   two lots: the red cases of both reports are read');
writeFileSync(listFile, [...reports, `${dir}/lot-3-killed.json`].join('\n') + '\n');
const killed = collectBrowser(expectedRuns(dir));
if (killed.bad.length !== 1 || !killed.bad[0].key.endsWith('lot-3-killed.json')) { bad++; console.log(`FAIL a lot killed: ${JSON.stringify(killed.bad)}`); } else console.log(`ok   a lot killed: confirmed (${killed.bad[0].detail})`);
writeFileSync(`${dir}/r-bad.json`, '{"suites": [');
const torn = collectBrowser([`${dir}/r-bad.json`]);
if (torn.bad.length !== 1) { bad++; console.log('FAIL unreadable report'); } else console.log(`ok   an unreadable report: confirmed (${torn.bad[0].detail.slice(0, 40)})`);
rmSync(dir, { recursive: true, force: true });
process.exit(bad ? 1 : 0);
