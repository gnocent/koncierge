import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openFilters, crossingUrl, groupUrl } from './conso-helpers';
import { topicAct } from './donnees-helpers';
import { showColumns } from './frame-helpers';

// Consumers that assign their partitions themselves (assign(), Flink, Spark; v15, C6.4), on the
// preset manual of the simulator: ledger-sink is active, nightly-export stopped after three minutes,
// fraud-feed commits all but one partition, legacy-loader never committed twice. `manual` reads the
// stream of __consumer_offsets, `manualnoflux` does not: its groups are judged on the captures, coarser.
// The two clusters replay fifteen minutes in thirty seconds before they hold what is asserted below.

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Listed {
  name: string;
  coordination?: string;
  active?: string;
  active_source?: string;
  indiscernible?: boolean;
}

/** The judgement of a group, as the list gives it: asked until the replay has made it. */
const judged = (page: Page, cluster: string, group: string, active: string) =>
  expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/${cluster}/groups?q=${group}`);
        return ((await r.json()).items as Listed[] | null)?.find((g) => g.name === group)?.active;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe(active);

/** The redrawn tabs: the verdict of the server in the pill of the head, how a manual group is judged in the bubble of the verdict line. */
const pill = (page: Page) => page.getByTestId('state-pill');
const activity = (page: Page) => page.getByTestId('group-activity-top-verdict');
const rows = (page: Page) => page.getByTestId('group-lag-row');
const table = (cluster: string, group: string, query = '') => `/c/${cluster}/g/${group}?view=topics&form=table${query}`;

test('an active manual group says so, names its undeclared reader and has no tab of members', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'ledger-sink', 'active');
  await page.goto('/c/manual/g/ledger-sink');
  // Active on the stream: said in the bubble of the verdict.
  await expect(activity(page)).toHaveAttribute('aria-description', /Koncierge le juge actif tant que ses positions avancent/);
  await expect(page.getByTestId('activity-undeclared')).toBeVisible();
  await expect(page.getByTestId('group-top-members')).toContainText('inconnu');
  await expect(page.getByTestId('group-view-members')).toHaveCount(0);
  // The addresses of the members of before lead to the Activity.
  for (const view of ['members', 'messages']) {
    await page.goto(`/c/manual/g/ledger-sink?view=${view}`);
    await expect(page.getByTestId('activity-undeclared')).toBeVisible();
    await expect(page).not.toHaveURL(/view=/);
  }
  await page.goto(table('manual', 'ledger-sink'));
  await expect(rows(page)).toHaveCount(6);
  await expect(rows(page).first()).toHaveAttribute('data-topic', 'ledger.entries');
  await expect(page.getByTestId('group-lag-table')).toContainText('Lecteur non déclaré');
});

test('a stopped manual group says since when, and shows where it stopped', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto('/c/manual/g/nightly-export');
  await expect(activity(page)).toHaveAttribute('data-niveau', 'bad');
  await expect(activity(page)).toContainText('Plus rien lu depuis');
  await expect(pill(page)).toHaveAttribute('title', /ses commits n’avancent plus depuis/);
  await expect(page.getByTestId('activity-undeclared')).toHaveCount(0);
  await page.goto(table('manual', 'nightly-export'));
  await expect(rows(page)).toHaveCount(4);
});

test('a partition that no longer commits, behind, is told apart while the group still runs', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'fraud-feed', 'active');
  // « Active » is said early in the replay, the frozen partition later, and its age is counted to the date of the reading, which
  // the replay moves: wait until the server says the partition frozen for twelve minutes (run alone, the test came before that).
  await expect
    .poll(
      async () => {
        const g = await (await page.request.get('/api/v1/clusters/manual/groups/fraud-feed')).json();
        const s = (g.summary?.stalled ?? [])[0];
        return s ? g.at - s.since : 0;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBeGreaterThanOrEqual(12 * 60_000);
  await page.goto(table('manual', 'fraud-feed'));
  const stale = page.locator('[data-testid="group-lag-row"][data-stuck="true"]');
  await expect(stale).toHaveCount(1);
  await expect(stale).toHaveAttribute('data-topic', 'fraud.signals');
  await expect(rows(page)).toHaveCount(6);
  // The server says it, not the page: the partition 4, dated by the stream, and no topic of its own.
  const summary = (await (await page.request.get('/api/v1/clusters/manual/groups/fraud-feed')).json()).summary;
  expect(summary.stalled).toEqual([expect.objectContaining({ topic: 'fraud.signals', partition: 4 })]);
  expect(summary.stalled[0].no_commit).toBeUndefined();
  // The others commit: the group is not said stopped.
  await page.goto('/c/manual/g/fraud-feed');
  await expect(activity(page)).toHaveAttribute('aria-description', /ses positions avancent/);
});

test('a manual group seen on one commit only is not judged', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'legacy-loader', 'unknown');
  await page.goto('/c/manual/g/legacy-loader');
  await expect(pill(page)).toContainText('Indéterminé');
  await expect(pill(page)).toHaveAttribute('title', /moins de deux avancées/);
  await expect(activity(page)).toHaveAttribute('data-niveau', 'mute');
  await expect(activity(page)).toHaveAttribute('aria-description', /pas encore vu deux avancées/);
});

test('without the stream, the judgement is on the positions and says it is coarser', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manualnoflux', 'ledger-sink', 'active');
  await page.goto('/c/manualnoflux/g/ledger-sink');
  await expect(activity(page)).toHaveAttribute('aria-description', /positions relevées toutes les 15 s/);
  await page.goto(table('manualnoflux', 'ledger-sink'));
  await expect(rows(page)).toHaveCount(6);

  // Stopped, and indistinguishable from stuck: the problem stays raised, the verdict of the server says it is not settled.
  await judged(page, 'manualnoflux', 'nightly-export', 'inactive');
  await page.goto('/c/manualnoflux/g/nightly-export');
  await expect(pill(page)).toContainText('Indéterminé');
  await expect(pill(page)).toHaveAttribute('title', /arrêté, bloqué ou commits rares, impossible à distinguer/);
});

test('live before the first reading a manual group is not yet judged, which is not a past date', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'ledger-sink', 'active');
  // The server says nothing of the judgement while it holds no reading: what it then sends, played back.
  await page.route(/\/api\/v1\/clusters\/manual\/groups\/ledger-sink(\?.*)?$/, async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    delete body.summary.active;
    delete body.summary.active_source;
    delete body.summary.last_advance;
    await route.fulfill({ response, json: body });
  });
  await page.goto('/c/manual/g/ledger-sink');
  await expect(activity(page)).toHaveAttribute('data-niveau', 'mute');
  await expect(activity(page)).toHaveAttribute('aria-description', /pas encore lu les positions de ce consumer group/);
  await expect(activity(page)).not.toHaveAttribute('aria-description', /date passée/);
});

test('a coordinated group keeps its page: members, bars, no manual badge', async ({ page }) => {
  await page.goto(groupUrl('banc', 'analytics'));
  await expect(page.getByTestId('group-manual')).toHaveCount(0);
  await expect(page.getByTestId('group-manual-banner')).toHaveCount(0);
  await expect(page.getByTestId('group-members-figure')).toHaveCount(0);
  await page.goto('/c/banc/g/analytics?view=members&sub=balance');
  // No member: the members tab draws the partitions nobody reads, each with what it has left.
  await expect(page.getByTestId('group-members-nobody')).toContainText('6 partitions');
  await expect(page.getByTestId('group-committed')).toHaveCount(0);
  // No member and a lag: stopped, as ever, and the column says where it stopped in the partition chosen.
  await expect(pill(page)).toContainText('Arrêté');
  await expect(page.getByTestId('side-panel').or(page.getByRole('complementary', { name: 'Colonne de droite' })).first()).toContainText(/Position lue\s*\d/);
});

test('at a past date a manual group is marked but not judged', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  const at = String(Date.now() - 5 * 60_000);
  await page.goto(`/c/manual/g/nightly-export?at=${at}`);
  // Not said stopped: nothing says it.
  await expect(activity(page)).toHaveAttribute('data-niveau', 'mute');
  await expect(activity(page)).toHaveAttribute('aria-description', /à une date passée/);
});

test('a reset of an active manual group warns that the consumer will write its positions again', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'ledger-sink', 'active');
  await page.goto('/c/manual/g/ledger-sink');
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-earliest').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-group_reads_still')).toContainText('Ce consommateur lit encore');
  await expect(page.getByTestId('action-warning-group_reads_still')).toContainText('il réécrira ces positions à son prochain commit');
});

// --- the list of consumers and the other views that judge a group stopped ------------------------------

test('the list of consumers says the coordination and the verdict apart from the state in Kafka', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto('/c/manual/org?tab=groups');
  await page.getByTestId('org-as-table').click();
  const table = page.getByTestId('org-groups');
  // The coordination is a column to tick; the verdict of Koncierge is headed « État », the state in Kafka « État Kafka ».
  await showColumns(page, 'org-groups', 'coordination');
  await expect(table.locator('thead th')).toContainText(['Consumer group', 'État', 'État Kafka', 'Membres', 'Coordination']);
  const cell = (group: string, column: string) => table.locator('tbody tr', { hasText: group }).locator(`td[data-col="${column}"]`);
  const at = ['coordination', 'state', 'verdict', 'members'];
  for (const [group, expected] of [
    ['ledger-sink', ['Affectation manuelle', 'Vide', 'Sain', '–']],
    ['nightly-export', ['Affectation manuelle', 'Vide', 'Arrêté', '–']],
    ['legacy-loader', ['Affectation manuelle', 'Vide', 'Indéterminé', '–']],
    ['billing', ['Consumer group coordonné', 'Stable', 'Sain', '2']],
    // Empty in Kafka and nobody in it: stopped, whatever its commits.
    ['analytics', ['Consumer group coordonné', 'Vide', 'Arrêté', '0']],
  ] as const) {
    for (const [i, text] of expected.entries()) await expect(cell(group, at[i])).toHaveText(text);
  }
  await expect(table.locator('th').filter({ hasText: /^\s*État\s*$/ })).toHaveAttribute('aria-description', /Un seul mot par consumer group/);
});

test('at a past date the list says the same of a manual group in its column and in its options: not judged, undetermined', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto(`/c/manual/org?tab=groups&as=table&coordination=manual&at=${Date.now() - 5 * 60_000}`);
  const table = page.getByTestId('org-groups');
  await openFilters(page);
  await expect(table.locator('tbody tr')).toHaveCount(4);
  // The same words in the four cells of the column, as the option that counts them.
  await expect(table.locator('td[data-col="verdict"]')).toHaveText(Array(4).fill('Indéterminé'));
  for (const v of ['retention', 'stuck', 'stopped', 'hot_partition', 'slow', 'unsettled', 'healthy', 'idle']) await expect(page.getByTestId(`org-verdict-${v}`)).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-unknown')).toContainText('(4)');
});

test('the options Coordination and Verdict filter the list on the server and say what each would give', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await judged(page, 'manual', 'legacy-loader', 'unknown');
  await page.goto('/c/manual/org?tab=groups&as=table');
  const table = page.getByTestId('org-groups');
  await showColumns(page, 'org-groups', 'coordination');
  await openFilters(page);
  await expect(page.getByTestId('org-coordination-coordinated')).toContainText(/\(\d+\)/);
  await expect(page.getByTestId('org-coordination-manual')).toContainText('(4)');
  await expect(page.getByTestId('org-verdict-retention')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-stuck')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-hot_partition')).toContainText('(1)');
  await expect(page.getByTestId('org-verdict-unsettled')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-idle')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-unknown')).toContainText('(1)');
  await expect(page.getByTestId('filter-line').locator('[data-testid$="-retirer"]')).toHaveCount(0);

  await page.getByTestId('org-coordination-manual').click();
  await expect(page).toHaveURL(/coordination=manual/);
  await expect(table.locator('tbody tr')).toHaveCount(4);
  await expect(table).not.toContainText('billing');
  await expect(page.getByTestId('org-coordination-manual-retirer')).toContainText('Affectation manuelle');
  // The verdict options count the manual groups now: ledger-sink, fraud-feed, nightly-export, legacy-loader.
  await openFilters(page);
  await expect(page.getByTestId('org-verdict-retention')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-stuck')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-stopped')).toContainText('(1)');
  await expect(page.getByTestId('org-verdict-hot_partition')).toContainText('(1)');
  await expect(page.getByTestId('org-verdict-slow')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-unsettled')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-healthy')).toContainText('(1)');
  await expect(page.getByTestId('org-verdict-idle')).toContainText('(0)');
  await expect(page.getByTestId('org-verdict-unknown')).toContainText('(1)');

  await page.getByTestId('org-verdict-stopped').click();
  await expect(table.locator('tbody tr')).toHaveCount(1);
  await expect(table).toContainText('nightly-export');
  // The coordination blocks count with the verdict on: one manual group, the coordinated ones that are stopped.
  await expect(page.getByTestId('org-coordination-manual')).toContainText('(1)');

  await page.getByTestId('org-coordination-coordinated').click();
  await expect(table.locator('tbody tr')).not.toHaveCount(0);
  await expect(table).not.toContainText('nightly-export');
  await expect(table.locator('td[data-col="coordination"]')).toHaveText(/^Consumer group coordonné$/);
  await expect(table.locator('td[data-col="verdict"]')).toHaveText(/^Arrêté$/);
});

test('with no manual-assignment consumer, its block says so', async ({ page }) => {
  await page.goto('/c/demo/org?tab=groups&coordination=manual');
  await openFilters(page);
  // The empty state also holds the button that takes the filter off.
  await expect(page.getByTestId('org-no-manual')).toContainText('Aucun consommateur à affectation manuelle sur ce cluster.');
  await expect(page.getByTestId('org-coordination-manual')).toContainText('(0)');
  // Another filter on: the sentence would not be true of the cluster, the usual one stands.
  await page.goto('/c/demo/org?tab=groups&coordination=manual&state=Stable');
  await expect(page.getByTestId('org-no-manual')).toHaveCount(0);
  await expect(page.getByTestId('org-no-match')).toBeVisible();
});

test('the topic page judges its manual readers by their commits, not by their members', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto('/c/manual/t/exports.requests?tab=consumers&form=table');
  await expect(page.getByTestId('consumer-nightly-export')).toContainText(/arrêté/i);
  await expect(page.getByTestId('consumer-nightly-export').locator('td').nth(2)).toHaveText('–');
  // Active: it has no member, and it is not said stopped.
  await page.goto('/c/manual/t/ledger.entries?tab=consumers&form=table');
  await expect(page.getByTestId('consumer-ledger-sink')).toBeVisible();
  await expect(page.getByTestId('consumer-ledger-sink').locator('td').nth(1)).not.toContainText(/arrêté/i);
  await expect(page.getByTestId('consumer-ledger-sink').locator('td').nth(2)).toHaveText('–');
});

test('the page of a topic read by a manual group does not call it stopped while it commits', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await judged(page, 'manual', 'fraud-feed', 'active');
  // The page of one topic of a group is the page of the group filtered on the topic: the pill and the figures of the head judge it.
  const band = page.getByRole('navigation', { name: 'Indicateurs' });
  // Active: it has no member, and the page does not say it is stopped, however far behind it is.
  for (const [group, topic] of [['fraud-feed', 'fraud.signals'], ['ledger-sink', 'ledger.entries']]) {
    await page.goto(crossingUrl('manual', group, topic));
    await expect(page).toHaveURL(new RegExp(`q=${topic.replace('.', '\\.')}`));
    await expect(band).toContainText('non lus');
    await expect(pill(page)).toBeVisible();
    await expect(pill(page)).not.toContainText(/arrêté/i);
    await expect(band).not.toContainText(/arrêté/i);
  }
  // Stopped, with lag.
  await page.goto(crossingUrl('manual', 'nightly-export', 'exports.requests'));
  await expect(pill(page)).toContainText('Arrêté');
  await expect(band).toContainText(/[1-9][\d\s ,]*(k |M )?(messages )?non lus/);
});

test('aligning the groups of a topic reads a manual group active, stopped or unknown by its commits', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await judged(page, 'manual', 'legacy-loader', 'unknown');
  await page.goto('/c/manual/t/ledger.entries');
  await topicAct(page, 'topic-align-action');
  await expect(page.getByTestId('align-ref-ledger-sink')).toHaveAttribute('data-active', 'true');
  await expect(page.getByTestId('align-ref-ledger-sink')).toContainText('actif');
  await expect(page.getByTestId('align-ref-ledger-sink')).not.toContainText('membre');
  // The targets of a transfer: the active ones are marked, a manual group that commits among them.
  await page.getByTestId('align-mode-transfer').click();
  await expect(page.getByTestId('align-target-fraud-feed')).toHaveAttribute('data-marked', 'true');
  await expect(page.getByTestId('align-target-nightly-export')).not.toHaveAttribute('data-marked', 'true');

  await page.goto('/c/manual/t/exports.requests');
  await topicAct(page, 'topic-align-action');
  await expect(page.getByTestId('align-ref-nightly-export')).toHaveAttribute('data-active', 'false');
  await expect(page.getByTestId('align-ref-nightly-export')).toContainText('arrêté');

  await page.goto('/c/manual/t/payments');
  await topicAct(page, 'topic-align-action');
  await expect(page.getByTestId('align-ref-legacy-loader')).toHaveAttribute('data-active', 'false');
  await expect(page.getByTestId('align-ref-legacy-loader')).toContainText('inconnu');
});

test('the home counts the manual groups that stopped committing, not those that commit', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto('/c/manual');
  // The home shows a broker in its column: the problems of the cluster are one click away.
  await page.getByTestId('board-elsewhere').click();
  const stopped = page.getByTestId('issue-stopped_with_lag');
  await expect(stopped).toContainText('3 consumer groups en retard sans lecteur');
  // What the problem means is in the bubble of its line.
  await expect(stopped).toHaveAttribute('aria-description', /Aucun membre actif ni commit récent, et des messages attendent d’être lus\./);
  await stopped.click();
  const objects = page.getByTestId('issues-panel');
  await expect(objects).toContainText('nightly-export');
  await expect(objects).toContainText('legacy-loader');
  await expect(objects).toContainText('analytics');
  await expect(objects).not.toContainText('ledger-sink');
  await expect(objects).not.toContainText('fraud-feed');
});
