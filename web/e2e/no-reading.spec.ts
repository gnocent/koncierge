import { expect, test } from '@playwright/test';
import { login } from './helpers';

// A cluster that can never be read (its address is closed) has no first reading: the screen says so, and
// still shows what does not need one, the collection that fails.
test('without a first reading the page shows the problem of the collection under the wait', async ({ page }) => {
  await login(page);
  await page.goto('/c/closed');
  await expect(page.getByTestId('first-reading')).toContainText('Première lecture en cours');
  const early = page.getByTestId('early-issues');
  await expect(early.getByTestId('issue-collection_failed')).toBeVisible({ timeout: 30_000 });
  await expect(early.getByTestId('issue-collection_failed')).toContainText('Collecte en échec');
  await expect(page.getByTestId('first-reading')).toBeVisible();
  // No figure of a fleet that was never read.
  await expect(early.locator('.figures')).toHaveCount(0);
});

test('the API serves the problems of a cluster never read, and keeps the 503 of its map', async ({ page }) => {
  await login(page);
  const request = page.request;
  await expect
    .poll(async () => {
      const r = await request.get('/api/v1/clusters/closed/issues');
      const body = r.ok() ? await r.json() : {};
      return `${r.status()} ${body.reading} ${(body.items ?? []).map((i: { kind: string }) => i.kind).join(',')}`;
    }, { timeout: 30_000 })
    .toMatch(/^200 false .*collection_failed/);
  expect((await request.get('/api/v1/clusters/closed/map')).status()).toBe(503);
});
