import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { view } from './frame-helpers';
import { streamUrl } from './conso-helpers';

// v34 C1.28: the screens of Streams against the criteria of the lot, on the preset `streams`: the cards of office and the list last,
// the three panes of the application (each draws its own blocks), the first screen in a window of 1440 x 900, 35 commands at most
// beside the frame, the bar on one line from 1280 px. Every geometry is read from the boxes, no wait is fixed.
const CL = 'streams';
const LIST = `/c/${CL}/streams`;
const APP = 'orders-enricher';
// The cluster whose application has the boxes of v33 (the curve of the lag, the barrel of a store, the checks): streams-drawing.spec.ts and
// streams-v33-checks.spec.ts read them there, with the time the first collection takes.
const CL33 = 'streams33';

async function open(page: Page, path: string, ready: string) {
  await login(page);
  await page.goto(path);
  await expect(page.getByTestId(ready).first()).toBeVisible();
}

const commands = (page: Page) =>
  page.getByTestId('screen').locator('button:visible, a:visible, input:visible, select:visible').count();

const onOneLine = (loc: ReturnType<Page['locator']>) =>
  loc.locator(':scope > *').evaluateAll((els) => {
    const rects = els.map((e) => e.getBoundingClientRect()).filter((r) => r.width > 1 && r.height > 1);
    return !rects.some((a) => rects.some((b) => b !== a && b.top >= a.bottom - 1));
  });

test.describe('critères C1 : liste Streams', () => {
  test('the cards come first, the table is the last view and opens on a click', async ({ page }) => {
    await open(page, LIST, 'streams-cards');
    await expect(page.getByTestId('streams-table')).toHaveCount(0);
    await expect(page.getByTestId('streams-view-draw')).toHaveAttribute('aria-pressed', 'true');
    const draw = (await page.getByTestId('streams-view-draw').boundingBox())!;
    const table = (await page.getByTestId('streams-view-table').boundingBox())!;
    expect(table.x, 'the table after the cards').toBeGreaterThan(draw.x);
    await view(page, 'streams-view-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('streams-table')).toBeVisible();
    await expect(page.getByTestId('stream-row')).toHaveCount(0);
    await view(page, 'streams-view-draw');
    await expect(page).not.toHaveURL(/as=table/);
    await expect(page.getByTestId('streams-cards')).toBeVisible();
  });

  test('1440 x 900: the band and the first cards are in the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, LIST, 'streams-cards');
    const band = (await page.getByTestId('streams-band').boundingBox())!;
    expect(band.y + band.height, 'bottom of the band').toBeLessThanOrEqual(900);
    const card = (await page.getByTestId('streams-cards').locator(':scope > *').first().boundingBox())!;
    expect(card.y, 'top of the first card').toBeLessThan(900);
    expect(card.y + card.height, 'bottom of the first card').toBeLessThanOrEqual(900);
  });

  test('1440 x 900: 35 commands at most in the screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, LIST, 'streams-cards');
    const n = await commands(page);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  for (const width of [1280, 1440, 1920]) {
    test(`${width} px: the bar of the views is on one line`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await open(page, `${LIST}?as=table`, 'streams-table');
      const bar = page.getByTestId('streams-view-draw').locator('xpath=ancestor::div[1]');
      expect(await onOneLine(bar), 'an item starts under another').toBe(true);
    });
  }
});

