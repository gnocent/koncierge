import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { crossingUrl } from './conso-helpers';

// v34 human pass, point 4: what a square of the crossing says when it is clicked at the foot of the screen (the native title was cut by the
// window) is the bubble of the application, which turns above the square when there is no room below, and so lies whole in the viewport.
test.use({ viewport: { width: 1280, height: 800 } });

test('a click on a tile at the foot of the screen leaves its bubble whole in the viewport', async ({ page }) => {
  test.setTimeout(150_000);
  await login(page);
  await page.goto(crossingUrl('gestes', 'history-sink', 'orders.history', 'tiles'));
  await expect(page.getByTestId('crossing-tile')).toHaveCount(200, { timeout: 90_000 });
  const tile = page.locator('i[data-testid="crossing-tile"]').last();
  // The tile goes to the very bottom of the window: no room under it.
  await tile.evaluate((el) => el.scrollIntoView({ block: 'end' }));
  await tile.click();
  const bubble = page.locator('.tip-bubble');
  await expect(bubble).toBeVisible();
  await expect(async () => {
    const [b, vp] = [await bubble.boundingBox(), page.viewportSize()!];
    expect(b).not.toBeNull();
    expect(b!.y).toBeGreaterThanOrEqual(0);
    expect(b!.x).toBeGreaterThanOrEqual(0);
    expect(b!.y + b!.height).toBeLessThanOrEqual(vp.height);
    expect(b!.x + b!.width).toBeLessThanOrEqual(vp.width);
  }).toPass({ timeout: 10_000 });
});

// v34 human pass, point 4: the switch of tiles and flow of the topic stays at its place when it is clicked, either way.
test('the switch of tiles and flow does not move when it is clicked', async ({ page }) => {
  test.setTimeout(150_000);
  await login(page);
  await page.goto(crossingUrl('gestes', 'history-sink', 'orders.history', 'tiles'));
  const tiles = page.getByTestId('crossing-sub-tiles');
  await expect(tiles).toBeVisible({ timeout: 90_000 });
  const y0 = (await tiles.boundingBox())!.y;
  await page.getByTestId('crossing-sub-flow').click();
  await expect(page.getByTestId('crossing-sub-flow')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(async () => Math.round((await tiles.boundingBox())?.y ?? -1)).toBe(Math.round(y0));
  await tiles.click();
  await expect(tiles).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(async () => Math.round((await page.getByTestId('crossing-sub-flow').boundingBox())?.y ?? -1)).toBe(Math.round(y0));
});
