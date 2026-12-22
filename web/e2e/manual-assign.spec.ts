import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openFilters, crossingUrl, groupUrl } from './conso-helpers';
import { topicAct } from './donnees-helpers';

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

const banner = (page: Page) => page.getByTestId('group-manual-banner');

test('an active manual group says so, lists its committed partitions and has no member zone', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'ledger-sink', 'active');
  // The head is read on the Summary, then the view of the members.
  await page.goto(groupUrl('manual', 'ledger-sink'));
  await expect(page.getByTestId('group-manual')).toHaveText('Affectation manuelle');
  // Active on the stream: the banner says it, no badge of activity.
  await expect(banner(page)).toHaveAttribute('data-kind', 'active');
  await expect(banner(page)).toContainText('Koncierge le juge actif tant que ses positions avancent');
  await expect(page.getByTestId('group-activity')).toHaveCount(0);
  // The figures of the head are in the Lag pane.
  await page.goto(groupUrl('manual', 'ledger-sink', 'topics'));
  await expect(page.getByTestId('group-members-figure')).toContainText('—');
  await expect(page.getByTestId('group-members-figure')).toContainText('aucun : affectation manuelle');
  await expect(page.getByTestId('group-last-commit')).toContainText('il y a');
  await expect(page.getByTestId('group-last-commit')).toContainText('Dernière avancée');
  await page.goto('/c/manual/g/ledger-sink?view=messages');
  // The zone of the committed partitions in place of the members and of the partitions without a member.
  await expect(page.getByTestId('group-member')).toHaveCount(0);
  await expect(page.getByTestId('group-orphans')).toHaveCount(0);
  await expect(page.getByTestId('group-scale')).toHaveCount(0);
  await expect(page.getByTestId('group-committed')).toContainText('Partitions commitées');
  await expect(page.getByTestId('group-committed-row')).toHaveCount(6);
  await expect(page.getByTestId('group-committed-table')).toContainText('Dernier commit');
  await expect(page.getByTestId('group-committed-row').first()).toContainText('ledger.entries');
  await expect(page.getByTestId('group-committed-row').first()).toContainText('il y a');
  // None committed long ago: nothing is said to have stopped.
  await expect(page.locator('[data-testid="group-committed-row"][data-stale="true"]')).toHaveCount(0);
  await expect(page.getByTestId('group-stale-count')).toHaveCount(0);
  // Where it stands, since it reads.
  await expect(page.getByTestId('group-stop-ledger.entries')).toContainText('Là où il en est');
});

test('a stopped manual group says since when, and shows where it stopped', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto(groupUrl('manual', 'nightly-export'));
  await expect(page.getByTestId('group-manual')).toBeVisible();
  await expect(page.getByTestId('group-activity')).toHaveAttribute('data-activity', 'inactive');
  await expect(page.getByTestId('group-activity')).toHaveText('arrêté');
  // The banner of the v15 is the proof of the verdict now (v16, A6).
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'stopped');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('ses commits n’avancent plus depuis');
  await expect(banner(page)).toHaveCount(0);
  await page.goto(groupUrl('manual', 'nightly-export', 'topics'));
  await expect(page.getByTestId('group-last-commit')).toContainText('il y a');
  await page.goto('/c/manual/g/nightly-export?view=messages');
  await expect(page.getByTestId('group-stop-exports.requests')).toContainText('Là où il s’est arrêté');
  await expect(page.getByTestId('group-committed-row')).toHaveCount(4);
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
  // The banner is a block of the head (the Summary pane of the v34): read there, then the positions of the view.
  await page.goto(groupUrl('manual', 'fraud-feed'));
  await expect(banner(page)).toHaveAttribute('data-kind', 'active');
  await page.goto('/c/manual/g/fraud-feed?view=messages');
  const stale = page.locator('[data-testid="group-committed-row"][data-stale="true"]');
  await expect(stale).toHaveCount(1);
  await expect(stale).toContainText('fraud.signals');
  // The simulator dates the partition at the start of the stream, which replayed fifteen minutes: twelve minutes at least by then.
  await expect(stale).toContainText(/il y a (1[2-9] min|[2-5]\d min|\d+ h)/);
  await expect(stale).toContainText('ne commite plus');
  await expect(page.getByTestId('group-stale-count')).toHaveText('1 ne commite plus');
  // The server says it, not the page: the partition 4, dated by the stream, and no topic of its own.
  const summary = (await (await page.request.get('/api/v1/clusters/manual/groups/fraud-feed')).json()).summary;
  expect(summary.stalled).toEqual([expect.objectContaining({ topic: 'fraud.signals', partition: 4 })]);
  expect(summary.stalled[0].no_commit).toBeUndefined();
  await expect(page.getByTestId('group-stalled-topics')).toHaveCount(0);
  // The others commit: the group is not said stopped.
  await expect(page.locator('[data-testid="group-committed-row"][data-stale="false"]')).toHaveCount(5);
  await expect(page.getByTestId('group-activity')).toHaveCount(0);
});

