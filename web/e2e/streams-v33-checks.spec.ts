import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 37: the checks of an application, each drawn (figure 5a), on the preset streams33: a changelog of one copy and a repartition
// that nothing purges on `orders-enricher`, a changelog never compacted on `fraud-scoring-stream`.

test('one copy and a repartition that nothing purges are drawn with the way to the topic', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity'));
  const checks = page.getByTestId('stream-checks');
  await expect(checks).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-check')).toHaveCount(2);
  const one = checks.locator('[data-check="one_copy"]');
  await expect(one).toHaveAttribute('data-topic', 'orders-enricher-orders-by-customer-store-changelog');
  await expect(one).toContainText('Une seule copie de l’état');
  await expect(one).toContainText('aucune autre copie');
  await expect(one.getByTestId('stream-check-topic')).toHaveAttribute('href', /\/t\/orders-enricher-orders-by-customer-store-changelog/);
  const stuck = checks.locator('[data-check="repart_stuck"]');
  await expect(stuck).toContainText('Rien n’est purgé');
  await expect(stuck).toContainText('début immobile depuis');
  await expect(stuck).toContainText(/fin : \+ \d/);
  await expect(stuck).toContainText('l’application est-elle arrêtée');
  await expect(checks.locator('[data-check="not_compacted"]')).toHaveCount(0);
});

test('a changelog never compacted is drawn and says that the right value is the team’s', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'fraud-scoring-stream', 'activity'));
  const card = page.getByTestId('stream-check');
  await expect(card).toHaveCount(1, { timeout: 120000 });
  await expect(card).toHaveAttribute('data-check', 'not_compacted');
  await expect(card).toContainText('Jamais compacté');
  await expect(card).toContainText('à décider avec l’équipe');
  await expect(card.getByTestId('stream-check-topic')).toContainText('configuration');
});

// Step 37b/37c: the brokers that hold the only copy are counted in the drawing (12 partitions on 12 brokers: no single broker to name, none is invented).
// The streams33 cluster is open to actions: the gesture "3 copies" leads to the preview of the remedy (nothing is run), and is absent for a reader.
test('the changelog of one copy counts its brokers and leads to the prepared gesture of 3 copies', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity'));
  const one = page.getByTestId('stream-checks').locator('[data-check="one_copy"]');
  await expect(one).toBeVisible({ timeout: 120000 });
  await expect(one.locator('svg').first()).toContainText(/\d+ brokers/);
  await expect(one).toContainText(/Si l’un de ces \d+ brokers est perdu/);
  await expect(page.getByTestId('stream-checks').locator('[data-check="repart_stuck"]').getByTestId('stream-check-prepare')).toHaveCount(0);
  const prepare = one.getByTestId('stream-check-prepare');
  await expect(prepare).toBeVisible({ timeout: 60000 });
  await expect(prepare).toContainText('Préparer 3 copies');
  // The address carries the gesture only until the topic page has taken it (it then removes the parameters): the link is checked, not the address after the click.
  await expect(prepare).toHaveAttribute('href', /\/t\/orders-enricher-orders-by-customer-store-changelog\?.*remedy=streams_single_copy\.replication/);
  await prepare.click();
  await expect(page.getByTestId('remedy-origin')).toBeVisible({ timeout: 60000 });
  await expect(page.getByTestId('action-preview')).toBeVisible({ timeout: 60000 });
  await page.getByTestId('action-cancel').click();
  await expect(page.getByTestId('remedy-origin')).toHaveCount(0);
});

test('a reader has no button of 3 copies', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page, 'lecteur');
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity'));
  const one = page.getByTestId('stream-checks').locator('[data-check="one_copy"]');
  await expect(one).toBeVisible({ timeout: 120000 });
  // Figure 5c: a reader has no button at all (it was greyed before).
  await expect(page.getByTestId('stream-checks')).toBeVisible();
  await expect(one.getByTestId('stream-check-prepare-off')).toHaveCount(0);
  await expect(one.getByTestId('stream-check-prepare')).toHaveCount(0);
});
