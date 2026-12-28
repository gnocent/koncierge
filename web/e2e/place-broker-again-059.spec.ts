import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The second click on a broker of the physical view opens its page, as on a rack or a machine: the loupe says so, and only the
// date and the window go along (`by`, `as` and `unit` of the map mean nothing on the page of a broker).
test.beforeEach(async ({ page }) => {
  await login(page);
});

const loupe = (page: Page) => page.getByTestId('zoom-loupe');

test('a broker of the drawing: the first click chooses, the loupe says it opens, the second opens the page', async ({ page }) => {
  await page.goto('/c/demo?unit=msgs');
  const tile = page.getByTestId('board-broker-2');
  await tile.click();
  await expect(page).toHaveURL(/lu=broker(:|%3A)2(&|$)/);
  await expect(loupe(page)).toHaveCount(1);
  await tile.click();
  await expect(page).toHaveURL(/\/c\/demo\/b\/2(\?|$)/);
  await expect(page).not.toHaveURL(/unit=|lu=/);
});

test('the table and the time: the chosen broker has its loupe, a second click opens its page', async ({ page }) => {
  await page.goto('/c/demo?as=table');
  const row = page.getByTestId('board-row-2');
  await row.click();
  await expect(loupe(page)).toHaveCount(1);
  await row.click();
  await expect(page).toHaveURL(/\/c\/demo\/b\/2(\?|$)/);
  await expect(page).not.toHaveURL(/as=/);

  await page.goto('/c/demo?as=time');
  const line = page.getByTestId('board-time-row-2').locator('rect.pick');
  await line.click();
  await expect(loupe(page)).toHaveCount(1);
  await line.click();
  await expect(page).toHaveURL(/\/c\/demo\/b\/2(\?|$)/);
});

test('a rack page: a second click on one of its brokers opens the page of the broker', async ({ page }) => {
  await page.goto('/c/demo/rack/dc-a');
  const tile = page.locator('[data-testid^="board-broker-"]').first();
  await tile.click();
  await expect(loupe(page)).toHaveCount(1);
  await tile.click();
  await expect(page).toHaveURL(/\/c\/demo\/b\/\d+(\?|$)/);
});

test('a crowd of more than 14 brokers: the small tile has its loupe too', async ({ page }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/dense');
  const tile = page.getByTestId('board-broker-5');
  await expect(tile).toBeVisible({ timeout: 60_000 });
  await tile.click();
  await expect(loupe(page)).toHaveCount(1);
  await tile.click();
  await expect(page).toHaveURL(/\/c\/dense\/b\/5(\?|$)/);
});