test('a manual group seen on one commit only is not judged', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'legacy-loader', 'unknown');
  await page.goto(groupUrl('manual', 'legacy-loader'));
  await expect(page.getByTestId('group-activity')).toHaveText('inconnu');
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'unknown');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('moins de deux avancées');
  await expect(banner(page)).toHaveCount(0);
  await page.goto(groupUrl('manual', 'legacy-loader', 'topics'));
  await expect(page.getByTestId('group-last-commit')).toContainText('—');
  await expect(page.getByTestId('group-last-commit')).toContainText('inconnu');
});

test('without the stream, the judgement is on the positions and says it is coarser', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manualnoflux', 'ledger-sink', 'active');
  await page.goto(groupUrl('manualnoflux', 'ledger-sink'));
  await expect(page.getByTestId('group-activity')).toHaveText('actif (d’après les positions)');
  await expect(banner(page)).toHaveAttribute('data-kind', 'active-positions');
  await expect(banner(page)).toContainText('positions relevées toutes les 15 s');
  // No date of last commit without the stream: neither in the strip (Lag pane) nor by partition.
  await page.goto(groupUrl('manualnoflux', 'ledger-sink', 'topics'));
  await expect(page.getByTestId('group-last-commit')).toContainText('inconnu');
  await page.goto('/c/manualnoflux/g/ledger-sink?view=messages');
  await expect(page.getByTestId('group-committed-row')).toHaveCount(6);
  await expect(page.getByTestId('group-committed-table')).not.toContainText('Dernier commit');
  await expect(page.getByTestId('group-stale-count')).toHaveCount(0);

  // Stopped, and indistinguishable from stuck: the problem stays raised.
  await judged(page, 'manualnoflux', 'nightly-export', 'inactive');
  await page.goto(groupUrl('manualnoflux', 'nightly-export'));
  // The verdict says « Indéterminé »: no red badge « arrêté avec du retard » next to it.
  await expect(page.getByTestId('group-activity')).toHaveCount(0);
  await expect(page.getByTestId('group-verdict')).toHaveAttribute('data-verdict', 'unknown');
  await expect(page.getByTestId('group-verdict-name')).toHaveText('Indéterminé');
  await expect(page.getByTestId('group-verdict-proof').first()).toContainText('arrêté, bloqué ou commits rares, impossible à distinguer');
  await expect(page.getByTestId('group-verdict-source')).toHaveText('D’après les relevés');
  await expect(banner(page)).toHaveCount(0);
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
  await page.goto(groupUrl('manual', 'ledger-sink'));
  await expect(banner(page)).toHaveAttribute('data-kind', 'pending');
  await expect(banner(page)).toContainText('pas encore lu les positions de ce consumer group');
  await expect(banner(page)).not.toContainText('date passée');
});

test('a coordinated group keeps its page: members, bars, no manual badge', async ({ page }) => {
  await page.goto(groupUrl('banc', 'analytics'));
  await expect(page.getByTestId('group-manual')).toHaveCount(0);
  await expect(page.getByTestId('group-manual-banner')).toHaveCount(0);
  await expect(page.getByTestId('group-members-figure')).toHaveCount(0);
  await page.goto('/c/banc/g/analytics?view=members&sub=balance');
  await expect(page.getByTestId('group-positions')).toBeVisible();
  await expect(page.getByTestId('group-balance')).toBeVisible();
  await expect(page.getByTestId('group-committed')).toHaveCount(0);
  // No member and a lag: stopped, as ever.
  await expect(page.getByTestId('group-stop-orders')).toContainText('Là où il s’est arrêté');
});

