import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// The head of the page of a group committed past the end of its log (v18, point 11, decision 06b of the v16; criterion 12).
// The cluster `rewind` plays the preset of the same name: 25 s after the start audit-archivage commits a million messages past the
// end of its only partition. Its lag reads 0 and says nothing of the reading, so the page says "après la fin du log" where it said
// "à jour" and showed a green point. The pill is grey with its verdict; the word of the state of Kafka ("Stable") stays in its bubble.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a group committed past the end never says "up to date": the head says so and is never green', async ({ page }) => {
  test.setTimeout(150_000);
  // The head is read on the Summary, then the view of the partitions.
  await page.goto(groupUrl('rewind', 'audit-archivage', 'topics'));
  // Told once two readings agree (about 30 s after the start of the cluster).
  const verdict = page.getByTestId('group-lag-top-verdict');
  await expect(verdict).toContainText('après la fin du log', { timeout: 100_000 });

  // The figures of the head: what waits is past the end, and nothing is counted as up to date.
  await expect(verdict).toHaveAttribute('data-niveau', 'bad');
  await expect(page.getByTestId('group-lag')).toContainText('après la fin du log');
  await expect(page.getByTestId('group-behind')).toHaveText('0 à jour');
  await expect(page.getByTestId('group-catchup')).not.toContainText('à jour');

  // The pill says the verdict, grey, never green; the state of Kafka is kept in its bubble, with its word.
  const state = page.getByTestId('state-pill');
  await expect(state).toHaveText('Indéterminé');
  await expect(state).toHaveAttribute('data-niveau', 'mute');
  await expect(state).toHaveAttribute('title', /^Stable\s: le consumer group est formé/);

  // The partition is marked on the drawing, which does not say "à jour" for it; the topic is told in the table by topic.
  await page.goto('/c/rewind/g/audit-archivage?view=topics&sub=map');
  await expect(page.locator('[data-testid="group-lag-line"][data-state="past"]').first()).toBeVisible({ timeout: 100_000 });
  await expect(page.getByTestId('group-lag-line').first()).not.toContainText('à jour');
  // The head of the Activity says so too, never "à jour".
  await page.goto(groupUrl('rewind', 'audit-archivage', 'flow'));
  await expect(page.getByTestId('group-activity-top')).toBeVisible();
  await expect(page.getByTestId('group-activity-top')).not.toContainText('à jour');
  await page.goto('/c/rewind/g/audit-archivage?view=topics&by=topic&form=table');
  await expect(page.getByTestId('group-topic-audit.evenements')).toBeVisible();
  await expect(page.getByTestId('group-topic-said')).toContainText('après la fin du log');
  await expect(page.getByTestId('group-topic-said')).toHaveClass(/\bbad\b/);
  await expect(page.getByTestId('group-lag-table')).not.toContainText('à jour');
});

test('a group that reads again from where it was put back keeps the head of an ordinary group', async ({ page }) => {
  test.setTimeout(150_000);
  await page.goto('/c/rewind/g/commandes-notifications?view=topics&sub=map');
  await expect(page.getByTestId('group-lag-line').first()).toBeVisible({ timeout: 100_000 });
  await expect(page.locator('[data-testid="group-lag-line"][data-state="past"]')).toHaveCount(0);
  // The head is read once the partitions have shown the group is read.
  await page.goto(groupUrl('rewind', 'commandes-notifications', 'topics'));
  await expect(page.getByTestId('group-lag')).toBeVisible();
  await expect(page.getByTestId('group-lag-top')).not.toContainText('après la fin du log');
});
