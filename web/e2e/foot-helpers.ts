import { expect, type Page } from '@playwright/test';

/** Opens the panel of « Comparer à » at the foot, where the settings of the curves on screen are; does nothing if it is open. */
export async function openCompare(page: Page) {
  const button = page.getByTestId('foot-compare-button');
  await expect(button).toBeVisible({ timeout: 30_000 });
  if ((await button.getAttribute('aria-expanded')) !== 'true') await button.click();
  await expect(page.getByTestId('foot-compare-panel')).toBeVisible();
}

/** Closes it: it stands over the curves. */
export async function closeCompare(page: Page) {
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('foot-compare-panel')).toBeHidden();
}

/** Takes one block of the panel (`foot-compare-1d`, `foot-marks-none`…) and closes it. */
export async function pickAtFoot(page: Page, testid: string) {
  await openCompare(page);
  await page.getByTestId(testid).click();
  await closeCompare(page);
}