test('at a past date a manual group is marked but not judged', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  const at = String(Date.now() - 5 * 60_000);
  await page.goto(groupUrl('manual', 'nightly-export', undefined, { at }));
  await expect(page.getByTestId('group-manual')).toBeVisible();
  await expect(banner(page)).toHaveAttribute('data-kind', 'past');
  await expect(page.getByTestId('group-activity')).toHaveCount(0);
  await expect(page.getByTestId('group-last-commit')).toHaveCount(0);
  await page.goto(groupUrl('manual', 'nightly-export', 'messages', { at }));
  // Not said stopped: nothing says it.
  await expect(page.getByTestId('group-stop-exports.requests')).toContainText('Là où il en est');
});

test('a reset of an active manual group warns that the consumer will write its positions again', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'ledger-sink', 'active');
  await page.goto('/c/manual/g/ledger-sink?view=messages');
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
  await expect(table.locator('thead th')).toContainText(['Nom', 'Coordination', 'État', 'Verdict', 'Membres']);
  const cell = (group: string, i: number) => table.locator('tbody tr', { hasText: group }).locator('td').nth(i);
  // name, type, coordination, state, verdict, coordinator (v31: its own column after the verdict), members
  const at = [2, 3, 4, 6];
  for (const [group, expected] of [
    ['ledger-sink', ['Affectation manuelle', 'Vide', 'sain', '—']],
    ['nightly-export', ['Affectation manuelle', 'Vide', 'arrêté', '—']],
    ['legacy-loader', ['Affectation manuelle', 'Vide', 'indéterminé', '—']],
    ['billing', ['Consumer group coordonné', 'Stable', 'sain', '2']],
    // Empty in Kafka and nobody in it: stopped, whatever its commits.
    ['analytics', ['Consumer group coordonné', 'Vide', 'arrêté', '0']],
  ] as const) {
    for (const [i, text] of expected.entries()) await expect(cell(group, at[i])).toHaveText(text);
  }
  await expect(table.locator('th', { hasText: 'Verdict' })).toHaveAttribute('aria-description', /Un seul mot par consumer group/);
});

test('at a past date the list says the same of a manual group in its column and in its blocks: not judged, undetermined', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto(`/c/manual/org?tab=groups&as=table&coordination=manual&at=${Date.now() - 5 * 60_000}`);
  const table = page.getByTestId('org-groups');
  await openFilters(page);
  await expect(table.locator('tbody tr')).toHaveCount(4);
  // The same words in the four cells of the column, as the block that counts them.
  await expect(table.locator('tbody tr td:nth-child(5)')).toHaveText(Array(4).fill('indéterminé'));
  await expect(page.getByTestId('org-verdict').getByRole('button')).toHaveText([
    /^Tous \(4\) ?$/,
    ...['Rattrapé par la rétention', 'Bloqué', 'Arrêté', 'Partition chaude', 'Lent', 'Sain', 'Inactif'].map((word) => new RegExp(`^${word} \\(0\\) ?$`)),
    /^Indéterminé \(4\) ?$/,
  ]);
});

test('the blocks Coordination and Verdict filter the list on the server and say what each would give', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await judged(page, 'manual', 'legacy-loader', 'unknown');
  await page.goto('/c/manual/org?tab=groups&as=table');
  const table = page.getByTestId('org-groups');
  await openFilters(page);
  const coord = page.getByTestId('org-coordination');
  const verdict = page.getByTestId('org-verdict');
  await expect(coord.getByRole('button')).toHaveText([/^Tous \(\d+\) ?$/, /^Consumer group coordonné \(\d+\) ?$/, /^Affectation manuelle \(4\) ?$/]);
  await expect(verdict.getByRole('button')).toHaveText([
    /^Tous \(\d+\) ?$/,
    /^Rattrapé par la rétention \(0\) ?$/,
    /^Bloqué \(0\) ?$/,
    /^Arrêté \(\d+\) ?$/,
    /^Partition chaude \(1\) ?$/,
    /^Lent \(\d+\) ?$/,
    /^Sain \(\d+\) ?$/,
    /^Inactif \(0\) ?$/,
    /^Indéterminé \(1\) ?$/,
  ]);
  await expect(page.getByTestId('org-coordination-all')).toHaveAttribute('aria-pressed', 'true');

  await page.getByTestId('org-coordination-manual').click();
  await expect(page).toHaveURL(/coordination=manual/);
  await expect(table.locator('tbody tr')).toHaveCount(4);
  await expect(table).not.toContainText('billing');
  await expect(page.getByTestId('org-chip-coordination')).toContainText('Affectation manuelle');
  // The verdict blocks count the manual groups now: ledger-sink, fraud-feed, nightly-export, legacy-loader.
  await expect(verdict.getByRole('button')).toHaveText([
    /^Tous \(4\) ?$/,
    /^Rattrapé par la rétention \(0\) ?$/,
    /^Bloqué \(0\) ?$/,
    /^Arrêté \(1\) ?$/,
    /^Partition chaude \(1\) ?$/,
    /^Lent \(0\) ?$/,
    /^Sain \(1\) ?$/,
    /^Inactif \(0\) ?$/,
    /^Indéterminé \(1\) ?$/,
  ]);

  await page.getByTestId('org-verdict-stopped').click();
  await expect(table.locator('tbody tr')).toHaveCount(1);
  await expect(table).toContainText('nightly-export');
  // The coordination blocks count with the verdict on: one manual group, the coordinated ones that are stopped.
  await expect(page.getByTestId('org-coordination-manual')).toContainText('(1)');

  await page.getByTestId('org-coordination-coordinated').click();
  await expect(table.locator('tbody tr')).not.toHaveCount(0);
  await expect(table).not.toContainText('nightly-export');
  await expect(table.locator('tbody tr td:nth-child(3)')).toHaveText(/^Consumer group coordonné$/);
  await expect(table.locator('tbody tr td:nth-child(5)')).toHaveText(/^arrêté$/);
});

