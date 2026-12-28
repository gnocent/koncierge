import { expect, test } from '@playwright/test';
import { login, scenario } from './helpers';

// Revue du 26/12: a second click on a thing that is already chosen opens its page when the menu of the screen holds it.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('connect: a second click on the connector chosen opens it', async ({ page }) => {
  await page.goto('/c/atelier/connect');
  const row = page.getByTestId('connect-row').first();
  const name = (await row.getAttribute('data-connector'))!;
  await row.click();
  await expect(page).toHaveURL(new RegExp(`peek=${encodeURIComponent(name)}`));
  await row.click();
  await expect(page).toHaveURL(new RegExp(`/c/atelier/connect/[^/]+/${encodeURIComponent(name)}`));
});

test('streams: a second click on the application chosen opens it', async ({ page }) => {
  await page.goto('/c/streams/streams');
  const row = page.getByTestId('stream-row').first();
  const app = (await row.getAttribute('data-app'))!;
  await row.click();
  await expect(page).toHaveURL(/lu=app/);
  await row.click();
  await expect(page).toHaveURL(new RegExp(`/c/streams/streams/${encodeURIComponent(app)}`));
});

test('compare: a second click on the line open goes to the page of the broker', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
  const first = page.getByTestId('compare-by-rack').locator('[data-testid^="compare-broker-"]:not([aria-label*="parti"])').first();
  await first.click();
  await expect(page).toHaveURL(/open=b\d+/);
  await first.click();
  await expect(page).toHaveURL(/\/c\/demo\/b\/\d+/);
});

test('moves: a second click on a machine of the drawing opens its page', async ({ page }) => {
  await page.goto('/c/atelier/moves');
  const giver = page.locator('[data-testid^="move-crowd-giver-"]').first();
  test.skip((await giver.count()) === 0, 'no job under way to draw the machines');
  await giver.click();
  await giver.click();
  await expect(page).toHaveURL(/\/c\/atelier\/(machine|m)\//);
});
