import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// A narrow window: the page itself never scrolls sideways. What lacks room goes to the next line of its card.
const wide = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test('the past of a topic on a tablet: the field of a partition goes under the filters and the signs', async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 1000 });
  await login(page);
  await page.goto('/c/demo/t/clickstream?tab=activity');
  await expect(page.getByTestId('topic-past-partition-entry')).toBeVisible({ timeout: 30_000 });
  expect(await wide(page)).toBeLessThanOrEqual(0);
});

test('the curves of a broker on a phone: what has no data goes under the scale of the heatmap', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.goto('/c/agents/b/1?tab=health&view=curves');
  await expect(page.getByTestId('heat-legend').first()).toBeVisible({ timeout: 30_000 });
  expect(await wide(page)).toBeLessThanOrEqual(0);
});
