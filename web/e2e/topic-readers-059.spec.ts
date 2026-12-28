import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Consumers tab of a topic (0.59): a band for each consumer group over the messages kept.
async function drawn(page: Page) {
  await expect(page.getByTestId('topic-readers-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('topic-consumers')).toBeVisible({ timeout: 30_000 });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a sound topic: a band chosen by the keyboard is detailed beside', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=consumers');
  await drawn(page);
  const band = page.getByTestId('topic-consumers').getByRole('button', { name: /billing/ }).first();
  await band.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=group(%3A|:)billing/);
  await expect(page.getByTestId('consumers-detail')).toContainText('billing');
  await expect(page.getByTestId('consumers-detail').locator('a[href*="/g/billing"]').first()).toBeVisible();
});

test('a stopped reader is said, and the gesture of alignment is offered or closed at a date', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=consumers');
  await drawn(page);
  await expect(page.getByTestId('topic-readers-top-verdict')).toHaveAttribute('data-niveau', 'bad');
  await expect(page.getByTestId('consumer-analytics')).toBeVisible();
  await page.goto(`/c/banc/t/orders?tab=consumers&at=${Date.now() - 120_000}`);
  await drawn(page);
  await expect(page.getByTestId('consumers-align')).toHaveCount(0);
});

test('a topic of 1,200 partitions keeps its readers drawn or says there is none', async ({ page }) => {
  await page.goto('/c/wide/t/ingest.orders.0000?tab=consumers');
  await expect(page.getByTestId('topic-consumers').or(page.getByTestId('consumers-none')).first()).toBeVisible({ timeout: 30_000 });
});

test('the table: the chosen line says that a second click shows it alone', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=consumers&form=table');
  await drawn(page);
  const row = page.getByTestId('consumer-billing');
  await row.locator('td').nth(2).click();
  await expect(row.getByTestId('zoom-loupe')).toBeVisible();
  await row.locator('td').nth(2).click();
  await expect(page).toHaveURL(/[?&]group=billing/);
});

test('a consumer group that does not read the topic keeps its token and is said', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=consumers&group=nobody-here');
  await drawn(page);
  await expect(page.getByTestId('consumers-stranger')).toContainText('nobody-here');
  await page.getByTestId('consumers-zoom-out').click();
  await expect(page).not.toHaveURL(/[?&]group=/);
});
