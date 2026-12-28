import { expect, test } from '@playwright/test';
import { login } from './helpers';

// Revue du 26/12: the button of the columns leaves with the table, and a second click on a cluster enters it.
test('drawing, table, three times: one button of the columns in the table, none in the drawing', async ({ page }) => {
  await login(page);
  for (const url of ['/', '/c/demo/org?tab=topics']) {
    await page.goto(url);
    const columns = page.locator('[data-testid$="-columns"]');
    for (let i = 0; i < 3; i++) {
      await page.getByRole('button', { name: 'Tableau', exact: true }).first().click();
      await expect(columns).toHaveCount(1);
      await page.getByRole('button', { name: 'Dessin', exact: true }).first().click();
      await expect(columns).toHaveCount(0);
    }
  }
});

test('a second click on a cluster of the fleet enters it, in the drawing and in the table', async ({ page }) => {
  await login(page);
  await page.goto('/');
  const block = page.locator('[data-row]').first();
  const id = (await block.getAttribute('data-row'))!;
  await block.click();
  await expect(page).toHaveURL(new RegExp(`cluster=${id}`));
  await block.click();
  await expect(page).toHaveURL(new RegExp(`/c/${id}(\\?|$)`));
  await page.goto(`/?as=table&cluster=${id}`);
  await page.getByTestId(`fleet-table-row-${id}`).click();
  await expect(page).toHaveURL(new RegExp(`/c/${id}(\\?|$)`));
});
