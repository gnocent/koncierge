import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { problems } from './physique-helpers';

// The rebalances of a group on its page (v16, C1.4), on the preset storm of the simulator:
// stock-reservations loses a member and gets it back every two minutes (48 s per rebalance), fraud-scorer-v2 is of
// the consumer protocol (KIP-848) and its epoch climbs, billing is calm. The cluster `storm` replays fifteen
// minutes in thirty seconds, then reads the stream of __consumer_offsets: the hour holds the rebalances.

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Summary {
  count: number;
  longest_ms: number;
  source: string;
  top_member?: string;
}

/** What the API says of the rebalances of a group, asked until the replay has made `count` of them. */
const rebalancesOf = async (page: Page, group: string, count: number): Promise<Summary> => {
  let found: Summary | undefined;
  await expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/storm/groups/${group}`);
        found = (await r.json()).summary?.rebalances;
        return found?.count ?? 0;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBeGreaterThanOrEqual(count);
  return found!;
};

test('a group whose member leaves and comes back in a loop shows its rebalances, the longest, and says why', async ({ page }) => {
  test.setTimeout(120_000);
  const rb = await rebalancesOf(page, 'stock-reservations', 5);
  expect(rb.source).toBe('stream');
  expect(rb.longest_ms).toBe(48_000);
  expect(rb.top_member).toBeTruthy();
  // What the banner of before said is read in the History tab: the count over the period shown, the longest, the last one and who leaves.
  await page.goto('/c/storm/g/stock-reservations?view=activity');
  const verdict = page.getByTestId('group-history-top-verdict');
  await expect(verdict).toContainText(/\d+ rééquilibrages en \d+ (min|h)/);
  // The screen names a member by its client.id, not by its identifier: the one the loop takes out is the third, named by the group alone while it is away.
  expect(rb.top_member).toMatch(/^stock-reservations-[0-9a-f]{32}$/);
  await expect(verdict).toContainText(/stock-reservations(-3)? part et revient/);
  await expect(page.getByTestId('group-history')).toContainText('48 s chacun');
  await expect(page.getByTestId('group-rebalance-body')).toContainText(/Rééquilibrage|Un départ, un retour/);
  // The figure leads to the table of the rebalances.
  await page.getByTestId('group-history-stopped').click();
  await expect(page).toHaveURL(/rbview=table/);
  await expect(page.getByTestId('group-rebalance').first()).toHaveAttribute('data-type', 'group_rebalanced');
  // The same group is a problem of the cluster.
  const issues = await (await page.request.get('/api/v1/clusters/storm/issues')).json();
  const named = (issues.items as { kind: string; items?: { name: string }[] }[]).filter((i) => i.kind === 'group_rebalancing').flatMap((i) => i.items ?? []);
  expect(named.map((i) => i.name)).toContain('stock-reservations');
  // The server says the longest one in the object, for the card of the home page.
  const items = (issues.items as { kind: string; items?: { name: string; longest_ms?: number }[] }[]).filter((i) => i.kind === 'group_rebalancing').flatMap((i) => i.items ?? []);
  expect(items.find((i) => i.name === 'stock-reservations')?.longest_ms).toBe(48_000);
});

test('a group of the consumer protocol counts the changes of its assignment, and names no member', async ({ page }) => {
  test.setTimeout(120_000);
  const rb = await rebalancesOf(page, 'fraud-scorer-v2', 10);
  expect(rb.source).toBe('epoch');
  expect(rb.top_member).toBeUndefined();
  await page.goto('/c/storm/g/fraud-scorer-v2?view=activity');
  // Changes that Kafka counts without their hour nor their member: the answer says how many, the drawing marks the hour they were counted over, and no member is named.
  const verdict = page.getByTestId('group-history-top-verdict');
  await expect(verdict).toContainText(/\d+ changements d’affectation en 1 h/);
  await expect(verdict).toContainText('Kafka ne dit pas quel membre part ou revient');
  await expect(verdict).not.toContainText('part et revient');
  await expect(page.getByTestId('group-ribbon-changes')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-history-changes').locator('xpath=..')).toContainText('entre deux captures');
  await expect(page.getByTestId('group-advice-do-churnUnnamed')).toContainText('dans les journaux des clients');
  // The problem of the map, with the line of each group: its count in the hour and its longest.
  await page.goto('/c/storm');
  await problems(page, 'group_rebalancing');
  const card = page.getByTestId('issue-group_rebalancing');
  await expect(card).toContainText('consumer groups aux rééquilibrages répétés');
  await card.click();
  const lines = page.getByTestId('issue-rebalance-line');
  await expect(lines.filter({ hasText: 'le plus long 48 s' }).first()).toHaveText(/^\d+ redémarrages? en 1 h, rééquilibrage le plus long 48 s$/);
  await expect(lines).toHaveText([/^\d+ redémarrages? en 1 h(, rééquilibrage le plus long .+)?$/, /^\d+ redémarrages? en 1 h(, rééquilibrage le plus long .+)?$/]);
});

test('a calm group says it has no rebalance', async ({ page }) => {
  test.setTimeout(120_000);
  await rebalancesOf(page, 'stock-reservations', 5); // the replay has made its rebalances: a calm group has none to show
  await page.goto('/c/storm/g/billing?view=activity');
  await expect(page.getByTestId('group-history-top-verdict')).toBeVisible();
  await expect(page.getByTestId('group-ribbon-count')).toHaveText('aucun');
  await expect(page.getByTestId('group-history').getByRole('group', { name: 'Rééquilibrages' }).getByRole('button')).toHaveCount(0);
});
