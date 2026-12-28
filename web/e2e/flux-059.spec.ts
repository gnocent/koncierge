import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The Flow screen (0.59): its axes, its views and its states. `demo`: the orders families and the billing consumer group.
const FLOW = '/c/demo/flow';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the axes and the views are written in the address', async ({ page }) => {
  await page.goto(FLOW);
  await expect(page.getByTestId('flow')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('flow-band')).toBeVisible();
  await expect(page.getByTestId('flow-by-family')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('flow-by-topic').click();
  await expect(page).toHaveURL(/[?&]level=topics/);
  await page.getByTestId('flow-by-broker').click();
  await expect(page).toHaveURL(/[?&]view=physical/);
  await expect(page).not.toHaveURL(/level=/);
  await page.getByTestId('flow-by-family').click();
  await expect(page).not.toHaveURL(/view=|level=/);
  await page.getByTestId('flow-as-table').click();
  await expect(page).toHaveURL(/[?&]as=table/);
  await page.getByTestId('flow-as-flow').click();
  await expect(page).not.toHaveURL(/as=/);
});

test('an unknown family and a search without answer are said', async ({ page }) => {
  await page.goto(`${FLOW}?family=nothing-here`);
  await expect(page.getByTestId('flow-unknown')).toBeVisible({ timeout: 30_000 });
  await page.goto(`${FLOW}?q=nothing-here`);
  await expect(page.getByTestId('flow-filter-none')).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('flow-filter-none-all').click();
  await expect(page).not.toHaveURL(/q=/);
  await expect(page.getByTestId('flow-filter-none')).toHaveCount(0);
});

test('an older address is translated: members=1 chooses the consumer group', async ({ page }) => {
  await page.goto(`${FLOW}?group=billing&members=1&lag=time`);
  await expect(page).toHaveURL(/[?&]lu=group%3Abilling/);
  await expect(page).not.toHaveURL(/members=|lag=/);
});
