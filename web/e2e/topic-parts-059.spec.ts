import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Partitions tab of a topic (0.59): each partition with its weight on the left, the racks and their brokers on the right.
const url = (topic: string, query = '') => `/c/demo/t/${topic}?tab=partitions${query}`;

async function drawn(page: Page) {
  await expect(page.getByTestId('topic-parts-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('topic-partitions').locator('svg.draw')).toBeVisible({ timeout: 30_000 });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the lines of a topic, the axis and the partition chosen are kept in the address', async ({ page }) => {
  await page.goto(url('orders'));
  await drawn(page);
  const rows = page.locator('[data-testid^="partition-row-"]');
  await expect(rows.first()).toBeVisible();
  await expect(page.locator('[data-testid^="topic-broker-"]').first()).toBeVisible();

  // The lag, that the two consumer groups of the topic always give: the rate has « nothing to share out » when nothing is written.
  await page.getByTestId('topic-parts-by-lag').click();
  await expect(page).toHaveURL(/[?&]by=lag/);
  await expect(page.getByTestId('topic-parts-by-lag')).toHaveAttribute('aria-pressed', 'true');

  await rows.nth(1).focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=partition(%3A|:)1/);
  await page.reload();
  await drawn(page);
  await expect(page.getByTestId('partition-row-1')).toHaveAttribute('aria-pressed', 'true');
});

test('an older address of the tab is sent to the one of today', async ({ page }) => {
  await page.goto(url('orders', '&view=balance&partition=2'));
  await drawn(page);
  await expect(page).not.toHaveURL(/[?&](view|partition)=/);
  await expect(page).toHaveURL(/[?&]by=size/);
  await expect(page.getByTestId('partition-row-2')).toHaveAttribute('aria-pressed', 'true');
});

test('the table says the same partitions, and the field keeps those asked for', async ({ page }) => {
  await page.goto(url('orders'));
  await drawn(page);
  await page.getByTestId('topic-parts-form-table').click();
  await expect(page).toHaveURL(/[?&]form=table/);
  await expect(page.getByTestId('topic-parts-table')).toBeVisible();
  await page.getByTestId('topic-parts-find').fill('p1');
  await expect(page.locator('[data-testid^="partition-row-"]')).toHaveCount(1);
  await page.getByTestId('partition-row-1').click();
  await expect(page.getByTestId('partition-detail-1')).toBeVisible();
  await page.getByTestId('topic-parts-find').fill('zz');
  await page.getByTestId('topic-parts-clear').click();
  await expect(page.getByTestId('partition-row-0')).toBeVisible();
});

// The gestures, on a cluster open to actions (`split31`).
test('the chosen partition leads to its messages, and its move opens the form', async ({ page }) => {
  await page.goto('/c/split31/t/commandes.validees?tab=partitions&lu=partition:1');
  await drawn(page);
  await expect(page.getByTestId('partition-messages-1')).toHaveAttribute('href', /tab=messages.*partition=1/);
  await page.getByTestId('partition-move').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
});

test('leaders moved are offered their return, and the filter counts them', async ({ page }) => {
  // No leader of this topic is away: the reading is told that the first one is.
  await page.route('**/clusters/split31/topics/commandes.validees', async (route) => {
    const answer = await route.fetch();
    const topic = await answer.json();
    topic.partitions[0].preferred = topic.partitions[0].replicas.find((b: number) => b !== topic.partitions[0].leader);
    // The advice is the server's: it says the same leader away.
    topic.advice = [{ code: 'leaders_away', partitions: [topic.partitions[0].id] }];
    await route.fulfill({ response: answer, json: topic });
  });
  await page.goto('/c/split31/t/commandes.validees?tab=partitions');
  await drawn(page);
  const lines = page.locator('[data-testid^="partition-row-"]');
  const all = await lines.count();
  await page.getByTestId('topic-parts-only-away').click();
  await expect(page).toHaveURL(/[?&]only=away/);
  await expect.poll(() => lines.count()).toBeLessThan(all);
  await page.getByTestId('dist-elect').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
});

test('the table: a line other than the one chosen by default stays chosen after its click', async ({ page }) => {
  await page.goto(url('orders', '&form=table'));
  await expect(page.getByTestId('topic-parts-table')).toBeVisible({ timeout: 30_000 });
  const other = page.locator('[data-testid^="partition-row-"][aria-selected="false"]').first();
  const id = (await other.getAttribute('data-testid'))!.slice('partition-row-'.length);
  await other.locator('td').first().click();
  await expect(page).toHaveURL(new RegExp(`[?&]lu=partition(%3A|:)${id}(&|$)`));
  await expect(page.getByTestId(`partition-row-${id}`)).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByTestId(`partition-detail-${id}`)).toBeVisible();
});

test('the export says what narrows the screen', async ({ page }) => {
  // No partition may answer both: the drawing is not awaited, and the column tells none that is not shown.
  await page.goto(url('orders', '&broker=1&q=p99'));
  await expect(page.getByTestId('topic-parts-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('topic-partitions')).toContainText('Aucune partition ne répond au filtre');
  await expect(page.getByTestId(/^partition-detail-/)).toHaveCount(0);
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('export-filters')).toContainText('broker=1');
  await expect(page.getByTestId('export-filters')).toContainText('q=p99');
});
