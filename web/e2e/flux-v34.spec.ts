import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { line } from './flow-panel';
import { view } from './frame-helpers';

// v34 C1.16, on the screen of 0.59: the drawing in a window of 1440 x 900, a page of one and a half windows at most, 35 commands at
// most beside the card, the detail in the column on the right, « Tableau » last, the line of choice on one line from 1280 px.
// Gone: the columns of the old drawing and their widths, the unit of the lag.
async function open(page: Page, path = '/c/demo/flow?level=topics') {
  await login(page);
  await page.goto(path);
  await expect(line(page, 'group', 'billing')).toBeVisible();
}

test.describe('critères C1 : Flux', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
  });

  test('1440 x 900: the drawing is wholly in the first screen, the page one window and a half high at most', async ({ page }) => {
    await open(page);
    const box = (await page.getByTestId('flow').boundingBox())!;
    expect(box.y + box.height, 'bottom of the card').toBeLessThanOrEqual(900);
    const height = await page.evaluate(() => (document.scrollingElement ?? document.documentElement).scrollHeight);
    expect(height, 'height of the page').toBeLessThanOrEqual(1350);
  });

  test('1440 x 900: 35 commands at most in the screen, the drawing aside', async ({ page }) => {
    await open(page);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="flow"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('the animation switch stands in the card of the drawing; « Tableau » comes last of the views', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('flow').getByTestId('flow-animate')).toBeVisible();
    const flowBox = (await page.getByTestId('flow-as-flow').boundingBox())!;
    const listBox = (await page.getByTestId('flow-as-table').boundingBox())!;
    expect(listBox.x, 'Tableau after Dessin').toBeGreaterThan(flowBox.x);
    await view(page, 'flow-as-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('flow-as-table')).toHaveAttribute('aria-pressed', 'true');
    await view(page, 'flow-as-flow');
    await expect(page).not.toHaveURL(/as=table/);
  });

  test('the detail of an object is in the column on the right', async ({ page }) => {
    await open(page);
    await line(page, 'group', 'billing').click();
    const side = (await page.getByTestId('flow-detail').boundingBox())!;
    const drawing = (await page.getByTestId('flow').boundingBox())!;
    expect(side.x, 'the column starts right of the drawing').toBeGreaterThanOrEqual(drawing.x + drawing.width - 1);
  });

  for (const width of [1280, 1440, 1920]) {
    test(`${width} px: the line of choice is on one line`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await open(page);
      const axis = (await page.getByTestId('flow-by-family').boundingBox())!;
      const table = (await page.getByTestId('flow-as-table').boundingBox())!;
      expect(Math.abs(axis.y + axis.height / 2 - (table.y + table.height / 2))).toBeLessThan(axis.height / 2);
    });
  }
});
