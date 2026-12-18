import { test, expect } from '@playwright/test';
import { login } from './helpers';

// A tab nobody looks at asks nothing; back on screen, it asks once at once. Requests are counted, never timed.
test('a hidden tab makes no health call, and one when it is shown again', async ({ page }) => {
  await login(page);
  await page.addInitScript(() => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => (window as unknown as { __vis: string }).__vis });
    (window as unknown as { __vis: string }).__vis = 'hidden';
  });
  let calls = 0;
  page.on('request', (r) => {
    if (r.url().includes('/api/v1/koncierge/health')) calls++;
  });
  await page.goto('/');
  await page.waitForLoadState('networkidle');
  expect(calls).toBe(0);

  const show = () =>
    page.evaluate(() => {
      (window as unknown as { __vis: string }).__vis = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));
    });
  await show();
  await expect.poll(() => calls).toBe(1);
  // Shown again while already shown: nothing more.
  await show();
  await page.waitForLoadState('networkidle');
  expect(calls).toBe(1);
});
