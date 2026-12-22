import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { groupTab } from './conso-helpers';

// The page of a share group (v17, A7), on the cluster `kafka4`: the broker holds the positions and counts the lag, so the page
// reads and offers nothing to change; no zone of partitions without a member, no corridor of retention, no commits. The three
// share groups of the preset: notifications-mail-dispatch (4 members, a lag that moves), paiements-relances-batch (no member,
// a lag of 2 310) and securite-alertes-triage (a lag the broker did not give).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const OFFSET_ACTIONS = ['reset', 'align', 'delete', 'clean'] as const;

test('a share group with members: read only, a banner, and the partitions as the broker counts them', async ({ page }) => {
  await page.goto('/c/kafka4/g/notifications-mail-dispatch');
  await expect(page.getByTestId('group-state')).toHaveText('Stable');
  await expect(page.getByTestId('group-type')).toHaveAttribute('data-type', 'share');
  await expect(page.getByTestId('group-type-protocol')).toHaveText('simple');
  // The verdict is the usual one, with the proof of the share group in words.
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'healthy');
  await expect(page.getByTestId('group-verdict-proof')).toContainText('messages en attente, sans hausse continue du retard');

  await expect(page.getByTestId('group-share-banner')).toHaveText('Share group : les positions sont tenues par le broker. Reset, alignement et nettoyage ne sont pas proposés.');
  // No action on the offsets, whatever the role: none of the four buttons.
  for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toHaveCount(0);
  await expect(page.getByTestId('group-share-unreadable')).toHaveCount(0);

  // The figures: members, topics, partitions, and the lag with what it counts.
  const strip = page.getByTestId('group-share-strip');
  await expect(strip.locator('.figure').nth(0)).toContainText('4');
  await expect(strip.locator('.figure').nth(0)).toContainText('Membres');
  await expect(strip.locator('.figure').nth(1)).toContainText('Topics');
  await expect(page.getByTestId('group-share-partitions-figure')).toContainText('6');
  await expect(page.getByTestId('group-share-lag')).toContainText('Retard');
  await expect(page.getByTestId('group-share-lag')).toContainText('messages pas encore acquittés, comptés par le broker');

  // The table by partition: the start is approximate, the lag is the broker's, several members share a partition.
  const table = page.getByTestId('group-share-table');
  await expect(table.locator('thead th')).toHaveText(['Topic', 'Partition', 'Offset de début du groupe ≈', 'Fin', 'Retard', 'Membres']);
  await table.locator('thead th').nth(2).hover();
  await expect(page.locator('#tip-bubble')).toContainText('Approximatif');
  await expect(page.locator('#tip-bubble')).toContainText('« Fin » moins « Début » ne donne pas le retard');
  const rows = page.getByTestId('group-share-row');
  await expect(rows).toHaveCount(6);
  await expect(rows.first().locator('td').nth(0)).toHaveText('notifications.mail.a-envoyer');
  await expect(rows.first().locator('td').nth(5)).toHaveText(/^\d+ membres?$/);
  const holders = await rows.locator('td:nth-child(6)').allInnerTexts();
  expect(holders.some((h) => /^([2-9]) membres$/.test(h))).toBe(true);
  // Start and end are figures, and the end minus the start is not the lag the row shows.
  const cells = async (i: number) => (await rows.nth(i).locator('td').allInnerTexts()).map((c) => Number(c.replace(/\D/g, '')));
  const [, , start, end, lag] = await cells(0);
  expect(end - start).not.toBe(lag);

  // The members, and what the page of a classic group has and this one has not.
  await expect(page.getByTestId('group-share-member')).toHaveCount(4);
  await expect(page.getByTestId('group-orphans')).toHaveCount(0);
  await expect(page.getByTestId('group-member')).toHaveCount(0);
  // Three tabs only: the lag, the settings, the activity; no tab of a view that needs a position.
  await expect(page.locator('[data-testid^="group-view-"]')).toHaveText(['Retard', 'Réglages', 'Historique']);
  await expect(page.getByTestId('group-view-retention')).toHaveCount(0);
  await expect(page.getByTestId('group-view-time')).toHaveCount(0);
  await expect(page.getByTestId('group-rebalances')).toHaveCount(0);
});

