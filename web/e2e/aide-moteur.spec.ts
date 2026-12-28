import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The engine of the on-screen explanation (0.60 e2): veil, lit zone, bubble. Opened here by `?hl=<anchor>`, the way the assistant
// points at a zone; the button comes with e3. `demo`, the path view of the Flow.
const PATH = '/c/demo/flow?view=path';
const bubble = (page: Page) => page.getByTestId('aide-bulle');

const ready = async (page: Page, hl = 'resume') => {
  await page.goto(`${PATH}&hl=${hl}`);
  await expect(page.getByTestId('flow-path')).toBeVisible({ timeout: 30_000 });
  await expect(bubble(page)).toBeVisible();
};

const inWindow = async (page: Page) => {
  const b = (await bubble(page).boundingBox())!;
  const v = page.viewportSize()!;
  expect(b.x).toBeGreaterThanOrEqual(0);
  expect(b.y).toBeGreaterThanOrEqual(0);
  expect(b.x + b.width).toBeLessThanOrEqual(v.width);
  expect(b.y + b.height).toBeLessThanOrEqual(v.height);
  return b;
};

test.beforeEach(async ({ page }) => {
  await login(page);
});

for (const width of [1440, 390]) {
  test(`${width} px: the bubble opens on the zone of the address, whole in the window, and the address is cleaned`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await ready(page);
    await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume');
    await expect(page.getByTestId('aide-voile')).toBeVisible();
    await expect(bubble(page)).toBeFocused();
    await expect(page).not.toHaveURL(/hl=/);
    const b = await inWindow(page);
    if (width < 800) expect(Math.round(b.width)).toBe(width - 16);
    else expect(Math.round(b.width)).toBe(330);
  });

  test(`${width} px: Next, Previous and the arrows walk the zones, the last one says Done`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await ready(page);
    await expect(page.getByTestId('aide-precedent')).toBeDisabled();
    await page.getByTestId('aide-suivant').click();
    await expect(bubble(page)).not.toHaveAttribute('data-ancre', 'resume');
    await inWindow(page);
    await page.getByTestId('aide-precedent').click();
    await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume');
    await page.keyboard.press('ArrowRight');
    await expect(bubble(page)).not.toHaveAttribute('data-ancre', 'resume');
    await page.keyboard.press('ArrowLeft');
    await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume');
    await ready(page, 'colonne');
    await expect(page.getByTestId('aide-suivant')).toHaveText(/Terminer|Done/);
    await page.getByTestId('aide-suivant').click();
    await expect(bubble(page)).toHaveCount(0);
  });
}

test('Escape closes, Tab turns inside the bubble', async ({ page }) => {
  await ready(page);
  for (let i = 0; i < 12; i++) {
    await page.keyboard.press('Tab');
    expect(await page.evaluate(() => !!document.activeElement?.closest('[data-testid="aide-bulle"]'))).toBe(true);
  }
  await page.keyboard.press('Escape');
  await expect(bubble(page)).toHaveCount(0);
});

test('a click outside the bubble explains the smallest zone under it, or closes the explanation, and never reaches the screen', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await ready(page);
  const url = page.url();
  const box = (await page.locator('[data-anchor="colonne"]').first().boundingBox())!;
  const b = (await bubble(page).boundingBox())!;
  // A point of the column that the bubble does not cover.
  const x = box.x + box.width / 2;
  const y = [box.y + 20, box.y + box.height - 20].find((v) => !(x >= b.x && x <= b.x + b.width && v >= b.y && v <= b.y + b.height)) ?? box.y + 20;
  await page.mouse.click(x, y);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'colonne');
  expect(page.url()).toBe(url);
  // Outside every zone: the explanation ends, and the screen can be clicked again.
  await page.mouse.click(2, 2);
  await expect(bubble(page)).toHaveCount(0);
  expect(page.url()).toBe(url);
});

test('another screen closes the explanation', async ({ page }) => {
  await ready(page);
  await page.evaluate(() => {
    history.pushState(null, '', '/c/demo/topics');
    dispatchEvent(new PopStateEvent('popstate'));
  });
  await expect(bubble(page)).toHaveCount(0);
});

test('390 px: every zone of the Flow is lit in turn, those drawn out of sight are scrolled to', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await ready(page);
  const ancres = ["resume", "ecrit", "brokers", "lecteurs", "orphelins", "colonne"];
  for (const [k, a] of ancres.entries()) {
    await expect(bubble(page)).toHaveAttribute('data-ancre', a, { timeout: 10_000 });
    await inWindow(page);
    if (k < ancres.length - 1) await page.getByTestId('aide-suivant').click();
  }
});

test('0.60 k2: scrolling during an explanation keeps the bubble on the zone that left the window', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 500 });
  await ready(page, 'resume');
  await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await page.waitForTimeout(600);
  await expect(bubble(page)).toBeVisible();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume');
});

test('0.60: a zone that the screen does not draw is neither walked nor counted', async ({ page }) => {
  await page.goto('/c/atelier/events');
  await page.getByTestId('aide-bouton').first().click();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'resume');
  const magnified = (await page.getByTestId('lane-focus').count()) > 0;
  const seen: string[] = [];
  for (let n = 1; n < 9; n++) {
    const zone = (await bubble(page).getAttribute('data-ancre'))!;
    seen.push(zone);
    await expect(bubble(page).locator('.rang')).toHaveText(new RegExp(`^\\s*${n} / `));
    const next = page.getByTestId('aide-suivant');
    const last = (await next.innerText()).trim() === 'Terminer';
    await next.click();
    if (last) break;
    await expect(bubble(page)).not.toHaveAttribute('data-ancre', zone);
  }
  await expect(bubble(page)).toHaveCount(0);
  expect(seen.includes('loupe')).toBe(magnified);
  expect(seen.at(-1)).toBe('colonne');
});

test('0.60 k7: Enter on Next walks every zone of the Flow at 390 px and the focus stays on Next', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await ready(page);
  const ancres = ['resume', 'ecrit', 'brokers', 'lecteurs', 'orphelins', 'colonne'];
  const next = page.getByTestId('aide-suivant');
  await next.focus();
  for (const [k, a] of ancres.entries()) {
    await expect(bubble(page)).toHaveAttribute('data-ancre', a, { timeout: 10_000 });
    await expect(next).toBeFocused();
    if (k < ancres.length - 1) await page.keyboard.press('Enter');
  }
});
