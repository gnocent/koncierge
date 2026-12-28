import { expect, test } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, readsTwoTopics } from './conso-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// 0.59 (was Retard › Carte by topic): by topic, a value per topic, a line per partition, a click opens the sheet on the right.
test('by topic: a value per topic, lines that carry topic and partition, a click opens the sheet on the right', async ({ page }) => {
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&by=topic');
  await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true', { timeout: 30_000 });
  const values = page.getByTestId('group-lag-value');
  await expect(values).toHaveCount(2);
  const line = page.getByTestId('group-lag-line').last();
  await expect(line).toBeVisible();
  const [topic, partition] = [await line.getAttribute('data-topic'), await line.getAttribute('data-partition')];
  await expect(page.locator(`[data-testid="group-lag-value"][data-key="${topic}"]`)).toHaveCount(1);
  await line.click();
  const sheet = page.getByTestId('group-part-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet).toHaveAttribute('data-topic', topic!);
  await expect(sheet).toHaveAttribute('data-partition', partition!);
});

// 0.59: no more tiles nor a cap on them: what cannot be drawn line by line is drawn by family, and no partition is left out of the counts.
test('Carte: past what it can draw line by line, every partition is counted by family', async ({ page }) => {
  // `archive` of `wide` reads 2,000 topics.
  await page.goto('/c/wide/g/archive?view=topics&by=topic');
  const crowd = page.getByTestId('group-lag-card');
  await expect(crowd).toBeVisible({ timeout: 30_000 });
  // « 1 311 sur 1 500 »: the late ones and all those of each family; together, the whole consumer group.
  await expect
    .poll(async () => {
      // Text by text: « 1 500 » and the age that follows it, « 26 min », are two of them.
      const said = (await crowd.locator('text').allTextContents()).join(' | ');
      const pairs = [...said.matchAll(/(\d[\d\s]*?) sur (\d[\d\s]*\d)/g)].map((m) => [m[1], m[2]].map((v) => Number(v.replace(/\s/g, ''))));
      return pairs.reduce(([a, b], [late, all]) => [a + late, b + all], [0, 0]);
    })
    .toEqual([5000, 6000]);
});
