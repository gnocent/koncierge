import { test, expect } from '@playwright/test';
import { login, scenario } from './helpers';

// The second click on a box of the topics, families and consumer groups screens: where the view has nothing to narrow, it opens the page
// that the menu holds, and the magnifying glass of the chosen box says so.

test.beforeEach(async ({ page }) => {
  await login(page);
  await scenario(page);
});

test('a family: the glass shows once it is chosen, a second click opens its topics', async ({ page }) => {
  await page.goto('/c/demo/org?tab=families');
  const basin = page.getByTestId('family-map').locator('[data-testid^="org-family-"]').last();
  const name = ((await basin.getAttribute('data-testid')) ?? '').replace('org-family-', '');
  await expect(basin.getByTestId('zoom-loupe')).toHaveCount(0);
  await basin.click();
  await expect(basin.getByTestId('zoom-loupe')).toBeVisible();
  await basin.click();
  await expect(page).toHaveURL(/tab=topics/);
  await expect(page).toHaveURL(new RegExp(`family=${encodeURIComponent(name).replace(/\./g, '\\.')}`));
});

test('a topic of the table: the glass shows once it is chosen, a second click on the row opens the topic', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&as=table');
  const row = page.getByTestId('org-topics').locator('tbody tr').first();
  await row.locator('td').nth(2).click();
  await expect(row.getByTestId('zoom-loupe')).toBeVisible();
  await row.locator('td').nth(2).click();
  await expect(page).toHaveURL(/\/c\/demo\/t\//);
});

test('a consumer group of the table: the second click opens its page', async ({ page }) => {
  await page.goto('/c/demo/org?tab=groups&as=table');
  const row = page.getByTestId('org-groups').locator('tbody tr').first();
  await row.locator('td').nth(2).click();
  await expect(row.getByTestId('zoom-loupe')).toBeVisible();
  await row.locator('td').nth(2).click();
  await expect(page).toHaveURL(/\/c\/demo\/g\//);
});

test('a consumer group of the drawing: the glass shows on the chosen box, a second click opens its page', async ({ page }) => {
  await page.goto('/c/demo/org?tab=groups');
  const box = page.locator('[data-testid="groups-row"], [data-testid="groups-tile"]').first();
  await box.click();
  await expect(box.getByTestId('zoom-loupe')).toBeVisible();
  await box.click();
  await expect(page).toHaveURL(/\/c\/demo\/g\//);
});
