import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';

// v34 C1.16: the screen of the Flow against the criteria of the lot: the drawing in a window of 1440 x 900, a page of one and a half
// windows at most, 35 commands at most beside the frame, the detail in the column on the right, « Liste » last, the bar on one line
// from 1280 px. Every geometry is read from the boxes, no wait is fixed.
const FLOW = '/c/demo/flow?level=topics';

async function open(page: Page, path = FLOW) {
  await login(page);
  await page.goto(path);
  await expect(page.getByTestId('flow')).toBeVisible();
}

test.describe('critères C1 : Flux', () => {
  test('1440 x 900: the drawing is wholly in the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const box = (await page.getByTestId('flow').getByTestId('flow-chart').boundingBox())!;
    expect(box.y, 'top of the drawing').toBeLessThan(900);
    expect(box.y + box.height, 'bottom of the drawing').toBeLessThanOrEqual(900);
  });

  test('1440 x 900: the first column takes the width of its labels, narrower than the room of the last one (A6)', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const w = await page.getByTestId('flow-columns').locator('.col').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().width));
    expect(w.length).toBeGreaterThan(1);
    expect(w[0], 'first column').toBeLessThanOrEqual(w[w.length - 1]);
  });

  test('1440 x 900: the page is one window and a half high at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const height = await page.evaluate(() => (document.scrollingElement ?? document.documentElement).scrollHeight);
    expect(height, 'height of the page').toBeLessThanOrEqual(1350);
  });

  test('1440 x 900: 35 commands at most in the screen, the drawing aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="flow"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('the lag unit and the animation switch stand in the header of the drawing, not in the bar', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await open(page);
    const drawing = page.getByTestId('flow');
    await expect(drawing.getByTestId('flow-animate')).toBeVisible();
    await expect(page.getByTestId('viewbar').getByTestId('flow-animate')).toHaveCount(0);
    await page.goto('/c/demo/flow?lag=time');
    await expect(page.getByTestId('flow')).toBeVisible();
    await expect(page.getByTestId('flow').getByTestId('flow-lag-unit')).toBeVisible();
    await expect(page.getByTestId('viewbar').getByTestId('flow-lag-unit')).toHaveCount(0);
  });

  test('« Liste » comes last of the views, and opens the table', async ({ page }) => {
    await open(page);
    const flowBox = (await page.getByTestId('flow-as-flow').boundingBox())!;
    const listBox = (await page.getByTestId('flow-as-table').boundingBox())!;
    expect(listBox.x, 'Liste after Flux').toBeGreaterThan(flowBox.x);
    await view(page, 'flow-as-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('flow-as-table')).toHaveAttribute('aria-pressed', 'true');
    await view(page, 'flow-as-flow');
    await expect(page).not.toHaveURL(/as=table/);
  });

  test('the detail of a node is in the column on the right', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    await page.locator('[data-testid^="flow-node-"]').first().locator('.name').first().click();
    const detail = page.getByTestId('side-panel').getByTestId('flow-panel');
    await expect(detail).toBeVisible();
    const side = (await page.getByTestId('side-panel').boundingBox())!;
    const drawing = (await page.getByTestId('flow').boundingBox())!;
    expect(side.x, 'the column starts right of the drawing').toBeGreaterThanOrEqual(drawing.x + drawing.width - 1);
  });

  for (const width of [1280, 1440, 1920]) {
    test(`${width} px: the bar of the view is on one line`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await open(page, '/c/demo/flow?view=physical&lag=time');
      const stacked = await page.getByTestId('viewbar').locator(':scope > *').evaluateAll((els) => {
        const rects = els.map((e) => e.getBoundingClientRect()).filter((r) => r.width > 1 && r.height > 1);
        return rects.some((a) => rects.some((b) => b !== a && b.top >= a.bottom - 1));
      });
      expect(stacked, 'an item starts under another').toBe(false);
    });
  }
});
