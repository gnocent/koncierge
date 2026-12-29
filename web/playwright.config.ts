import { readFileSync } from 'node:fs';
import { defineConfig, devices } from '@playwright/test';
import { baseURL, portBase } from './e2e/ports';
import { suiteZone } from './e2e/zone';

// The specs that suppose a young server (e2e/young-server.txt, which says why): KONCIERGE_E2E_YOUNG=only runs them alone, in the
// order of that list, =skip runs the others; unset, the whole suite as before.
const young = readFileSync(new URL('./e2e/young-server.txt', import.meta.url), 'utf8')
  .split('\n')
  .map((l) => l.trim())
  .filter((l) => l && !l.startsWith('#'))
  .map((f) => `**/${f}`);
const youngMode = process.env.KONCIERGE_E2E_YOUNG;
// The tests that carry `@measure` in their title (e2e/measure.ts): KONCIERGE_E2E_MEASURE=only plays them alone.
const measureOnly = process.env.KONCIERGE_E2E_MEASURE === 'only';

// End-to-end smoke tests of the UI embedded in koncierge, against a local
// instance started by e2e/serve.sh. Run with: npm run test:e2e
//
// The ports come from e2e/ports.ts (KONCIERGE_E2E_PORT_BASE, 18094 by default): with another base, several worktrees run
// the suite at the same time, each with its own server, scripted model, temporary directory and results directory.
// The bootstrap password of the `admin` account is shared with serve.sh
// (which starts the server with it) through the environment.
process.env.KONCIERGE_BOOTSTRAP_PASSWORD ??= 'koncierge-e2e-bootstrap';
// The hours of the suite: the server (serve.sh), the node of the tests and the browser all live in the same zone (e2e/zone.ts).
process.env.TZ = suiteZone;

const chromium = { name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1500, height: 950 } } };

export default defineConfig({
  testDir: './e2e',
  globalSetup: './e2e/ready.ts',
  ...(youngMode === 'skip' ? { testIgnore: young } : {}),
  // The results directory is emptied at the start of a run: one per base, so that a second run does not empty the first's.
  ...(measureOnly ? { grep: /@measure/ } : {}),
  outputDir: portBase === 18094 ? 'test-results' : `test-results-${portBase}`,
  timeout: 30_000,
  fullyParallel: false,
  workers: 1,
  // PLAYWRIGHT_JSON_OUTPUT_NAME (set by scripts/verif.sh): a JSON report beside the list, which scripts/rejeu.mjs reads to replay the red cases.
  reporter: process.env.PLAYWRIGHT_JSON_OUTPUT_NAME ? [['list'], ['json']] : [['list']],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    locale: 'fr-FR',
    timezoneId: suiteZone,
  },
  // One project by young spec: Playwright plays the projects in their order, but the files of a project by name.
  projects: youngMode === 'only' ? young.map((testMatch) => ({ ...chromium, testMatch })) : [chromium],
  webServer: {
    command: 'bash e2e/serve.sh',
    url: `${baseURL}/healthz`,
    timeout: 240_000,
    reuseExistingServer: false,
    stdout: 'pipe',
    // SIGTERM, not the default SIGKILL: serve.sh then removes its temporary directory.
    gracefulShutdown: { signal: 'SIGTERM', timeout: 5000 },
  },
});
