import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The captures of H4.14 (close of the lot H) at 1280 and 1500: taken only on demand (KONCIERGE_CAPTURES_H4=1), from the real simulator.
test.describe('captures', () => {
  test.skip(!process.env.KONCIERGE_CAPTURES_H4, 'the captures are taken with KONCIERGE_CAPTURES_H4=1');
  test('the five screens of the lot H and the login at 1280 and 1500', async ({ page }) => {
    test.setTimeout(240_000);
    const widths = [[1280, 800], [1500, 900]] as const;
    for (const [w, h] of widths) {
      await page.setViewportSize({ width: w, height: h });
      await page.goto('/');
      await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
      await page.screenshot({ path: `../captures/v34-H4/${w}-connexion.png`, fullPage: true });
    }
    await login(page, 'supa');
    for (const [w, h] of widths) {
      await page.setViewportSize({ width: w, height: h });
      for (const [name, path, ready] of [
        ['parc', '/', 'fleet-summary-sentence'],
        ['sante', '/koncierge/health', 'screen'],
        ['droits', '/koncierge/rights', 'screen'],
        ['reglages', '/settings?section=teams', 'settings-view-sections'],
        ['courriers-brouillons', '/courriers', 'screen'],
        ['courriers-envoyes', '/courriers?tab=sent', 'screen'],
      ] as const) {
        await page.goto(path);
        await expect(page.getByTestId(ready).first()).toBeVisible();
        await page.waitForTimeout(1500);
        await page.screenshot({ path: `../captures/v34-H4/${w}-${name}.png`, fullPage: true });
      }
    }
  });
});
