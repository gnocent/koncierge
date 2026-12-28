import { test, expect, type Locator } from '@playwright/test';
import { login } from './helpers';

// At 1280 × 800: nothing is cut in the middle of a line without a sign, and what is said stays whole.

test.use({ viewport: { width: 1280, height: 800 } });

const box = async (l: Locator) => (await l.boundingBox())!;

test('the column melts at an edge only while something is left past it, and what gets the focus stays clear of it', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/security?tab=users');
  await page.getByTestId('account-card').first().click();
  await expect(page.getByTestId('account-detail')).toBeVisible();
  const column = page.getByTestId('side-panel').locator('.scroll');
  // The window is made short enough for the column to scroll, whatever the account says.
  await page.setViewportSize({ width: 1280, height: 420 });
  await expect(column).toHaveAttribute('data-under', '');
  await expect(column).not.toHaveAttribute('data-over', '');
  const last = column.locator('a, button').last();
  // The keyboard in hand: a focus given by the script then shows, as one reached by Tab.
  await column.locator('a, button').first().focus();
  await page.keyboard.press('Shift+Tab');
  await page.keyboard.press('Tab');
  await last.evaluate((el) => (el as HTMLElement).focus({ focusVisible: true } as FocusOptions));
  const [c, l] = [await box(column), await box(last)];
  expect(l.y + l.height).toBeLessThanOrEqual(c.y + c.height + 0.5);
  await column.evaluate((el) => (el.scrollTop = el.scrollHeight));
  await expect(column).toHaveAttribute('data-over', '');
  await expect(column).not.toHaveAttribute('data-under', '');
  await page.setViewportSize({ width: 1280, height: 2000 });
  await expect(column).not.toHaveAttribute('data-over', '');
});

test('each quota of an account takes one line', async ({ page }) => {
  await login(page);
  await page.goto('/c/atelier/security?tab=users');
  const lines = page.getByTestId('account-detail-quota');
  for (const card of await page.getByTestId('account-card').all()) {
    await card.click();
    await expect(page.getByTestId('account-detail')).toHaveAttribute('data-user', (await card.getAttribute('data-user'))!);
    await expect(lines.first()).toBeVisible();
    for (const line of await lines.all()) expect((await box(line)).height).toBeLessThan(26);
  }
});

test('the block of what finalising opens stands whole in the box of the climb', async ({ page }) => {
  await login(page);
  await page.goto('/c/upgrade/versions');
  const gate = page.getByTestId('versions-gate');
  await expect(gate).toBeVisible();
  await expect.poll(async () => {
    const [g, c] = [await box(gate), await box(page.getByTestId('versions-block'))];
    return g.y + g.height - (c.y + c.height);
  }).toBeLessThanOrEqual(0);
});

test('the words under the account stand inside their box, clear of its edges', async ({ page }) => {
  await login(page, 'supa');
  await page.goto('/koncierge/rights');
  const account = page.getByTestId('rights-account');
  await expect(account).toBeVisible();
  const frame = await box(account.locator('rect.body'));
  for (const text of await account.locator('text').all()) {
    const t = await box(text);
    expect(t.x).toBeGreaterThanOrEqual(frame.x + 4);
    expect(t.x + t.width).toBeLessThanOrEqual(frame.x + frame.width - 4);
  }
});
