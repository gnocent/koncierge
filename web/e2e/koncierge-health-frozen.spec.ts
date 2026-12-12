import { test, expect } from '@playwright/test';
import { login } from './helpers';

// A server that is frozen (it takes the request and never answers) raises "down" like a server that is stopped: the reading of the health is
// given up after 10 s, and the grey strip says what is known. It comes back by itself when the server answers again.

test.beforeEach(() => {
  test.setTimeout(120_000);
});

test('a health route that never answers raises the grey strip after the delay, and all comes back', async ({ page }) => {
  await login(page, 'sain');
  const badge = page.getByTestId('health-badge');
  await expect(badge).toHaveAttribute('data-level', 'ok');
  // The request is taken and never answered (no fulfil, no abort, no continue).
  await page.route('**/api/v1/koncierge/health', () => new Promise(() => {}));
  const strip = page.getByTestId('server-down');
  await expect(strip).toBeVisible({ timeout: 45_000 });
  await expect(strip).toContainText('le serveur ne répond plus');
  await expect(badge).toHaveAttribute('data-level', 'unknown');
  await page.unroute('**/api/v1/koncierge/health');
  await page.getByTestId('server-down-retry').click();
  await expect(strip).toBeHidden({ timeout: 30_000 });
  await expect(badge).toHaveAttribute('data-level', 'ok');
});
