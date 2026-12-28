import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// « Comparer à » at the foot: one button for the settings of the curves on screen, written in the address as they are.

const REPLAY = 'kafka4-replay'; // 72 hours of history (serve.sh): the day before can be read
const HISTORY = `/c/${REPLAY}/t/prod.commandes?tab=curves&win=24h`;

/** The replay is over when the last hour of the series has points. */
async function replayed(page: Page) {
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${REPLAY}/curve?kind=topic_end&key=prod.commandes&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points ?? []).length : 0;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a page without a curve has no control of comparison', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics');
  await expect(page.getByTestId('band-pill')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('foot-compare-button')).toHaveCount(0);
});

test('on the history of a topic the foot sets the comparison and the usual, and says what is on', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // The replay has less than the 7 days of a usual: its reading is left pending, so the band stays asked for.
  await page.route('**/usual-band?*', () => {});
  await page.goto(HISTORY);
  const button = page.getByTestId('foot-compare-button');
  const curve = page.getByTestId('curve-topic_end');
  await expect(button).toContainText('Comparer à : rien', { timeout: 30_000 });
  await expect(button).toHaveAttribute('aria-expanded', 'false');
  await button.click();
  await expect(button).toHaveAttribute('aria-expanded', 'true');
  await page.getByTestId('foot-compare-1d').click();
  await expect(page).toHaveURL(/[?&]cmp=1d(&|$)/);
  await expect(curve.getByTestId('curve-cmp-line').first()).toBeVisible({ timeout: 30_000 });
  await expect(button).toContainText('Comparer à : veille');
  await page.getByTestId('foot-usual-band').click();
  await expect(page).toHaveURL(/[?&]usual=band(&|$)/);
  await expect(page).toHaveURL(/[?&]cmp=1d(&|$)/);
  await expect(button).toContainText('Comparer à : veille, habituel');
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('foot-compare-panel')).toBeHidden();
  await expect(button).toBeFocused();
  await expect(button).toHaveAttribute('aria-expanded', 'false');

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(button).toBeVisible();
  const wider = () => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  await expect.poll(wider).toBeLessThanOrEqual(0);
  await button.click();
  await expect(page.getByTestId('foot-compare-panel')).toBeVisible();
  const box = (await page.getByTestId('foot-compare-panel').boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});
