import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 36: the life of the internal topics (figure 4a) of `orders-enricher` of the preset streams33. Its topology changed at 12 h:
// three topics appeared (a repartition read, a repartition that grows, a changelog), the old repartition is left and the dedup changelog is quiet.

test('the life of the internal topics says what appeared, what is quiet and folds what did not change', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity'));
  const life = page.getByTestId('stream-life');
  await expect(life).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-life-say')).toContainText('3 topics internes apparus, 2 sans écriture depuis');
  const topics = page.getByTestId('stream-life-topic');
  await expect(topics).toHaveCount(5);
  await expect(life.locator('[data-topic$="0000000004-repartition"]')).toHaveAttribute('data-status', 'abandoned');
  await expect(life.locator('[data-topic$="0000000004-repartition"]')).toContainText('laissé');
  await expect(life.locator('[data-topic$="orders-dedup-store-changelog"]')).toHaveAttribute('data-status', 'idle');
  await expect(life.locator('[data-topic$="orders-dedup-store-changelog"]')).toContainText('au calme depuis');
  await expect(life.locator('[data-topic$="orders-v2-store-changelog"]')).toContainText('écrit');
  // The two changelogs and repartitions that did not change are folded in a count, then drawn on a click.
  await expect(page.getByTestId('stream-life-more')).toContainText('2 autres, toute la période');
  await page.getByTestId('stream-life-more').click();
  await expect(topics).toHaveCount(7);
  await expect(life.locator('[data-topic="orders-enricher-orders-store-changelog"]')).toHaveAttribute('data-status', 'live');
  await expect(life.locator('[data-topic="orders-enricher-orders-by-customer-store-changelog"]')).toHaveAttribute('data-status', 'live');
});

test('an application that never changed says no change and folds its only topic', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'fraud-scoring-stream', 'activity'));
  await expect(page.getByTestId('stream-life')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-life-say')).toContainText('Tous les topics internes sont écrits.');
  await expect(page.getByTestId('stream-life-events')).toHaveCount(0);
  await expect(page.getByTestId('stream-life-more')).toContainText('1 autre, toute la période');
});