test('the corridor of retention and the views that need a position are not reached by the address either', async ({ page }) => {
  await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=retention');
  await expect(page.getByTestId('group-share-view')).toBeVisible();
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  // The history is the curves, under the activity.
  await expect(page.getByTestId('group-view-activity')).toBeVisible();
  // v34 L2.11 (M5): the curves of a share group are under Activité (a consumer group has them under Retard).
  await page.getByTestId('group-view-activity').click();
  await page.getByTestId('group-sub-curves').click();
  await expect(page.getByTestId('group-curves')).toBeVisible();
  await expect(page.getByTestId('curve-group_total')).toBeVisible();
  // No commit, no delay in seconds.
  await expect(page.getByTestId('curve-group_behind')).toHaveCount(0);
  await expect(page.getByTestId('group-commits')).toHaveCount(0);
});

test('a share group with no member: stopped, the table of members says so, the lag is read all the same', async ({ page }) => {
  await page.goto('/c/kafka4/g/paiements-relances-batch');
  await expect(page.getByTestId('group-state')).toHaveText('Vide');
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'stopped');
  await expect(page.getByTestId('group-verdict-name')).toHaveText('Arrêté');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('Aucun membre connecté');
  await expect(page.getByTestId('group-share-banner')).toBeVisible();
  for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toHaveCount(0);

  await expect(page.getByTestId('group-share-no-member')).toHaveText('Aucun membre : personne ne livre ces messages. Le retard est lu quand même.');
  await expect(page.getByTestId('group-share-member')).toHaveCount(0);
  await expect(page.getByTestId('group-members-figure')).toContainText('0');
  // The lag, 2 310 messages, is on the page: in the figure and by partition (963 + 577 + 770).
  await expect(page.getByTestId('group-share-lag')).toContainText('2 310');
  const rows = page.getByTestId('group-share-row');
  await expect(rows).toHaveCount(3);
  const lags = (await rows.locator('td:nth-child(5)').allInnerTexts()).map((c) => Number(c.replace(/\D/g, '')));
  expect(lags.reduce((a, b) => a + b, 0)).toBe(2310);
  await expect(rows.locator('td:nth-child(6)')).toHaveText(['0 membre', '0 membre', '0 membre']);
  await expect(page.getByTestId('group-share-unreadable')).toHaveCount(0);
});

test('a share group whose lag was not read: a warning with the cause in words, dashes, never 0', async ({ page }) => {
  await page.goto('/c/kafka4/g/securite-alertes-triage');
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'unknown');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('Le broker n’a pas donné le retard du groupe');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('le compte de Koncierge n’a pas le droit Describe sur ce groupe');
  await expect(page.getByTestId('group-share-banner')).toBeVisible();
  const warn = page.getByTestId('group-share-unreadable');
  await expect(warn).toHaveText('Retard non lu : le compte de Koncierge n’a pas le droit Describe sur ce groupe');
  await expect(warn).toHaveClass(/warn/);

  // The lag is a dash in the figure and in the table, and the members are known.
  await expect(page.getByTestId('group-share-lag').locator('b')).toHaveText('—');
  await expect(page.getByTestId('group-share-partitions-figure').locator('b')).toHaveText('—');
  await expect(page.getByTestId('group-share-member')).toHaveCount(2);
  const row = page.getByTestId('group-share-row');
  await expect(row).toHaveCount(1);
  await expect(row.locator('td').nth(0)).toHaveText('securite.alertes.a-traiter');
  await expect(row.locator('td').nth(1)).toHaveText('—');
  await expect(row.locator('td').nth(4)).toHaveText('—');
  await row.locator('td').nth(4).hover();
  await expect(page.locator('#tip-bubble')).toContainText('Retard non lu : le compte de Koncierge n’a pas le droit Describe sur ce groupe');
  for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toHaveCount(0);
});

