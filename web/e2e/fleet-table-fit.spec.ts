import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The Table view of the home at 1280 px: no cell is cut (an ellipsis and a bubble stand for what cannot fit, but the version of
// Kafka and the environment tell their whole word here).

test('the Table view at 1280 px: no cell of a cluster row is cut', async ({ page }) => {
  await login(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?as=table');
  await expect(page.getByTestId('fleet-table')).toBeVisible();
  const cut = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid="fleet-table"] tbody td')]
      .filter((td) => td.scrollWidth > td.clientWidth)
      .map((td) => `${(td.closest('tr') as HTMLElement).dataset.testid}: ${td.textContent?.trim()} (${td.scrollWidth}>${td.clientWidth})`),
  );
  expect(cut).toEqual([]);
});
