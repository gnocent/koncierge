import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Description tab of a topic (0.59): where its messages come from, where the copies are, who reads them.
async function drawn(page: Page) {
  await expect(page.getByTestId('topic-about-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('topic-about-card')).toBeVisible({ timeout: 30_000 });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a sound topic: a reader chosen by a click is detailed beside, and its link opens it', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=description');
  await drawn(page);
  await page.getByTestId('topic-reader-billing').click();
  await expect(page).toHaveURL(/[?&]lu=group(%3A|:)billing/);
  await expect(page.getByTestId('topic-about-side').locator('a[href*="/g/billing"]').first()).toBeVisible();
  await page.getByTestId('topic-about-topic').click();
  await expect(page.getByTestId('topic-about-side').locator('a[href*="tab=messages"]')).toBeVisible();
});

test('a topic with a stopped reader says it, and a broker is chosen by the keyboard', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=description');
  await drawn(page);
  await expect(page.getByTestId('topic-reader-analytics')).toHaveAttribute('data-state', 'bad');
  const broker = page.locator('[data-testid^="topic-about-broker-"] [role="button"]').first();
  await broker.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=broker(%3A|:)\d+/);
  await expect(broker).toHaveAttribute('aria-pressed', 'true');
});

test('a topic of 1,200 partitions is drawn, and a rack or the topic leads elsewhere', async ({ page }) => {
  await page.goto('/c/wide/t/ingest.orders.0000?tab=description');
  await drawn(page);
  await page.getByTestId('topic-about-topic').click();
  await page.getByTestId('topic-about-side').locator('a[href*="tab=config"]').click();
  await expect(page).toHaveURL(/tab=config/);
});

test('a copy that does not lead is chosen by a click, and stays chosen', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=description');
  await drawn(page);
  const copy = page.getByTestId('topic-about-copies').locator('g[data-part]:not([role])').first();
  const part = await copy.getAttribute('data-part');
  await copy.click();
  await expect(page).toHaveURL(new RegExp(`[?&]lu=partition(%3A|:)${part}(&|$)`));
});
