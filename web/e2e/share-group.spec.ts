import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { groupTab } from './conso-helpers';

// The page of a share group, on the cluster `kafka4`: the broker holds the positions and counts the lag, so the page
// reads and offers nothing to change; no corridor of retention, no commits. Its drawing is tried in group-share-059.spec.ts. The three
// share groups of the preset: notifications-mail-dispatch (4 members, a lag that moves), paiements-relances-batch (no member,
// a lag of 2 310) and securite-alertes-triage (a lag the broker did not give).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const OFFSET_ACTIONS = ['reset', 'align', 'delete', 'clean'] as const;

test('a share group has three tabs and nothing that acts on its offsets', async ({ page }) => {
  await page.goto('/c/kafka4/g/notifications-mail-dispatch');
  await expect(page.getByTestId('group-share-top')).toContainText('share, simple', { timeout: 30_000 });
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveText(['Activité', 'Réglages', 'Historique']);
  for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toHaveCount(0);
});

test('the views that need a position are not reached by the address, and its history has no commit', async ({ page }) => {
  await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=retention');
  await expect(page).toHaveURL(/[?&]view=topics/);
  await page.getByTestId('group-view-activity').click();
  await expect(page.getByTestId('group-history')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-ribbon-count')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-history')).toContainText('partage, sans rééquilibrage');
  await expect(page.getByTestId('group-commits-rate')).toHaveCount(0);
});

test('a share group with no member: stopped, and its lag is read all the same', async ({ page }) => {
  await page.goto('/c/kafka4/g/paiements-relances-batch?form=table');
  await expect(page.getByTestId('group-share-top-verdict')).toContainText('Arrêté', { timeout: 30_000 });
  await expect(page.getByTestId('group-share-unread')).toContainText('2 310');
  await expect(page.getByTestId('group-share-members')).toContainText('aucun membre');
  await expect(page.getByTestId('group-share-table').locator('tbody tr')).toHaveCount(3);
});

test('a share group whose lag was not read: the cause in words, dashes, never 0', async ({ page }) => {
  await page.goto('/c/kafka4/g/securite-alertes-triage');
  const verdict = page.getByTestId('group-share-top-verdict');
  await expect(verdict).toContainText('Retard inconnu', { timeout: 30_000 });
  await expect(verdict).toContainText('le compte de Koncierge n’a pas le droit Describe sur ce groupe');
  await expect(page.getByTestId('group-share-unread')).toContainText('—');
});

// A view at a date holds the lag by topic of the series, not the positions (review I3). The dated answer is the live one of the same
// group, reduced to what the server gives at a date, since the shared cluster has no history.
test('a share group at a date: the lag of the series', async ({ page }) => {
  const group = 'paiements-relances-batch';
  await page.route(`**/api/v1/clusters/kafka4/groups/${group}?*at=*`, async (route) => {
    const live = await (await page.request.get(`/api/v1/clusters/kafka4/groups/${group}`)).json();
    const topics = [...new Set<string>(live.positions.map((p: { topic: string }) => p.topic))];
    const summary = { ...live.summary, lag: 2310, lag_max: undefined, partitions: undefined };
    await route.fulfill({ json: { ...live, live: false, summary, positions: [], positions_total: 0, topics: topics.map((topic) => ({ topic, partitions: 0, lag: 2310 })) } });
  });
  await page.goto(`/c/kafka4/g/${group}?at=${Date.now() - 60_000}`);
  await expect(page.getByTestId('group-share-unread')).toContainText('2 310', { timeout: 30_000 });
});

test('the page in English says the same', async ({ page }) => {
  await page.goto('/c/kafka4/g/securite-alertes-triage');
  await expect(page.getByTestId('group-share-top-verdict')).toBeVisible({ timeout: 30_000 });
  await prefs(page).lang('en');
  await expect(page.getByTestId('group-share-top-verdict')).toContainText('Lag unknown');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('group-share-top-verdict')).toContainText('Retard inconnu');
});

test('on a cluster open to actions, a share group has no action on its offsets where a classic group of the same cluster has them', async ({ page }) => {
  // `kafka4act` is `kafka4` open to actions: the buttons are there for a classic group, a consumer group and a streams one.
  for (const name of ['fraud-scorer', 'inventory-sync', 'prod-paiements-ordres-enrichment-app']) {
    await page.goto(`/c/kafka4act/g/${name}`);
    await expect(page.getByTestId('state-pill')).toBeVisible();
    for (const kind of ['reset', 'align'] as const) await expect(page.getByTestId(`group-action-${kind}`)).toBeVisible();
    // 0.59: the deletions are the two lines of the menu « Supprimer ».
    await page.getByTestId('group-action-remove').click();
    for (const kind of ['delete', 'clean'] as const) await expect(page.getByTestId(`group-action-${kind}`)).toBeVisible();
  }
  for (const name of ['notifications-mail-dispatch', 'paiements-relances-batch', 'securite-alertes-triage']) {
    await page.goto(`/c/kafka4act/g/${name}`);
    await expect(page.getByTestId('group-share-top')).toBeVisible({ timeout: 30_000 });
    for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  }
});

test('a classic group of the same cluster keeps its page, and so does a streams group', async ({ page }) => {
  await page.goto('/c/kafka4/g/fraud-scorer');
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('group-share-top')).toHaveCount(0);
  await expect(page.getByTestId('group-view-topics')).toBeVisible();
  await expect(page.getByTestId('group-view-activity')).toBeVisible();
  // The corridor of retention is the one of the lag.
  await page.goto('/c/kafka4/g/fraud-scorer?view=retention');
  await expect(page).toHaveURL(/[?&]view=topics/);
  await expect(page).toHaveURL(/[?&]sub=retention/);
  await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true');

  // A streams group: the page of a consumer group. 0.59: its type is said by the list of the groups (group-types.spec.ts), not here.
  await page.goto('/c/kafka4/g/prod-paiements-ordres-enrichment-app?view=messages');
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('group-share-top')).toHaveCount(0);
  await expect(page.getByTestId('group-view-topics')).toBeVisible();
  // 0.59: view=messages opens the members of the group.
  await expect(page.getByTestId('group-members-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-members-line').first()).toBeVisible();
  await expect(page.getByTestId('group-orphans')).toHaveCount(0);
});

test('the old address of the curves of a consumer group is sent to its Retard', async ({ page }) => {
  // 0.59: view=activity is the Historique of the group; the curves asked there are the drawing of Retard.
  await page.goto('/c/kafka4/g/fraud-scorer?view=activity');
  await expect(page.getByTestId('group-history')).toBeVisible();
  await page.goto('/c/kafka4/g/fraud-scorer?view=activity&sub=curves');
  await expect(page).toHaveURL(/view=topics/);
  await expect(page).toHaveURL(/sub=trajectory/);
  await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-history')).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(/view=activity/);
  await expect(page).not.toHaveURL(/sub=(curves|trajectory)/);
});

// A share group has no curves of its own: their old addresses are sent to the activity.
test('the old addresses of the curves of a share group are sent to its activity', async ({ page }) => {
  for (const query of ['view=activity&sub=curves', 'view=activity&sub=heatmap']) {
    await page.goto(`/c/kafka4/g/notifications-mail-dispatch?${query}`);
    await expect(page).toHaveURL(/[?&]view=topics/);
    await expect(page.getByTestId('group-share-top')).toBeVisible({ timeout: 30_000 });
  }
});
