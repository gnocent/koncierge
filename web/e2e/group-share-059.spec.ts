import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The page of a share group (0.59), on the cluster `kafka4`: what waits, since when, and who may read it.
const url = (query = '') => `/c/kafka4/g/notifications-mail-dispatch${query}`;

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a share group opens on its activity: the answer, the figures and the day, with three tabs', async ({ page }) => {
  await page.goto(url());
  await expect(page.getByTestId('group-share-top-verdict')).toBeVisible({ timeout: 30_000 });
  const top = page.getByTestId('group-share-top');
  await expect(top).toContainText(/non acquittés?/);
  await expect(top).toContainText('4 membres');
  await expect(top).toContainText('share, simple');
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveText(['Activité', 'Réglages', 'Historique']);
  await expect(page.getByTestId('group-share-day')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-share-table')).toHaveCount(0);
});

test('an address of a view it does not have is sent to the activity, with no entry of the history', async ({ page }) => {
  await page.goto('/c/kafka4');
  await page.goto(url('?view=members'));
  await expect(page).toHaveURL(/[?&]view=topics/);
  await expect(page.getByTestId('group-share-top')).toBeVisible({ timeout: 30_000 });
  await page.goBack();
  await expect(page).toHaveURL(/\/c\/kafka4(\?.*)?$/);
});

test('a reservoir a partition with its readers under it, one chosen by click and by keyboard', async ({ page }) => {
  await page.goto(url());
  const tanks = page.getByTestId('group-share-tank');
  await expect(tanks).toHaveCount(6, { timeout: 30_000 });
  await expect(page.getByTestId('group-share-reader')).toHaveCount(4);
  // The oldest is chosen without an address.
  await expect(tanks.and(page.locator('[aria-pressed="true"]'))).toHaveCount(1);
  const other = tanks.and(page.locator('[aria-pressed="false"]')).first();
  const partition = await other.getAttribute('data-partition');
  await other.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=partition(%3A|:)/);
  await expect(page.locator(`[data-testid="group-share-tank"][data-partition="${partition}"]`)).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
});

test('a share group with no member: stopped, and the drawing says nobody reads', async ({ page }) => {
  await page.goto('/c/kafka4/g/paiements-relances-batch');
  await expect(page.getByTestId('group-share-top-verdict')).toContainText('Arrêté', { timeout: 30_000 });
  await expect(page.getByTestId('group-share-nobody')).toContainText('Aucun membre');
});

test('the box of a share group leads to no view that it does not have', async ({ page }) => {
  await page.goto(url());
  const box = page.getByTestId('around');
  await expect(box.getByTestId('group-flow-physical')).toBeVisible({ timeout: 30_000 });
  await expect(box.locator('a[href*="view=members"]')).toHaveCount(0);
});
