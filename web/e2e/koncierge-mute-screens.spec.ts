import { test, expect } from '@playwright/test';
import { login } from './helpers';

// With a broker that says nothing (`mute`: broker 7 falls silent from the fifth second on), every screen of the first level of a cluster
// still draws itself: its title, its content, and no state of failure (v29, lot I1, the criterion "Santé" and the test "broker muet" of
// the plan). The Go test of the routes (internal/clusters/mute_routes_test.go) holds the same for the API.

test.beforeEach(() => {
  test.setTimeout(240_000);
});

const screens = ['', '/org', '/flow', '/events', '/compare', '/alerts', '/moves', '/replays', '/messages', '/security', '/schemas', '/connect', '/streams', '/journal'];

test('every first-level screen of a cluster with a mute broker shows its title and its content, without a failure', async ({ page }) => {
  await login(page);
  // The collection has set broker 7 aside.
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/mute/brokers');
        return r.ok() && !!((await r.json()).brokers as { id: number; stale_since?: number }[]).find((b) => b.id === 7)?.stale_since;
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toBe(true);
  const failures: string[] = [];
  for (const screen of screens) {
    await page.goto(`/c/mute${screen}`);
    // The title is the name of the cluster in the header, and the content is drawn in the main part.
    await expect(page.getByTestId('cluster-toggle')).toContainText('Mute');
    await expect(page.locator('main')).not.toBeEmpty();
    await expect.poll(async () => ((await page.locator('main').innerText()).trim().length), { timeout: 20_000 }).toBeGreaterThan(20);
    // Let the first readings of the page come.
    await page.waitForTimeout(2500);
    const text = await page.locator('main').innerText();
    if (/Erreur\s*:/.test(text)) failures.push(`${screen || '/'}: ${text.match(/Erreur\s*:[^\n]*/)?.[0]}`);
  }
  expect(failures, `screens in a state of failure:\n${failures.join('\n')}`).toEqual([]);
});
