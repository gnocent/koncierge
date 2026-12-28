import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The Checks screen (0.59): `wide` is sound, `drift` has a broker apart. A gesture and a way out of the column.
test.beforeEach(async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
});

test('a sound cluster says nothing differs', async ({ page }) => {
  await page.goto('/c/wide/checks');
  await expect(page.getByTestId('checks-band')).toContainText('Rien ne s’écarte', { timeout: 45_000 });
  await expect(page.locator('[data-tile="bad"], [data-tile="warn"]')).toHaveCount(0);
});

test('a broker apart is chosen in the drawing, and the column leads to its settings', async ({ page }) => {
  await page.goto('/c/drift/checks');
  const tile = page.getByTestId('checks-brokers-broker_config_differs').locator('[data-tile="bad"], [data-tile="warn"], [data-tile="info"]').first();
  await expect(tile).toBeVisible({ timeout: 45_000 });
  await tile.click();
  await expect(page).toHaveURL(/[?&]lu=broker(%3A|:)\d+/);
  const id = decodeURIComponent(new URL(page.url()).searchParams.get('lu')!).split(':')[1];
  const side = page.getByTestId('checks-side');
  await expect(side.getByRole('heading')).toContainText(id);
  await side.locator(`a[href*="/b/${id}"]`).first().click();
  await expect(page).toHaveURL(new RegExp(`/c/drift/b/${id}\\?.*tab=config`));
});
