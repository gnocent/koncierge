import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// v34 L2.5b (A9b): the Tableau of Retard › Tableau, one row per partition read, all topics together. The cases of the margin are built on the
// real answer of the group (one position of it modified), as the spec of the members does: the retention of the demo cluster is not tight.
const URL = groupUrl('demo', 'billing') + '?view=topics&sub=map&form=table'; // 0.57: the Tableau is the table form of Retard › Carte
const rows = (page: Page) => page.getByTestId('group-lag-row');

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the Tableau has the title and the legend of the model, and rows of several topics', async ({ page }) => {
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
  await expect(page.getByTestId('group-lag-table-block').getByRole('heading', { level: 3 })).toHaveText('Récapitulatif : une ligne par partition lue');
  const legend = page.getByTestId('group-lag-legend');
  await expect(legend).toContainText('Une ligne par partition lue, tous topics confondus');
  await expect(legend).toContainText('≈ : retard en temps estimé (retard ÷ débit lu), non mesuré');
  await expect(legend).toContainText('barres en racine carrée');
  const topics = await rows(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-topic')));
  expect(new Set(topics).size).toBeGreaterThan(1);
});

test('the sort on the lag in time puts the « — » last in both directions, and no cell says Infinity or NaN', async ({ page }) => {
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  const times = async () => rows(page).evaluateAll((els) => els.map((e) => (e.querySelectorAll('td.cell')[1] as HTMLElement).innerText.trim()));
  const sort = page.getByTestId('group-lag-sort-time');
  for (const dir of ['descending', 'ascending']) {
    await sort.click();
    await expect(page.locator('th[aria-sort]')).toHaveAttribute('aria-sort', /ascending|descending/);
    if ((await page.locator('th[aria-sort]').getAttribute('aria-sort')) !== dir) await sort.click();
    await expect(page.locator('th[aria-sort]')).toHaveAttribute('aria-sort', dir);
    const list = await times();
    const firstDash = list.findIndex((x) => x.startsWith('—'));
    if (firstDash >= 0) for (const x of list.slice(firstDash)) expect(x.startsWith('—'), `${dir}: ${list.join(' | ')}`).toBe(true);
  }
  const text = await page.getByTestId('group-lag-table').innerText();
  expect(text).not.toMatch(/Infinity|NaN/);
});

test('an open margin says « ≤ », and a position with no last advance says « — »', async ({ page }) => {
  await page.route(/\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const [first, second] = body.positions ?? [];
    if (first) Object.assign(first, { retention_left_ms: 3_600_000, retention_left_open: true });
    if (second) delete second.last_advance;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  await expect(page.locator('td.margin', { hasText: '≤' }).first()).toBeVisible();
  await expect(page.locator('td.last.dash', { hasText: '—' }).first()).toBeVisible();
});

test('at a date, the lag in time and the margin say « — » with their bubble', async ({ page }) => {
  const live = (await (await page.request.get('/api/v1/clusters/demo/groups/billing/retention')).json()) as { at: number };
  await page.goto(URL + `&at=${live.at - 600_000}`);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  const n = await rows(page).count();
  await expect(page.locator('td.margin.dash')).toHaveCount(n);
  for (let i = 0; i < n; i++) await expect(rows(page).nth(i).locator('td.cell').nth(1)).toHaveText(/—/);
  await page.getByTestId('group-lag-table').locator('th', { hasText: 'Marge' }).hover();
  await expect(page.locator('#tip-bubble')).toContainText('direct');
});

// v34 L2.6 (A9c): the trend of each partition is a micro-curve of its lag over the period, one request of lag grid per topic.
test('a row carries the trend of its partition, read by one lag grid per topic', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    const u = new globalThis.URL(r.url());
    if (u.pathname.endsWith('/lag-grid')) asked.push(u.searchParams.get('topic') ?? '');
  });
  await page.goto(URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  await expect(rows(page).first().getByTestId('group-lag-trend')).toBeVisible();
  await expect(page.getByTestId('group-lag-trend-spark').first()).toBeVisible({ timeout: 30_000 });
  expect(asked.length).toBeGreaterThan(0);
  expect(new Set(asked).size).toBe(asked.length);
});

// 0.57 (was v34 L2.7b, hd): a group that reads one topic has no map of topics: its only block fills the map, and the former frames are gone.
test('a group that reads one topic shows one block of partitions alone, without the map of topics', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing') + '?view=topics&by=topic');
  await expect(page.getByTestId('group-axis-map-block')).toHaveCount(1);
  await expect(page.getByTestId('group-map-frame')).toHaveCount(0);
  await expect(page.getByTestId('group-treemap')).toHaveCount(0);
});

// 0.57 (was: titled « Retard par partition, groupé par topic »): the map of a group of several topics sits under its radiography, one block per topic.
test('a group that reads several topics has the radiography and the map by topic, with no title of the former map', async ({ page }) => {
  await page.goto('/c/wide/g/archive?view=topics&by=topic');
  await expect(page.getByTestId('group-radiography')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-axis-map-block').nth(1)).toBeVisible();
  await expect(page.getByTestId('group-map-title-block')).toHaveCount(0);
  await expect(page.getByTestId('group-treemap')).toHaveCount(0);
});

// 0.57: the table form carries a subtotal line per value of the axis chosen.
test('the table form has a subtotal line per topic when the axis is the topic', async ({ page }) => {
  await page.goto(URL + '&by=topic');
  await expect(rows(page).first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('lag-table-subtotal').first()).toBeVisible();
});
