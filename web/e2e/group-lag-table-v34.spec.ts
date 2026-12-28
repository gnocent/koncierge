import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, readsTwoTopics } from './conso-helpers';

// v34 L2.5b (A9b): the Tableau of Retard › Tableau, one row per partition read, all topics together. The cases of the margin are built on the
// real answer of the group (one position of it modified), as the spec of the members does: the retention of the demo cluster is not tight.
const URL = groupUrl('demo', 'billing') + '?view=topics&sub=map&form=table'; // 0.57: the Tableau is the table form of Retard › Carte
const rows = (page: Page) => page.getByTestId('group-lag-row');

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the table has the legend of its ages, and rows of several topics', async ({ page }) => {
  // The demo group reads one topic: its real answer is given a second one (its positions copied under another name) to see rows of several topics.
  await page.route(/\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const more = (body.positions ?? []).map((p: { topic: string }) => ({ ...p, topic: `${p.topic}-second` }));
    body.positions = [...(body.positions ?? []), ...more];
    body.topics = [...(body.topics ?? []), ...(body.topics ?? []).map((x: { topic: string }) => ({ ...x, topic: `${x.topic}-second` }))];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  // The legend says the scale of the ages, over the period of the strip.
  await expect(page.getByTestId('group-lag-card')).toContainText('24 h :');
  await expect(page.getByTestId('group-lag-card')).toContainText(/retard/i);
  const topics = await rows(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-topic')));
  expect(new Set(topics).size).toBeGreaterThan(1);
});

test('the sort on the age puts the « – » last in both directions, and no cell says Infinity or NaN', async ({ page }) => {
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  // The ages under each value of the axis, in the order of the lines.
  const times = () =>
    page.getByTestId('group-lag-table').locator('tbody tr').evaluateAll((els) => {
      const out: string[][] = [[]];
      for (const e of els) {
        if (e.getAttribute('data-testid') === 'lag-table-subtotal') out.push([]);
        else out[out.length - 1].push((e.querySelector('td[data-col="time"]') as HTMLElement).innerText.trim());
      }
      return out;
    });
  const sort = page.getByTestId('group-lag-sort-time');
  const head = page.locator('th[aria-sort]');
  for (const dir of ['descending', 'ascending']) {
    await sort.click();
    await expect(head).toHaveAttribute('aria-sort', /ascending|descending/);
    if ((await head.getAttribute('aria-sort')) !== dir) await sort.click();
    await expect(head).toHaveAttribute('aria-sort', dir);
    for (const list of await times()) {
      const firstDash = list.findIndex((x) => x.startsWith('–'));
      if (firstDash >= 0) for (const x of list.slice(firstDash)) expect(x.startsWith('–'), `${dir}: ${list.join(' | ')}`).toBe(true);
    }
  }
  expect(await page.getByTestId('group-lag-table').innerText()).not.toMatch(/Infinity|NaN/);
});

test('an open margin says « ≤ », and a position with no last advance says « – »', async ({ page }) => {
  let silent = '';
  await page.route(/\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const [first, second] = body.positions ?? [];
    if (second) silent = `[data-testid="group-lag-row"][data-topic="${second.topic}"][data-partition="${second.partition}"]`;
    if (first) Object.assign(first, { retention_left_ms: 3_600_000, retention_left_open: true });
    if (second) delete second.last_advance;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  await expect(page.locator('td[data-col="margin"]', { hasText: '≤' }).first()).toBeVisible();
  // The column of the last advance folds beside the right column: the partition says it there.
  await page.locator(silent).locator('td[data-col="lag"]').click();
  await expect(page.getByTestId('group-part-sheet-commit')).toContainText('–');
});

test('at a date, the time left before a loss says « – » with its bubble', async ({ page }) => {
  const live = (await (await page.request.get('/api/v1/clusters/demo/groups/billing/retention')).json()) as { at: number };
  await page.goto(URL + `&at=${live.at - 600_000}`);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  const n = await rows(page).count();
  await expect(rows(page).locator('td[data-col="margin"]', { hasText: '–' })).toHaveCount(n);
  await rows(page).first().locator('td[data-col="margin"]').hover();
  await expect(page.locator('#tip-bubble')).toContainText('direct');
});

// v34 L2.6 (A9c): the period of each partition is a band of ages in its row, from one lag grid per topic.
test('a row carries the period of its partition, read by one lag grid per topic', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    const u = new globalThis.URL(r.url());
    if (u.pathname.endsWith('/lag-grid')) asked.push(u.searchParams.get('topic') ?? '');
  });
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  await expect(rows(page).first().locator('td[data-col="day"] svg')).toBeVisible({ timeout: 30_000 });
  expect(asked.length).toBeGreaterThan(0);
  expect(new Set(asked).size).toBe(asked.length);
});

// 0.59 (was v34 L2.7b): a group that reads one topic has no axis by topic.
test('a group that reads one topic has its lines alone, without the axis by topic nor a map of topics', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&by=topic');
  await expect(page.getByTestId('group-lag-line').first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-by-topic')).toBeDisabled();
  await expect(page.getByTestId('group-map-frame')).toHaveCount(0);
  await expect(page.getByTestId('group-treemap')).toHaveCount(0);
});

// 0.59 (was 0.57: the radiography and a map with one block per topic): a group of too many topics gathers its partitions by family of topics, in one drawing.
test('a group that reads several topics has one drawing of its partitions by family of topics, with no title of the former map', async ({ page }) => {
  await page.goto('/c/wide/g/archive?view=topics&by=topic');
  const drawing = page.getByTestId('group-lag-crowd').locator('xpath=..'); // the texts stand beside the zone that is pointed
  for (const family of ['events', 'orders', 'audit', 'metrics']) await expect(drawing).toContainText(family, { timeout: 25_000 });
  await expect(page.getByTestId('group-map-title-block')).toHaveCount(0);
  await expect(page.getByTestId('group-treemap')).toHaveCount(0);
});

// 0.57: the table form carries a subtotal line per value of the axis chosen.
test('the table form has a subtotal line per topic when the axis is the topic', async ({ page }) => {
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(URL + '&by=topic');
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('lag-table-subtotal')).toHaveCount(2);
  await expect(page.getByTestId('group-topic-orders')).toBeVisible();
  await expect(page.getByTestId('group-topic-said').first()).toHaveText(/à jour|en retard/);
});

test('a click in the empty of the drawing of a large group takes the choice back', async ({ page }) => {
  await page.goto('/c/wide/g/archive?view=topics&by=topic&lu=family:events');
  const zone = page.getByTestId('group-lag-crowd').locator('rect.zone');
  await expect(zone).toBeVisible({ timeout: 60_000 });
  await zone.click({ position: { x: 2, y: 2 } });
  await expect(page).not.toHaveURL(/[?&]lu=/);
});
