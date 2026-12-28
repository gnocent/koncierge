import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The History tab of a topic (0.59): what changed on the first line, then what is written and read, the size and the leaders.
const url = (query = '') => `/c/demo/t/orders?tab=activity${query}`;

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the answer, the figures and the three bands of a topic', async ({ page }) => {
  await page.goto(url());
  await expect(page.getByTestId('topic-past-top-verdict')).toBeVisible({ timeout: 30_000 });
  for (const band of ['made', 'size', 'leaders']) await expect(page.getByTestId(`frieze-${band}`)).toBeVisible({ timeout: 30_000 });
});

test('the curves take the place of the card, and an address of the former tab arrives on the drawing', async ({ page }) => {
  await page.goto(url('&view=old'));
  await expect(page).not.toHaveURL(/view=/);
  await page.getByTestId('topic-tab-curves').click();
  await expect(page.getByTestId('topic-curves')).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('topic-past-curves-back').click();
  await expect(page.getByTestId('topic-past')).toBeVisible();
});

test('the pointer and the arrows say the hour and the values of the instant', async ({ page }) => {
  await page.goto(url());
  const drawing = page.getByTestId('frieze');
  await expect(page.getByTestId('frieze-around')).toBeVisible({ timeout: 30_000 });
  await drawing.getByRole('slider').focus();
  await page.keyboard.press('ArrowLeft');
  await expect(drawing.getByText(/^à \d\d:\d\d$/)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(drawing.getByText(/^à \d\d:\d\d$/)).toHaveCount(0);
});

test('unfolded, a line for each partition, and a line chosen says its partition', async ({ page }) => {
  await page.goto(url('&parts=1'));
  await expect(page.getByTestId('topic-past-part').first()).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('topic-past-part').first().press('Enter');
  await expect(page).toHaveURL(/lu=partition/);
});

test('the right column says what is chosen, and what happened just before a date', async ({ page }) => {
  await page.goto(url('&lu=messages'));
  await expect(page.getByTestId('topic-past-detail')).toBeVisible({ timeout: 30_000 });
  await page.goto(url(`&before=${Date.now()}`));
  await expect(page.getByTestId('topic-past-detail')).toBeVisible({ timeout: 30_000 });
});
