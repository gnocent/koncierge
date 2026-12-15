import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The thread of a topic (0.38, step 5b): the Résumé of a topic at `?view=fil` draws the Flux lane on the shared axis of hours.
// `demo` replays its readings in the first seconds: `orders` is read by two groups (analytics, billing), `audit-log` by none (flow.spec.ts, « without reader »).
const CLUSTER = 'demo';
const fil = (topic: string, query = '') => `/c/${CLUSTER}/t/${topic}?view=fil${query}`;
const flowRoute = `**/api/v1/clusters/${CLUSTER}/flow?*`;

/** The groups the flow names for a topic (the server's own answer), in the order the server gives them. */
async function groupsOf(page: Page, topic: string): Promise<string[]> {
  const r = await page.request.get(`/api/v1/clusters/${CLUSTER}/flow?topic=${topic}`);
  expect(r.ok()).toBe(true);
  const f = await r.json();
  return (f.groups ?? []).map((g: { name: string }) => g.name);
}

/** The point of the plot at `part` (0 to 1) of the axis, on the height of the lane of the flux. */
async function plotPoint(page: Page, part: number) {
  const axis = (await page.getByTestId('fil-axis').boundingBox())!;
  const lane = (await page.getByTestId('fil-flux').boundingBox())!;
  return { x: axis.x + axis.width * part, y: lane.y + lane.height / 2 };
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the thread of a topic draws the produced ribbon, the read ribbon, the axis of hours and the unit', async ({ page }) => {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil')).toBeVisible();
  await expect(page.getByTestId('fil-flux')).toBeVisible();
  await expect(page.getByTestId('fil-flux').getByTestId('fil-flux-produced').first()).toBeAttached({ timeout: 20_000 });
  await expect(page.getByTestId('fil-flux-read').first()).toBeAttached({ timeout: 20_000 });
  await expect(page.getByTestId('fil-axis')).toBeVisible();
  await expect(page.getByTestId('fil-axis').locator('.tick').first()).toBeVisible();
  await expect(page.getByTestId('fil-flux')).toContainText('msg/s');
  expect(problems).toEqual([]);
});

test('without view the arrival is the fil, and the flow and the readers are in the Description pane', async ({ page }) => {
  await page.goto(`/c/${CLUSTER}/t/orders`);
  await expect(page.getByTestId('topic-fil')).toBeVisible();
  await page.goto(`/c/${CLUSTER}/t/orders?tab=description`);
  await expect(page.getByTestId('topic-flow-block')).toBeVisible();
  await expect(page.getByTestId('topic-readers')).toBeVisible();
});

test('the cursor: the pointer shows the bubble and the line, a click pins them, Escape frees them, the arrows move the column', async ({ page }) => {
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-flux-read').first()).toBeAttached({ timeout: 20_000 });
  await expect(page.getByTestId('fil-bubble')).toHaveCount(0);

  const at = await plotPoint(page, 0.5);
  await page.mouse.move(at.x, at.y);
  await expect(page.getByTestId('fil-bubble')).toBeVisible();
  await expect(page.getByTestId('fil-cursor')).toBeVisible();

  // A click pins: the bubble stays when the pointer leaves the thread.
  await page.mouse.click(at.x, at.y);
  await page.mouse.move(2, 2);
  await expect(page.getByTestId('fil-bubble')).toBeVisible();
  await expect(page.getByTestId('fil-cursor')).toBeVisible();

  // Escape frees it.
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('fil-bubble')).toHaveCount(0);
  await expect(page.getByTestId('fil-cursor')).toHaveCount(0);

  // The arrows: the thread has the focus (the click gave it), the left arrow moves the column to the left.
  await page.mouse.move(at.x, at.y);
  await expect(page.getByTestId('fil-cursor')).toBeVisible();
  const before = (await page.getByTestId('fil-cursor').boundingBox())!.x;
  const whenBefore = await page.getByTestId('fil-bubble').locator('.when').textContent();
  await page.keyboard.press('ArrowLeft');
  await page.mouse.move(2, 2);
  await expect.poll(async () => (await page.getByTestId('fil-cursor').boundingBox())?.x ?? before).toBeLessThan(before);
  await expect(page.getByTestId('fil-bubble').locator('.when')).not.toHaveText(whenBefore ?? '');
});

test('the reader followed comes from the address, an unknown name gives the default choice', async ({ page }) => {
  const groups = await groupsOf(page, 'orders');
  expect(groups.length).toBeGreaterThanOrEqual(2);
  const followed = page.getByTestId('fil-now-reader');
  await page.goto(fil('orders'));
  await expect(followed).toBeVisible();
  const first = (await followed.locator('.who').textContent())!.trim();
  expect(groups).toContain(first);
  const other = groups.find((g) => g !== first)!;

  await page.goto(fil('orders', `&reader=${encodeURIComponent(other)}`));
  await expect(followed.locator('.who')).toHaveText(other);

  await page.goto(fil('orders', '&reader=no-such-group'));
  await expect(followed.locator('.who')).toHaveText(first);
});

