import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 37: the checks of an application, each drawn (figure 5a), on the preset streams33: a changelog of one copy and a repartition
// that nothing purges on `orders-enricher`, a changelog never compacted on `fraud-scoring-stream`.

const tile = (page: Page, check: string) => page.locator(`[data-testid="stream-check-tile"][data-check="${check}"]`);

test('one copy and a repartition that nothing purges are drawn with the way to the topic', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity', { lu: 'store:orders-by-customer-store' }));
  await expect(tile(page, 'copies')).toHaveAttribute('data-level', 'bad', { timeout: 120000 });
  await expect(tile(page, 'copies')).toContainText('orders-by-customer-store');
  await expect(page.getByTestId('stream-node-topic-link')).toHaveAttribute('href', /\/t\/orders-enricher-orders-by-customer-store-changelog/);
  const stuck = tile(page, 'purge');
  await expect(stuck).toHaveAttribute('data-level', 'warn');
  await expect(stuck).toContainText('rien purgé en 24 h');
  await expect(stuck).toContainText('début immobile depuis');
  await expect(stuck).toContainText(/: \+ \d/);
  await expect(tile(page, 'compaction')).toHaveAttribute('data-level', 'ok');
});

test('a changelog never compacted is drawn and says that the right value is the team’s', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'fraud-scoring-stream', 'activity'));
  await expect(tile(page, 'compaction')).toHaveAttribute('data-level', 'warn', { timeout: 120000 });
  await expect(tile(page, 'compaction')).toContainText('garde ses vieilles valeurs');
  await expect(tile(page, 'compaction')).toContainText('à décider avec l’équipe');
});

// Step 37b/37c: the brokers that hold the only copy are counted (12 partitions on 12 brokers: no single broker to name, none is invented).
// The streams33 cluster is open to actions: the gesture "3 copies" leads to the preview of the remedy (nothing is run), and is absent for a reader.
test('the changelog of one copy counts its brokers and leads to the prepared gesture of 3 copies', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity', { lu: 'store:orders-by-customer-store' }));
  await expect(tile(page, 'copies')).toContainText(/\d+ brokers/, { timeout: 120000 });
  await expect(page.getByTestId('stream-node-panel')).toContainText(/Réparti sur\s*\d+\s+brokers/);
  const prepare = page.getByTestId('stream-check-prepare');
  await expect(prepare).toBeVisible({ timeout: 60000 });
  await expect(prepare).toContainText('Préparer 3 copies');
  // A button and no longer a link: where it leads is checked after the click.
  await prepare.click();
  await expect(page).toHaveURL(/\/t\/orders-enricher-orders-by-customer-store-changelog/);
  await expect(page.getByTestId('remedy-origin')).toBeVisible({ timeout: 60000 });
  await expect(page.getByTestId('action-preview')).toBeVisible({ timeout: 60000 });
  await page.getByTestId('action-cancel').click();
  await expect(page.getByTestId('remedy-origin')).toHaveCount(0);
});

test('a reader has no button of 3 copies', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page, 'lecteur');
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity', { lu: 'store:orders-by-customer-store' }));
  await expect(page.locator('[data-testid="stream-check-tile"][data-check="copies"]')).toHaveAttribute('data-level', 'bad', { timeout: 120000 });
  await expect(page.getByTestId('stream-node-panel')).toHaveAttribute('data-node', 'orders-by-customer-store');
  await expect(page.getByTestId('stream-check-prepare')).toHaveCount(0);
});
