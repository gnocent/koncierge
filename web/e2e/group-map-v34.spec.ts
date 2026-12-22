import { expect, test } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, readsTwoTopics } from './conso-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// 0.57 (was v34 hd, Cartographie): Retard › Carte by topic, a block per topic, a tile per partition in it, a click opens the sheet on the right.
test('Carte: a block per topic, tiles that carry topic and partition, a click opens the sheet on the right', async ({ page }) => {
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&by=topic');
  await expect(page.getByTestId('group-sub-map')).toHaveAttribute('aria-label', 'Carte');
  await expect(page.getByTestId('group-sub-map')).toHaveAttribute('aria-pressed', 'true');
  const blocks = page.getByTestId('group-axis-map-block');
  await expect(blocks).toHaveCount(2);
  const tile = page.getByTestId('group-axis-map-tile').first();
  await expect(tile).toBeVisible();
  const [topic, partition] = [await tile.getAttribute('data-topic'), await tile.getAttribute('data-partition')];
  await expect(page.locator(`[data-testid="group-axis-map-block"][data-value="${topic}"]`)).toHaveCount(1);
  await tile.click();
  const sheet = page.getByTestId('group-part-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet).toHaveAttribute('data-topic', topic!);
  await expect(sheet).toHaveAttribute('data-partition', partition!);
});

// 0.57: the map caps its tiles (the 200 most behind); the others are counted in a note instead of the former « one frame for the other topics ».
test('Carte: past the tiles it can draw, the others are counted in one note', async ({ page }) => {
  // `archive` of `wide` reads 2,000 topics.
  await page.goto('/c/wide/g/archive?view=topics&by=topic');
  await expect(page.getByTestId('group-axis-map')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-axis-map-tile')).toHaveCount(200, { timeout: 30_000 });
  await expect(page.getByTestId('group-axis-map-more')).toContainText('partitions de plus');
});