test('a topic nobody reads says so and draws no read ribbon', async ({ page }) => {
  await page.goto(fil('audit-log'));
  await expect(page.getByTestId('fil-no-reader')).toBeVisible();
  await expect(page.getByTestId('fil-flux-read')).toHaveCount(0);
  await expect(page.getByTestId('fil-now-reader')).toHaveCount(0);
});

// Since the fallback of the thread (0.38, lot 2): without the series of the flow, the Flux lane says so and the lanes read elsewhere stay.
test('series that cannot be read: the Flux lane says so, the other lanes and the band of the top stay', async ({ page }) => {
  await page.route(flowRoute, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const k of ['produced_series', 'read_series', 'lag_series', 'series_from', 'series_step']) delete body[k];
    body.series_unavailable = true;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-unavailable')).toBeVisible();
  await expect(page.getByTestId('fil-flux-produced')).toHaveCount(0);
  await expect(page.getByTestId('fil-partitions')).toBeVisible();
  await expect(page.getByTestId('fil-reservoir')).toBeVisible();
  await expect(page.getByTestId('topic-indicators')).toBeVisible();
});

test('at 1280 px the page does not scroll sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-flux-read').first()).toBeAttached({ timeout: 20_000 });
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});

// The lanes of the readers and of the partitions (0.38, lot 2).
const timelineRoute = new RegExp(`/api/v1/clusters/${CLUSTER}/topics/orders/timeline(\\?.*)?$`);

/** The timeline of the topic as the server gives it, with `n` partitions whose throughput is a fixed formula of the partition and the column. */
async function withPartitions(page: Page, n: number) {
  await page.route(timelineRoute, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const cols = body.items?.[0]?.produced?.length ?? 24;
    body.items = Array.from({ length: n }, (_, p) => ({
      partition: p,
      produced: Array.from({ length: cols }, (_, c) => 10 + ((p * 7 + c * 3) % 50) * (1 + (p % 10))),
    }));
    await route.fulfill({ response: res, json: body });
  });
}

test('a click on a reader of the lane follows it: the address and the box of the moment name it', async ({ page }) => {
  const groups = await groupsOf(page, 'orders');
  expect(groups.length).toBe(2);
  await page.goto(fil('orders'));
  const followed = page.getByTestId('fil-now-reader');
  await expect(followed).toBeVisible();
  for (const g of groups) await expect(page.getByTestId(`fil-reader-${g}`)).toBeVisible();
  await expect(page.getByTestId('fil-readers-rows').locator('[data-testid^="fil-reader-"]')).toHaveCount(groups.length);
  const first = (await followed.locator('.who').textContent())!.trim();
  const other = groups.find((g) => g !== first)!;
  await page.getByTestId(`fil-reader-${other}`).click();
  await expect(page).toHaveURL(new RegExp(`reader=${encodeURIComponent(other)}`));
  await expect(followed.locator('.who')).toHaveText(other);
});

