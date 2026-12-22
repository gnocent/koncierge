import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { expectGroupView } from './conso-helpers';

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
  await page.goto('/c/storm/g/stock-reservations');
  const banner = page.getByTestId('group-rebalances-banner');
  await expect(banner).toContainText('Rééquilibrages répétés :');
  await expect(banner).toContainText('le plus long 48 s');
  await expect(banner).toContainText('le dernier il y a');
  await expect(banner).toContainText(`Un membre qui part et revient sans cesse (${rb.top_member}`);
  // The figure of the rebalances is in the History pane.
  await page.goto('/c/storm/g/stock-reservations?view=activity');
  const figure = page.getByTestId('group-rebalances');
  await expect(figure).toContainText('Rééquilibrages');
  await expect(figure).toContainText('en 1 h');
  await expect(figure).toContainText('le plus long 48 s');
  await expect(page.getByTestId('group-rebalances-count')).toHaveText(/^\d+ en 1 h$/);
  // The link opens the curves of the group (Lag, v34), where its rebalances are bands; the changes that list them are in the Activity.
  await page.getByTestId('group-rebalances-history').click();
  await expectGroupView(page, 'history', 'stock-reservations');
  await expect(page.getByTestId('group-trajectory')).toBeVisible();
  await page.goto('/c/storm/g/stock-reservations?view=activity');
  await expect(page.getByTestId('group-changes')).toBeVisible();
  await expect(page.getByTestId('group-change').first()).toHaveAttribute('data-type', 'group_rebalanced');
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
  await page.goto('/c/storm/g/fraud-scorer-v2');
  const banner = page.getByTestId('group-rebalances-banner');
  await expect(banner).toContainText('Changements d’affectation répétés :');
  await expect(banner).not.toContainText('Un membre qui part');
  await page.goto('/c/storm/g/fraud-scorer-v2?view=activity');
  await expect(page.getByTestId('group-rebalances')).toContainText('Changements d’affectation');
  await expect(page.getByTestId('group-rebalances')).toHaveAttribute('data-source', 'epoch');
  // The card of the home page, with the line of each group: its count in the hour and its longest.
  await page.goto('/c/storm');
  const card = page.getByTestId('issue-group_rebalancing');
  await expect(card).toContainText('consumer groups aux rééquilibrages répétés');
  await card.click();
  const lines = page.getByTestId('issue-rebalance-line');
  await expect(lines.filter({ hasText: 'le plus long 48 s' }).first()).toHaveText(/^\d+ en 1 h, le plus long 48 s$/);
  await expect(lines).toHaveText([/^\d+ en 1 h(, le plus long .+)?$/, /^\d+ en 1 h(, le plus long .+)?$/]);
});

test('a calm group says 0 in 1 h, without a banner', async ({ page }) => {
  test.setTimeout(120_000);
  await rebalancesOf(page, 'stock-reservations', 5); // the replay has made its rebalances: a calm group has none to show
  await page.goto('/c/storm/g/billing?view=activity');
  await expect(page.getByTestId('group-members-figure').or(page.getByTestId('group-state'))).toBeVisible();
  await expect(page.getByTestId('group-rebalances')).toContainText('Rééquilibrages');
  await expect(page.getByTestId('group-rebalances-count')).toHaveText('0 en 1 h');
  await expect(page.getByTestId('group-rebalances-banner')).toHaveCount(0);
});
