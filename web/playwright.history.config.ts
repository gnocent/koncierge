import { defineConfig, devices } from '@playwright/test';

// The one spec that runs on a demo server that is already up (e2e/history-v25.spec.ts), not on the shared server of the
// suite: this configuration starts nothing. KONCIERGE_HISTORY_URL is the address of the demo; the account is
// KONCIERGE_HISTORY_USER / KONCIERGE_HISTORY_PASSWORD (see the spec). It is run by `KONCIERGE_DEMO_SPEC=1 bash recette/demo-v25.sh`,
// which starts the demo, waits for its usual pass and calls: npx playwright test -c playwright.history.config.ts
export default defineConfig({
  testDir: './e2e',
  testMatch: 'history-v25.spec.ts',
  outputDir: 'test-results-history',
  timeout: 120_000,
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  use: {
    trace: 'retain-on-failure',
    locale: 'fr-FR',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1500, height: 950 } } }],
});