test('40 readers: 6 lines and a band for the others, a click on the band shows them all', async ({ page }) => {
  await page.route(flowRoute, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const base = body.groups[0];
    const groups: unknown[] = [];
    for (let i = 0; i < 40; i++) {
      const id = `g:reader-${String(i).padStart(2, '0')}`;
      const late = i === 7;
      groups.push({ ...base, id, name: `reader-${String(i).padStart(2, '0')}`, lag: late ? 5000 : 0, delay: late ? 600 : 0 });
      body.read_series[id] = body.read_series[base.id];
      body.lag_series[id] = { cells: (body.lag_series[base.id]?.cells ?? []).map((v: number | null) => (v === null ? null : late ? 5000 : 0)) };
    }
    body.groups = groups;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(fil('orders'));
  const rows = page.getByTestId('fil-readers-rows');
  await expect(rows).toBeVisible();
  const lines = rows.locator('[data-testid^="fil-reader-"]');
  await expect(lines).toHaveCount(6);
  const more = page.getByTestId('fil-readers-more');
  await expect(more).toBeVisible();
  await expect(more).toContainText('34');
  await more.click();
  await expect(lines).toHaveCount(40);
  await expect(more).toHaveCount(0);
});

test('one partition: the lane has its single line and no note of share', async ({ page }) => {
  await withPartitions(page, 1);
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-partitions')).toBeVisible();
  await expect(page.getByTestId('fil-partition-row')).toHaveCount(1);
  await expect(page.getByTestId('fil-partitions-note')).toHaveCount(0);
});

test('1200 partitions: the lane draws 10 bands of quantiles and stays within 96 px', async ({ page }) => {
  await withPartitions(page, 1200);
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-partitions')).toBeVisible();
  await expect(page.getByTestId('fil-partition-row')).toHaveCount(10);
  const plot = page.getByTestId('fil-partitions').locator('svg[role="img"]');
  await expect(plot).toBeVisible();
  const box = (await plot.boundingBox())!;
  expect(box.height).toBeLessThanOrEqual(96);
});

// The band of five tiles, the reservoir lane and the hold of the thread in the window (0.38, lot 2, step 8).
const curveRoute = new RegExp(`/api/v1/clusters/${CLUSTER}/curve\\?.*kind=topic_bytes`);

test('the band: every figure of the identity line and of the five tiles is drawn exactly once', async ({ page }) => {
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil')).toBeVisible();
  const ids = [
    'topic-indicators', 'topic-identity', 'topic-partitions-figure', 'topic-facts', 'topic-retention', 'topic-last-message',
    'topic-produced', 'topic-read', 'topic-lag', 'topic-copy-size', 'topic-kept',
    'topic-tile-load', 'topic-tile-flow', 'topic-tile-lag', 'topic-tile-size', 'topic-tile-balance',
  ];
  for (const id of ids) await expect(page.getByTestId(id), id).toHaveCount(1);
});

test('the shortcuts of the Résumé stand on the row of the line of identity', async ({ page }) => {
  await page.goto(fil('orders'));
  const shortcuts = page.getByTestId('topic-shortcuts');
  await expect(shortcuts).toBeVisible();
  await expect(page.getByTestId('topic-identity')).toBeVisible();
  const [s, i] = [(await shortcuts.boundingBox())!, (await page.getByTestId('topic-identity').boundingBox())!];
  expect(s.y).toBeLessThan(i.y + i.height);
  expect(i.y).toBeLessThan(s.y + s.height);
});

test('the reservoir lane is under the partitions and its plot is aligned on the one of the flux', async ({ page }) => {
  await page.goto(fil('orders'));
  const reservoir = page.getByTestId('fil-reservoir');
  await expect(reservoir).toBeVisible();
  await expect(page.getByTestId('fil-partitions')).toBeVisible();
  await expect(page.getByTestId('fil-flux')).toBeVisible();
  const [r, p] = [(await reservoir.boundingBox())!, (await page.getByTestId('fil-partitions').boundingBox())!];
  expect(r.y).toBeGreaterThan(p.y);
  const rs = reservoir.locator('svg').first();
  const fs = page.getByTestId('fil-flux').locator('svg').first();
  await expect(rs).toBeVisible();
  await expect(fs).toBeVisible();
  const [a, b] = [(await rs.boundingBox())!, (await fs.boundingBox())!];
  expect(Math.abs(a.x - b.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(a.width - b.width)).toBeLessThanOrEqual(1);
});

test('the reservoir that cannot be read says so with a retry, the other lanes stay, the retry brings it back', async ({ page }) => {
  let failing = true;
  await page.route(curveRoute, async (route) => {
    if (failing) await route.fulfill({ status: 500, json: { error: 'boom' } });
    else await route.continue();
  });
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-reservoir-error')).toBeVisible();
  await expect(page.getByTestId('fil-reservoir-retry')).toBeVisible();
  for (const id of ['fil-flux', 'fil-readers', 'fil-partitions']) await expect(page.getByTestId(id), id).toBeVisible();
  failing = false;
  await page.getByTestId('fil-reservoir-retry').click();
  await expect(page.getByTestId('fil-reservoir-error')).toHaveCount(0);
});

test('at 1500 x 850 the thread ends above the foot of the window', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 850 });
  await page.goto(fil('orders'));
  await expect(page.getByTestId('fil-reservoir')).toBeVisible();
  await expect(page.getByTestId('foot')).toBeVisible();
  const [f, foot] = [(await page.getByTestId('fil').boundingBox())!, (await page.getByTestId('foot').boundingBox())!];
  expect(f.y + f.height).toBeLessThanOrEqual(foot.y);
});

test('at 1280 px the five tiles stand on one row and the page does not scroll sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(fil('orders'));
  await expect(page.getByTestId('topic-tile-balance')).toBeVisible();
  const ys: number[] = [];
  for (const id of ['load', 'flow', 'lag', 'size', 'balance']) ys.push((await page.getByTestId(`topic-tile-${id}`).boundingBox())!.y);
  for (const y of ys) expect(Math.abs(y - ys[0])).toBeLessThanOrEqual(1);
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});
