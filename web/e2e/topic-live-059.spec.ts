import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Activity tab of a topic (0.59): what it receives, who reads it, and whether it is as usual.
const lane = (page: Page, id: string) => page.locator(`[data-testid="frieze-${id}"]`).first();

async function drawn(page: Page) {
  await expect(page.getByTestId('topic-live-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('topic-live').getByTestId('frieze')).toBeVisible({ timeout: 30_000 });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a sound topic: the verdict, a choice on the drawing kept in the address, its link to the readers', async ({ page }) => {
  const problems: string[] = [];
  page.on('pageerror', (e) => problems.push(String(e)));
  await page.goto('/c/demo/t/orders');
  await drawn(page);
  // The usual asks for seven days of readings, which the server of the suite does not have: said, and never as a fault.
  await expect(page.getByTestId('topic-live-top-verdict')).toHaveAttribute('data-niveau', /note|mute/);
  await lane(page, 'kept').click();
  await expect(page).toHaveURL(/[?&]lu=kept/);
  await expect(page.getByTestId('topic-live-detail')).toBeVisible();
  await page.reload();
  await drawn(page);
  await expect(page).toHaveURL(/[?&]lu=kept/);
  await lane(page, 'group:billing').click();
  await expect(page.getByTestId('topic-live-detail')).toContainText('billing');
  await expect(page.getByTestId('topic-live-detail').locator('a[href*="/g/billing"]').first()).toBeVisible();
  expect(problems).toEqual([]);
});

test('a topic with a stopped reader says it, chooses it, and offers its pin', async ({ page }) => {
  await page.goto('/c/banc/t/orders');
  await drawn(page);
  // Another consumer group reads it: the topic is not at fault, and the verdict names the one that is stopped.
  await expect(page.getByTestId('topic-live-top-verdict')).toContainText('analytics est arrêté');
  await expect(page.getByTestId('topic-live-detail')).toContainText('analytics');
  await expect(page.getByTestId('topic-live-pin')).toBeVisible();
});

test('a topic of 1,200 partitions is drawn, and its summit leads to the partitions', async ({ page }) => {
  await page.goto('/c/wide/t/ingest.orders.0000');
  await drawn(page);
  await lane(page, 'bundle').click();
  await expect(page).toHaveURL(/[?&]lu=partition(%3A|:)\d+/);
  await expect(page.getByTestId('topic-live-detail').locator('a[href*="tab="]').first()).toBeVisible();
});

test('the reader chosen comes from the address, an unknown name gives the default choice', async ({ page }) => {
  await page.goto('/c/demo/t/orders');
  await drawn(page);
  const detail = page.getByTestId('topic-live-detail');
  const first = (await detail.locator('h4').first().textContent())!.trim();
  await page.goto('/c/demo/t/orders?lu=group:analytics');
  await drawn(page);
  await expect(detail.locator('h4').first()).toHaveText('analytics');
  await page.goto('/c/demo/t/orders?lu=group:no-such-group');
  await drawn(page);
  await expect(detail.locator('h4').first()).toHaveText(first);
});

test('a topic nobody reads says so and draws no reader', async ({ page }) => {
  await page.goto('/c/demo/t/audit-log');
  await drawn(page);
  await expect(page.getByTestId('topic-live')).toContainText('Aucun consumer group');
  await expect(page.locator('[data-testid^="frieze-group:"]')).toHaveCount(0);
});

test('forty readers: a line stands for the others and leads to all of them', async ({ page }) => {
  await page.route('**/api/v1/clusters/demo/topics/orders/groups?*', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.items = Array.from({ length: 40 }, (_, i) => ({ ...body.items[0], group: `reader-${String(i).padStart(2, '0')}` }));
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/demo/t/orders');
  await drawn(page);
  const lines = page.locator('[data-testid^="frieze-group:"]');
  const shown = await lines.count();
  expect(shown).toBeGreaterThan(0);
  expect(shown).toBeLessThan(40);
  await expect(lane(page, 'others-groups')).toContainText(String(40 - shown));
  await lane(page, 'others-groups').click();
  await expect(page).toHaveURL(/tab=consumers/);
});

test('series that cannot be read: the drawing says so, the verdict of the top stays', async ({ page }) => {
  await page.route('**/api/v1/clusters/demo/flow?*', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const k of ['produced_series', 'read_series', 'lag_series', 'behind_series', 'series_from', 'series_step']) delete body[k];
    body.series_unavailable = true;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/demo/t/orders');
  await drawn(page);
  await expect(page.getByTestId('topic-live-top-verdict')).toBeVisible();
  // The flow alone is missing: it says so and offers to read again, the rest is drawn.
  await expect(page.getByTestId('topic-live')).toContainText('Les séries de ce topic ne sont pas disponibles.');
  await expect(page.getByTestId('topic-live-flow-retry')).toBeVisible();
  await expect(lane(page, 'group:billing')).toBeVisible();
});

test('what is kept that cannot be read leaves no curve and no figure, the other bands stay', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/demo\/curve\?.*kind=topic_bytes/, (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
  await page.goto('/c/demo/t/orders');
  await drawn(page);
  // The band stays, hatched, with nothing to choose in it.
  await expect(page.locator('[data-testid="frieze-kept"][role="button"]')).toHaveCount(0);
  await expect(page.locator('[data-testid="frieze-kept"] path[stroke="var(--accent)"]')).toHaveCount(0);
  await expect(page.getByTestId('topic-live-kept')).toContainText('—');
  await expect(page.getByTestId('topic-live')).toContainText('taille gardée pas lue');
  await expect(page.getByTestId('topic-live-kept-retry')).toBeVisible();
  await expect(lane(page, 'group:billing')).toBeVisible();
});

test('at 1280 px the page does not scroll sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/demo/t/orders');
  await drawn(page);
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});