test.describe('critères C1 : application Streams', () => {
  test('the opening pane is the health: its blocks are drawn, the others are not', async ({ page }) => {
    await open(page, streamUrl(CL, APP), 'stream-tiles');
    await expect(page.getByTestId('stream-tab-activity')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('stream-life')).toBeVisible();
    await expect(page.getByTestId('stream-drawing')).toHaveCount(0);
    await expect(page.getByTestId('stream-presence')).toHaveCount(0);
    await expect(page).not.toHaveURL(/view=/);
  });

  test('the members pane draws the instances, and none of the summary', async ({ page }) => {
    await open(page, streamUrl(CL, APP, 'members'), 'stream-presence');
    await expect(page.getByTestId('stream-tab-members')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('stream-drawing')).toHaveCount(0);
    await expect(page.getByTestId('stream-life')).toHaveCount(0);
  });

  test('the health pane draws the life and the checks, and none of the others', async ({ page }) => {
    test.setTimeout(180_000);
    await open(page, streamUrl(CL33, APP, 'activity'), 'stream-life');
    await expect(page.getByTestId('stream-tiles')).toBeVisible({ timeout: 120_000 });
    await expect(page.getByTestId('stream-tab-activity')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('stream-drawing')).toHaveCount(0);
    await expect(page.getByTestId('stream-presence')).toHaveCount(0);
  });

  test('the header and the indicators stay above every pane', async ({ page }) => {
    await open(page, streamUrl(CL, APP, 'summary'), 'stream-drawing');
    for (const pane of ['members', 'activity', 'summary']) {
      await page.getByTestId(`stream-tab-${pane}`).click();
      await expect(page.getByTestId('stream-name')).toHaveText(APP);
      await expect(page.getByTestId('stream-indicators')).toBeVisible();
    }
    await expect(page.getByTestId('stream-drawing')).toBeVisible();
  });

  test('1440 x 900: the drawing starts in the first screen, with 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, streamUrl(CL, APP, 'summary'), 'stream-drawing');
    const box = (await page.getByTestId('stream-drawing').boundingBox())!;
    expect(box.y, 'top of the drawing').toBeLessThan(900);
    const n = await commands(page);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('a box of the drawing opens its detail in the column on the right, and the close button empties it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, streamUrl(CL, APP, 'summary'), 'stream-drawing');
    await page.locator('[data-testid="stream-source"]').first().click();
    const panel = page.getByTestId('side-panel').getByTestId('stream-node-panel');
    await expect(panel).toBeVisible();
    await expect(page).toHaveURL(/lu=src/);
    const side = (await page.getByTestId('side-panel').boundingBox())!;
    const drawing = (await page.getByTestId('stream-drawing').boundingBox())!;
    expect(side.x, 'the column starts right of the drawing').toBeGreaterThanOrEqual(drawing.x + drawing.width - 1);
    await panel.getByTestId('stream-node-close').click();
    await expect(page).not.toHaveURL(/lu=/);
    // The column goes back to what the page shows by itself.
    await expect(panel).not.toHaveAttribute('data-kind', 'src');
  });

  for (const width of [1280, 1440, 1920]) {
    test(`${width} px: the acts at the foot of the column are on one line`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await open(page, streamUrl(CL, APP, 'summary'), 'stream-drawing');
      expect(await onOneLine(page.getByTestId('side-foot')), 'an item starts under another').toBe(true);
    });
  }
});

// The presence of the instances in the members pane. The history of `streams33` is a replay of 72 hours: shorter than the week.
test.describe('R34 C18: présence des membres', () => {
  test('72 hours of history: one line by instance, each with the time it ran', async ({ page }) => {
    test.setTimeout(180_000);
    await open(page, streamUrl(CL33, APP, 'members'), 'stream-presence');
    const drawing = page.getByTestId('stream-presence');
    expect(await drawing.getByTestId('stream-presence-instance').count(), 'one line by instance').toBeGreaterThan(0);
    await expect(drawing.locator('svg rect.span').first()).toBeVisible();
  });

  test('the presence is part of the members pane only', async ({ page }) => {
    test.setTimeout(180_000);
    await open(page, streamUrl(CL33, APP, 'activity'), 'stream-life');
    await expect(page.getByTestId('stream-presence')).toHaveCount(0);
  });
});

// The geometry of the members pane, in a window of 1440 x 900.
test.describe('R34 C19: géométrie de la présence', () => {
  test('1440 x 900: the drawing is in the width of the page, 35 commands at most', async ({ page }) => {
    test.setTimeout(180_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, streamUrl(CL33, APP, 'members'), 'stream-presence');
    const drawing = page.getByTestId('stream-presence');
    const scroll = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(scroll, 'no horizontal scroll').toBeLessThanOrEqual(0);
    const box = (await drawing.boundingBox())!;
    expect(box.x + box.width, 'right edge of the drawing').toBeLessThanOrEqual(1440);
    expect(box.y, 'top of the drawing').toBeLessThan(900);
    const svg = (await drawing.locator('svg.draw').boundingBox())!;
    expect(svg.width, 'the drawing uses its width').toBeGreaterThan(box.width * 0.9);
    const n = await commands(page);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });
});
