import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 35: the state and the time to restore (figures 3a and 3b) of `orders-enricher` of the preset streams33. Either a span of
// time by instance, or the reason written in its place: never a number made up, never a blank.

test('the state is drawn by store and the estimate is a span or a written reason', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const rest = page.getByTestId('stream-restore');
  await expect(rest).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-state-total')).toContainText(/^(État : |Taille inconnue)/);
  const stores = page.getByTestId('stream-state-store');
  expect(await stores.count()).toBeGreaterThan(0);
  await expect(stores.first()).toHaveAttribute('data-store', /.+/);
  const est = page.getByTestId('stream-estimate');
  await expect(est.first()).toBeVisible();
  if ((await est.first().getAttribute('data-known')) === 'true') {
    await expect(est.first()).toContainText(/\d+ (s|min|h)/);
  } else {
    await expect(est.first()).toHaveAttribute('data-reason', /^(no_restore|all_approx|state_unknown|stateless|no_instance|not_read)$/);
    await expect(est.first()).not.toBeEmpty();
  }
});

// Step 35b: an application without store has no figure, only the written reason. The apps of the preset all keep a store: the spec then
// asserts that the sentence is not said (never said for an application that has one).
test('only an application without changelog says that there is nothing to restore', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  await expect(page.getByTestId('stream-restore')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-restore-none')).toHaveCount(0);
});