test('with no manual-assignment consumer, its block says so', async ({ page }) => {
  await page.goto('/c/demo/org?tab=groups&coordination=manual');
  await openFilters(page);
  await expect(page.getByTestId('org-no-manual')).toHaveText('Aucun consommateur à affectation manuelle sur ce cluster.');
  await expect(page.getByTestId('org-coordination-manual')).toContainText('(0)');
  // Another filter on: the sentence would not be true of the cluster, the usual one stands.
  await page.goto('/c/demo/org?tab=groups&coordination=manual&state=Stable');
  await expect(page.getByTestId('org-no-manual')).toHaveCount(0);
  await expect(page.getByTestId('org-no-match')).toBeVisible();
});

test('the topic page judges its manual readers by their commits, not by their members', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await page.goto('/c/manual/t/exports.requests?tab=consumers&view=table');
  await expect(page.getByTestId('consumer-nightly-export')).toContainText('arrêté');
  await expect(page.getByTestId('consumer-nightly-export').locator('td').nth(2)).toHaveText('—');
  // Active: it has no member, and it is not said stopped.
  await page.goto('/c/manual/t/ledger.entries?tab=consumers&view=table');
  await expect(page.getByTestId('consumer-ledger-sink')).toBeVisible();
  await expect(page.getByTestId('consumer-ledger-sink').locator('td').nth(1)).not.toContainText('arrêté');
  await expect(page.getByTestId('consumer-ledger-sink').locator('td').nth(2)).toHaveText('—');
});

test('the page of a topic read by a manual group does not call it stopped while it commits', async ({ page }) => {
  test.setTimeout(120_000);
  await judged(page, 'manual', 'nightly-export', 'inactive');
  await judged(page, 'manual', 'fraud-feed', 'active');
  const health = page.getByTestId('crossing-health');
  // Active: it has no member, and the page does not say it is stopped, however far behind it is.
  await page.goto(crossingUrl('manual', 'fraud-feed', 'fraud.signals'));
  await expect(health).toBeVisible();
  await expect(health).not.toContainText('arrêté');
  await page.goto(crossingUrl('manual', 'ledger-sink', 'ledger.entries'));
  await expect(health).not.toContainText('arrêté');
  // Stopped, with lag.
  await page.goto(crossingUrl('manual', 'nightly-export', 'exports.requests'));
  await expect(health).toContainText('arrêté avec du retard');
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
  const stopped = page.getByTestId('issue-stopped_with_lag');
  await expect(stopped).toContainText('3 consumer groups en retard sans lecteur');
  await stopped.click();
  await expect(page.locator('.help')).toContainText('Aucun membre actif ni commit récent, et des messages attendent d’être lus.');
  const objects = page.locator('.objects');
  await expect(objects).toContainText('nightly-export');
  await expect(objects).toContainText('legacy-loader');
  await expect(objects).toContainText('analytics');
  await expect(objects).not.toContainText('ledger-sink');
  await expect(objects).not.toContainText('fraud-feed');
});