// A view at a date holds the lag by topic of the series, not the positions (review I3): the page says that lag, dashes for what is
// not kept, and a dash, never 0, when the series hold none. The dated answer is the live one of the same group, reduced to what
// the server gives at a date (no position, `partitions` at 0 on the line of a topic), since the shared cluster has no history.
for (const [name, lag] of [['kept', 2310], ['none', undefined]] as const) {
  test(`a share group at a date, ${name === 'kept' ? 'with a series' : 'with no series'}: the lag of the series or a dash, never 0`, async ({ page }) => {
    const group = 'paiements-relances-batch';
    await page.route(`**/api/v1/clusters/kafka4/groups/${group}?*at=*`, async (route) => {
      const live = await (await page.request.get(`/api/v1/clusters/kafka4/groups/${group}`)).json();
      const topics = [...new Set<string>(live.positions.map((p: { topic: string }) => p.topic))];
      const summary = { ...live.summary, lag: lag, lag_max: undefined, partitions: undefined };
      if (lag === undefined) delete summary.lag;
      await route.fulfill({
        json: { ...live, live: false, summary, positions: [], positions_total: 0, topics: lag === undefined ? [] : topics.map((topic) => ({ topic, partitions: 0, lag })) },
      });
    });
    await page.goto(`/c/kafka4/g/${group}?at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('group-share-banner')).toBeVisible();
    const figure = page.getByTestId('group-share-lag').locator('b');
    await expect(figure).toHaveText(lag === undefined ? '—' : '2 310');
    const row = page.getByTestId('group-share-row').first();
    await expect(row.locator('td').nth(1)).toHaveText('—');
    await expect(row.locator('td').nth(2)).toHaveText('—');
    await expect(row.locator('td').nth(4)).toHaveText(lag === undefined ? '—' : '2 310');
    if (lag !== undefined) await expect(page.getByTestId('group-share-notkept')).toContainText('pas gardés dans l’historique');
  });
}

test('the page in English says the same', async ({ page }) => {
  await page.goto('/c/kafka4/g/securite-alertes-triage');
  await expect(page.getByTestId('group-share-unreadable')).toBeVisible();
  await prefs(page).lang('en');
  await expect(page.getByTestId('group-share-banner')).toHaveText('Share group: the positions are held by the broker. Reset, alignment and cleaning are not offered.');
  await expect(page.getByTestId('group-share-unreadable')).toHaveText('Lag not read: the Koncierge account has no Describe right on this group');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('The broker did not give the lag of the group');
  await page.goto('/c/kafka4/g/paiements-relances-batch');
  await expect(page.getByTestId('group-share-no-member')).toHaveText('No member: nobody delivers these messages. The lag is read all the same.');
  await expect(page.getByTestId('group-share-lag')).toContainText('messages not yet acknowledged, counted by the broker');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('group-share-banner')).toContainText('Share group : les positions');
});

test('on a cluster open to actions, a share group has no action on its offsets where a classic group of the same cluster has them', async ({ page }) => {
  // `kafka4act` is `kafka4` open to actions: the buttons are there for a classic group, a consumer group and a streams one.
  for (const name of ['fraud-scorer', 'inventory-sync', 'prod-paiements-ordres-enrichment-app']) {
    await page.goto(`/c/kafka4act/g/${name}`);
    await expect(page.getByTestId('group-state')).toBeVisible();
    for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toBeVisible();
  }
  for (const name of ['notifications-mail-dispatch', 'paiements-relances-batch', 'securite-alertes-triage']) {
    await page.goto(`/c/kafka4act/g/${name}`);
    await expect(page.getByTestId('group-share-banner')).toBeVisible();
    for (const kind of OFFSET_ACTIONS) await expect(page.getByTestId(`group-action-${kind}`)).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  }
});

test('a classic group of the same cluster keeps its page, and so does a streams group', async ({ page }) => {
  await page.goto('/c/kafka4/g/fraud-scorer');
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-share-banner')).toHaveCount(0);
  await expect(page.getByTestId('group-share-view')).toHaveCount(0);
  await expect(page.getByTestId('group-view-topics')).toBeVisible();
  await expect(page.getByTestId('group-view-activity')).toBeVisible();
  // The corridor of retention is the one of the lag.
  await page.goto('/c/kafka4/g/fraud-scorer?view=retention');
  await expect(page.getByTestId('group-retention')).toBeVisible();

  // A streams group: the page of the v15 and v16, with the type in the header only.
  await page.goto('/c/kafka4/g/prod-paiements-ordres-enrichment-app?view=messages');
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('group-type')).toHaveAttribute('data-type', 'streams');
  await expect(page.getByTestId('group-share-banner')).toHaveCount(0);
  await expect(page.getByTestId('group-share-view')).toHaveCount(0);
  await expect(page.getByTestId('group-view-topics')).toBeVisible();
  // 0.57: view=messages opens the balance of the members (the table by machine) in place of the old cards.
  await expect(page.getByTestId('group-positions')).toBeVisible();
  await expect(page.getByTestId('balance-member').first()).toBeVisible();
  await expect(page.getByTestId('group-orphans')).toHaveCount(0);
});

// v34 L2.11a: the curves have one place by kind of group; the page sends the other address there by a replace (no entry of the history, no loop).
test('the curves of a share group stay under Activité: the address under Retard is sent there', async ({ page }) => {
  for (const sub of ['curves', 'heatmap']) {
    await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=topics');
    await page.goto(`/c/kafka4/g/notifications-mail-dispatch?view=topics&sub=${sub}`);
    await expect(page).toHaveURL(/view=activity/);
    await expect(page).toHaveURL(/sub=curves/);
    await expect(page.getByTestId('group-curves')).toBeVisible();
    await expect(page.getByTestId('group-activity-block')).toHaveCount(0);
    // A replace: going back leaves the page of the lag, not the address that was sent on.
    await page.goBack();
    await expect(page).toHaveURL(/view=topics/);
    await expect(page).not.toHaveURL(/sub=/);
  }
});

test('the curves of a consumer group are under Retard › Trajectoire: the address under Activité is sent there', async ({ page }) => {
  await page.goto('/c/kafka4/g/fraud-scorer?view=activity');
  await expect(page.getByTestId('group-activity-block')).toBeVisible();
  await page.goto('/c/kafka4/g/fraud-scorer?view=activity&sub=curves');
  // 0.57: the curves of a consumer group are the Trajectoire of the lag.
  await expect(page).toHaveURL(/view=topics/);
  await expect(page).toHaveURL(/sub=trajectory/);
  await expect(page.getByTestId('group-trajectory')).toBeVisible();
  await expect(page.getByTestId('group-activity-block')).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(/view=activity/);
  await expect(page).not.toHaveURL(/sub=(curves|trajectory)/);
});

// v34 L2.11 review: opened straight on its curves, a share group stays there (the group is not loaded yet when the page first reads the address).
test('a share group opened directly on its curves stays under Activité, with no hop and no entry of the history', async ({ page }) => {
  const entries = await page.evaluate(() => history.length);
  await page.goto('/c/kafka4/g/notifications-mail-dispatch?view=activity&sub=curves');
  await expect(page.getByTestId('group-curves')).toBeVisible();
  await expect(page).toHaveURL(/view=activity/);
  await expect(page).toHaveURL(/sub=curves/);
  await expect(page).not.toHaveURL(/view=topics/);
  // The entries of the history are counted from the session (the login left its own): the opening is one, a hop would be a second.
  expect(await page.evaluate(() => history.length)).toBeLessThanOrEqual(entries + 1);
});
