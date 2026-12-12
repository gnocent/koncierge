import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Lot E4, step 38c (figure 1c): a cluster that no longer answers. The collection keeps its last reading and the list carries its date (`at`): the
// cards are greyed and a banner says the hour of that reading. The real answer of the preset streams33 is taken and its date put back by 13 minutes
// (no cluster of serve.sh is unreachable with applications: `perdu` has no live reading at all); nothing else of the answer is written by hand.

test('a reading that is 13 minutes old greys the cards and says its hour; a fresh one says nothing', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  // The preset replays 72 hours at the start: its readings carry the dates of that replay until it has caught up with the clock.
  await expect
    .poll(async () => Date.now() - (await (await page.request.get('/api/v1/clusters/streams33/streams')).json()).at < 60_000, { timeout: 120000 })
    .toBe(true);
  await page.goto('/c/streams33/streams');
  await expect(page.getByTestId('stream-row').first()).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('streams-state-stale')).toHaveCount(0);
  await expect(page.getByTestId('streams-cards')).not.toHaveClass(/stale/);

  await page.route(/\/api\/v1\/clusters\/streams33\/streams(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.at = body.now_ms - 13 * 60_000; // the age is told against the date of the server, not the clock of the browser
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/streams33/streams');
  const banner = page.getByTestId('streams-state-stale');
  await expect(banner).toBeVisible({ timeout: 120000 });
  await expect(banner).toContainText(/^Relevé de \d\d:\d\d : le cluster ne répond plus depuis 1[34] min/);
  await expect(page.getByTestId('streams-cards')).toHaveClass(/stale/);
  await expect(page.getByTestId('stream-row').first()).toBeVisible();
  await expect(page.getByTestId('stream-open').first()).toBeVisible();

  await page.goto('/c/streams33/streams?as=table');
  await expect(page.getByTestId('streams-state-stale')).toBeVisible({ timeout: 60000 });
  await expect(page.getByTestId('streams-table')).toBeVisible();
});
