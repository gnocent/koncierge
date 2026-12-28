import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Lag tab of the page of a consumer group (0.59): one line a partition, from who produces to who reads. Clusters of the e2e server
// only; the cases it does not replay (many partitions of one topic, two topics) are the real answer of the server, retouched.
const url = (cluster: string, group: string, query = '') => `/c/${cluster}/g/${group}?view=topics${query}`;
const LATE = 'eta-predictor-consumer';

const lines = (page: Page) => page.getByTestId('group-lag-line');
const sheet = (page: Page) => page.getByTestId('group-part-sheet');
const verdict = (page: Page) => page.getByTestId('group-lag-top-verdict');
/** The words of the figures at the head, the answer included. */
const figures = async (page: Page) => (await page.getByTestId('group-lag-top').innerText()).replace(/\s+/g, ' ');

async function drawn(page: Page) {
  await expect(verdict(page)).toBeVisible({ timeout: 30_000 });
  await expect(lines(page).first()).toBeAttached({ timeout: 30_000 });
}

/** The replay of 15 days takes minutes: the lag of the group is there once it has caught up with the present. */
async function waitForLag(page: Page) {
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/lente/groups/${LATE}`)).json()).summary?.lag ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(5000);
}

/** The answer of the server on demo/billing, changed by `change` before the page reads it. */
async function retouch(page: Page, change: (body: any) => void) {
  await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    change(body);
    return route.fulfill({ response: res, json: body });
  });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a late group: how many partitions, the machine that carries the lag, the axes, and a partition chosen by click and by keyboard', async ({ page }) => {
  test.setTimeout(720_000);
  await waitForLag(page);
  await page.goto(url('lente', LATE));
  await drawn(page);
  await expect(verdict(page)).toContainText(/\d+ partitions? sur \d+/);
  await expect(verdict(page)).toContainText(/en retard depuis/);
  expect(new URL(page.url()).searchParams.get('by')).toBeNull();
  await expect(page.getByTestId('group-by-host')).toHaveAttribute('aria-pressed', 'true');
  const late = page.locator('[data-testid="group-lag-line"][data-state="late"]');
  await expect(late).toHaveCount(3);
  await expect(page.locator('[data-testid="group-lag-value"][data-red]')).toHaveCount(1);
  await expect(page.locator('[data-testid="group-lag-value"][data-red]')).toContainText(/\d+ % du retard/);

  await page.getByTestId('group-by-broker').click();
  await expect(page).toHaveURL(/[?&]by=broker/);
  await expect(page.getByTestId('group-by-broker')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => page.getByTestId('group-lag-value').count()).toBeGreaterThan(1);
  await page.getByTestId('group-by-host').click();

  await late.first().click();
  await expect(page).toHaveURL(/[?&]lu=partition(%3A|:)/);
  await expect(sheet(page)).toBeVisible();
  const partition = await late.first().getAttribute('data-partition');
  await expect(sheet(page)).toHaveAttribute('data-partition', partition!);
  // A second click on a partition changes nothing: the detail stays.
  await late.first().click();
  await expect(page).toHaveURL(/[?&]lu=partition(%3A|:)/);

  await late.nth(1).focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=partition/);
  await page.reload();
  await drawn(page);
  await expect(sheet(page)).toHaveAttribute('data-partition', (await late.nth(1).getAttribute('data-partition'))!);
  await late.nth(1).focus();
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
});

test('positions past the end of the log are never told as up to date', async ({ page }) => {
  await page.goto(url('rewind', 'audit-archivage'));
  await expect(verdict(page)).toContainText(/après la fin du log/, { timeout: 90_000 });
  await expect(verdict(page)).not.toContainText(/à jour/);
  await expect(lines(page).first()).toHaveAttribute('data-state', 'past');
  await expect(lines(page).first()).not.toContainText(/à jour/);
  await expect(sheet(page)).toContainText(/trop loin de/i);
});

test('a group without member: what waits, what is deleted, and nobody on every partition', async ({ page }) => {
  await page.goto(url('banc', 'analytics'));
  await drawn(page);
  await expect(verdict(page)).toContainText(/en retard/, { timeout: 30_000 });
  await expect(verdict(page)).toContainText(/aucun lecteur/);
  await expect(page.getByTestId('group-lag-readable').or(page.getByTestId('group-lag-unread'))).toBeVisible();
  await expect(page.getByTestId('group-lag-produced')).toBeVisible();
  await expect(page.getByTestId('group-lag-card')).toContainText(/Aucun membre/);
  await lines(page).first().click();
  await expect(page.getByTestId('group-part-sheet-holder')).toContainText(/personne/);
  await expect(page.getByTestId('group-part-sheet-purge')).toBeVisible();
});

test('the table: a row a partition under the values of the axis, sorted by column, a click chooses the partition', async ({ page }) => {
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await page.getByTestId('group-form-table').click();
  await expect(page).toHaveURL(/[?&]form=table/);
  const rows = page.getByTestId('group-lag-row');
  await expect(rows.first()).toBeVisible();
  const n = await rows.count();
  await expect(page.getByTestId('lag-table-subtotal').first()).toBeVisible();
  const order = () => rows.evaluateAll((els) => els.map((e) => `${e.getAttribute('data-topic')}/${e.getAttribute('data-partition')}`));
  await page.getByTestId('group-lag-sort-partition').click();
  const down = await order();
  await page.getByTestId('group-lag-sort-partition').click();
  await expect.poll(order).not.toEqual(down);
  expect((await order()).length).toBe(n);
  await rows.first().locator('td').nth(1).click();
  await expect(page).toHaveURL(/[?&]lu=partition(%3A|:)/);
  await expect(sheet(page)).toBeVisible();

  // The older addresses: messages opens the table, map and time the drawing, the retention the drawing with a partition chosen.
  await page.goto('/c/demo/g/billing?view=topics&sub=messages');
  await expect(rows.first()).toBeVisible({ timeout: 30_000 });
  for (const sub of ['map', 'trajectory', 'time', 'curves', 'heatmap', 'treemap', 'retention']) {
    await page.goto(url('demo', 'billing', `&sub=${sub}`));
    await drawn(page);
    await expect(page.getByTestId('group-form-map')).toHaveAttribute('aria-pressed', 'true');
  }
  await expect(sheet(page)).toBeVisible();
  await page.goto('/c/demo/g/billing?view=time');
  await drawn(page);
});

test('the filter keeps the figures of the whole and writes q=', async ({ page }) => {
  await retouch(page, (b) => {
    const copy = (x: any) => ({ ...x, topic: `${x.topic}-second` });
    b.positions = [...b.positions, ...b.positions.map(copy)];
    b.topics = [...(b.topics ?? []), ...(b.topics ?? []).map(copy)];
    b.positions_total = b.positions.length;
  });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  const all = await lines(page).count();
  const before = await figures(page);
  await page.getByTestId('group-filter-topic').fill('-second');
  await expect(page).toHaveURL(/[?&]q=/);
  await expect.poll(() => lines(page).count()).toBeLessThan(all);
  expect((await figures(page)).replace(/\d[\d ,.]*/g, '')).toBe(before.replace(/\d[\d ,.]*/g, ''));
});

test('one long topic: a free field filters the lines, not the figures', async ({ page }) => {
  await retouch(page, (b) => {
    const first = b.positions[0];
    b.positions = b.positions.filter((p: any) => p.topic === first.topic);
    b.topics = (b.topics ?? []).filter((t: any) => t.topic === first.topic);
    for (let i = 0; i < 24; i++) b.positions.push({ ...first, partition: 100 + i });
    b.positions_total = b.positions.length;
  });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  const verdictBefore = (await verdict(page).innerText()).replace(/\d[\d ,.]*/g, '');
  await page.getByTestId('group-lag-filter').fill('p123');
  await expect(page).toHaveURL(/[?&]q=p123/);
  await expect(lines(page)).toHaveCount(1);
  expect((await verdict(page).innerText()).replace(/\d[\d ,.]*/g, '')).toBe(verdictBefore);
  await page.getByTestId('group-lag-filter').fill('zzz');
  await expect(page.getByTestId('group-lag-nothing')).toBeVisible();
});

test('at a past date: nothing is projected, and it is said of that date', async ({ page }) => {
  test.setTimeout(720_000);
  await waitForLag(page);
  await page.goto(url('lente', LATE, `&at=${Date.now() - 3_600_000}`));
  await expect(verdict(page)).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('group-lag-catch')).toHaveCount(0);
  await expect(page.getByTestId('group-lag-margin')).toHaveCount(0);
  await expect(page.getByTestId('group-lag-card')).not.toContainText(/maintenant/);
  const todo = page.getByTestId('side-todo');
  if (await todo.count()) await expect(todo).not.toContainText(/rattrapé|perte/);
});

test('the screen holds at 1440 × 900, and at 390 px only the drawing scrolls sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  const card = (await page.getByTestId('group-lag-card').boundingBox())!;
  const band = (await page.getByTestId('time-band').boundingBox())!;
  expect(card.y + card.height).toBeLessThanOrEqual(band.y + 1);
  await page.setViewportSize({ width: 390, height: 800 });
  await expect(page.getByTestId('group-lag-card')).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
});

test('a head of the table is closed and opened by its arrow, which filters nothing', async ({ page }) => {
  await page.goto(url('demo', 'billing', '&form=table'));
  const rows = page.getByTestId('group-lag-row');
  await expect(rows.first()).toBeVisible({ timeout: 30_000 });
  const all = await rows.count();
  const head = page.getByTestId('lag-table-subtotal').first();
  await head.locator('b').first().click();
  await expect(page).toHaveURL(/[?&]lu=host(%3A|:)/);
  await head.getByTestId('lag-table-fold').click();
  await expect.poll(() => rows.count()).toBeLessThan(all);
  await head.getByTestId('lag-table-fold').click();
  await expect(rows).toHaveCount(all);
  await expect(page).not.toHaveURL(/[?&]q=/);
});
