import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The server of Koncierge that does not answer (v29, lot I1, figure 3): a neutral grey
// strip, never a failure of a cluster; the pastille says "inconnue"; the content stays, readable; everything comes back by itself.

test.beforeEach(() => {
  test.setTimeout(120_000);
});

test('API calls cut in the browser: the grey strip, the pastille unknown, the content kept; all comes back', async ({ page }) => {
  await login(page, 'sain');
  const badge = page.getByTestId('health-badge');
  await expect(badge).toHaveAttribute('data-level', 'ok');
  await page.route('**/api/v1/**', (route) => route.abort());
  // The next reading of the health fails.
  const strip = page.getByTestId('server-down');
  await expect(strip).toBeVisible({ timeout: 40_000 });
  await expect(strip).toContainText('le serveur ne répond plus');
  await expect(strip).toContainText('depuis');
  await expect(strip).toContainText('ne dit rien de l’état des clusters');
  await expect(badge).toHaveAttribute('data-level', 'unknown');
  await expect(badge).toContainText('inconnue');
  // The content stays, readable.
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
  // It is neither red nor orange: its words are the server's, not a cluster's.
  await expect(strip).not.toContainText('Surveillance compromise');
  // The three messages are told apart: the one of a mute broker or a refused source never reads like this one.
  await badge.hover();
  await expect(page.locator('.tip-bubble')).toContainText('le serveur ne répond plus');
  // It comes back by itself.
  await page.unroute('**/api/v1/**');
  await expect(strip).toBeHidden({ timeout: 90_000 });
  await expect(badge).toHaveAttribute('data-level', 'ok');
});

test('the button tries again at once', async ({ page }) => {
  await login(page, 'sain');
  await page.route('**/api/v1/koncierge/health', (route) => route.abort());
  const strip = page.getByTestId('server-down');
  await expect(strip).toBeVisible({ timeout: 40_000 });
  await page.unroute('**/api/v1/koncierge/health');
  await page.getByTestId('server-down-retry').click();
  await expect(strip).toBeHidden({ timeout: 15_000 });
});
