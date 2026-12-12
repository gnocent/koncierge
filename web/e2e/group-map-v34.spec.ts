import { expect, test } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, readsTwoTopics } from './conso-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// v34 hd: Retard › Cartographie, a treemap of two levels: a frame per topic, a cell per partition in it.
test('Cartographie: a frame per topic, cells that carry topic and partition, a click opens the sheet on the right', async ({ page }) => {
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(groupUrl('demo', 'billing') + '?view=topics');
  await expect(page.getByTestId('group-sub-treemap')).toHaveAttribute('aria-label', 'Cartographie');
  await expect(page.getByTestId('group-sub-treemap')).toHaveAttribute('aria-pressed', 'true');
  const frames = page.getByTestId('group-map-frame');
  await expect(frames).toHaveCount(2);
  const cell = page.locator('[data-testid^="group-part-"][data-topic][data-partition]').first();
  await expect(cell).toBeVisible();
  const [topic, partition] = [await cell.getAttribute('data-topic'), await cell.getAttribute('data-partition')];
  await expect(page.locator(`[data-testid="group-map-frame"][data-topic="${topic}"]`)).toHaveCount(1);
  await cell.click();
  const sheet = page.getByTestId('group-part-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet).toHaveAttribute('data-topic', topic!);
  await expect(sheet).toHaveAttribute('data-partition', partition!);
});

test('Cartographie: past 30 topics, the others are gathered in one frame that says how many', async ({ page }) => {
  // `archive` of `wide` reads 2,000 topics.
  await page.goto('/c/wide/g/archive?view=topics');
  await expect(page.getByTestId('group-map-frame')).toHaveCount(30, { timeout: 30_000 });
  const rest = page.getByTestId('group-map-rest');
  await expect(rest).toHaveAttribute('data-n', '1970');
  await expect(rest).toContainText('autres topics');
});
