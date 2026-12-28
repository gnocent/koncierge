import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 35: the state and the time to restore of `orders-enricher` of the preset streams33. Either a span of time, or that it
// is not known: never a number made up, never a blank.

test('the state is drawn by store and the estimate is a span or said unknown', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members', { by: 'state' }));
  await expect(page.getByTestId('stream-kept')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-ind-kept')).toContainText(/gardés|d’état gardé/);
  const stores = page.getByTestId('stream-kept-store');
  expect(await stores.count()).toBeGreaterThan(0);
  await expect(stores.first()).toHaveAttribute('data-store', /.+/);
  await expect(page.getByTestId('stream-ind-restore')).toContainText(/\d+ (s|min|h)|durée inconnue/);
});

// Step 35b: only an application without store says that there is no state. The apps of the preset all keep one.
test('only an application without changelog says that there is no state kept', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members', { by: 'state' }));
  await expect(page.getByTestId('stream-kept')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-ind-kept')).not.toContainText('aucun état gardé');
});
