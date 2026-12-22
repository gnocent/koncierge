import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// The head of the page of a group committed past the end of its log (v18, point 11, decision 06b of the v16; criterion 12).
// The cluster `rewind` plays the preset of the same name: 25 s after the start audit-archivage commits a million messages past the
// end of its only partition. Its lag reads 0 and says nothing of the reading, so the page says "au-delà de la fin" in amber where it
// said "à jour" and showed a green point. The word of the state of Kafka ("Stable") stays, only its colour changes.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a group committed past the end never says "up to date": the head says so in amber', async ({ page }) => {
  test.setTimeout(150_000);
  // The head is read on the Summary, then the view of the partitions.
  await page.goto(groupUrl('rewind', 'audit-archivage', 'topics'));
  // Told once two readings agree (about 30 s after the start of the cluster).
  await expect(page.getByTestId('group-lag')).toContainText('au-delà de la fin', { timeout: 100_000 });

  // The three figures of the head, in the words of the panel of the topics.
  await expect(page.getByTestId('group-lag')).toContainText('au-delà de la fin');
  await expect(page.getByTestId('group-lag')).toHaveClass(/\bwarn\b/);
  await expect(page.getByTestId('group-behind')).toContainText('au-delà de la fin');
  await expect(page.getByTestId('group-behind')).toHaveClass(/\bwarn\b/);
  await expect(page.getByTestId('group-catchup')).toContainText('au-delà de la fin');
  await expect(page.getByTestId('group-catchup')).toHaveClass(/\bwarn\b/);
  for (const id of ['group-lag', 'group-behind', 'group-catchup']) await expect(page.getByTestId(id)).not.toContainText('à jour');

  // The state of Kafka keeps its word, its point is amber.
  const state = page.getByTestId('group-state');
  await expect(state).toHaveText('Stable');
  await expect(state).toHaveClass(/\bwarn\b/);
  await expect(state).not.toHaveClass(/\bok\b/);

  // The partition is marked on the map; the point of the topic is in the panel of the topics of the Balance, which says "au-delà de la fin", not "à jour".
  await page.goto('/c/rewind/g/audit-archivage?view=topics&sub=map');
  await expect(page.locator('[data-testid="group-axis-map-tile"][data-sign="beyond"]').first()).toBeVisible({ timeout: 100_000 });
  // The radiography above the map does not say "à jour" for it either.
  await expect(page.getByTestId('group-radiography')).toBeVisible();
  await expect(page.getByTestId('group-radiography')).not.toContainText('à jour');
  // The tile of the lag on the thread says so too, never "à jour".
  await page.goto(groupUrl('rewind', 'audit-archivage', 'flow'));
  await expect(page.getByTestId('group-tile-lag')).toBeVisible();
  await expect(page.getByTestId('group-tile-lag')).not.toContainText('à jour');
  await page.goto('/c/rewind/g/audit-archivage?view=members&sub=balance');
  const topic = page.getByTestId('group-topic-audit.evenements');
  await expect(topic.getByTestId('group-topic-said')).toContainText('au-delà de la fin');
  await expect(topic.locator('.dot')).toHaveClass(/\bwarn\b/);

  await expect(page.getByTestId('group-topics')).not.toContainText('à jour');
});

test('a group that reads again from where it was put back keeps the head of an ordinary group', async ({ page }) => {
  test.setTimeout(150_000);
  await page.goto('/c/rewind/g/commandes-notifications?view=topics&sub=map');
  await expect(page.getByTestId('group-axis-map-tile').first()).toBeVisible({ timeout: 100_000 });
  await expect(page.locator('[data-testid="group-axis-map-tile"][data-sign="beyond"]')).toHaveCount(0);
  // The head is read on the Summary, once the partitions have shown the group is read.
  await page.goto(groupUrl('rewind', 'commandes-notifications', 'topics'));
  await expect(page.getByTestId('group-lag')).toBeVisible();
  await expect(page.getByTestId('group-lag')).not.toContainText('au-delà de la fin');
  await expect(page.getByTestId('group-behind')).not.toContainText('au-delà de la fin');
  await expect(page.getByTestId('group-catchup')).not.toContainText('au-delà de la fin');
});
