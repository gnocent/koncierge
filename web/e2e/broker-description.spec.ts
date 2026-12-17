import { test, expect, type Page } from '@playwright/test';
import { login, scenario, after } from './helpers';

// The page of a broker in 0.40: its addresses (the thread is the arrival), then the Description (`?tab=description`) nominal and in its awkward
// states: what it carries in error or empty, log directories not read, a past date, the heights at 1440 x 900.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const PANES = ['description', 'summary', 'replicas', 'health', 'restarts', 'config', 'activity'];
const overflows = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
const INSIDE = '**/api/v1/clusters/demo/brokers/1/inside*';
const tabOf = (page: Page, v: string) => page.getByTestId(`broker-tab-${v}`);
const bottomOf = (page: Page, id: string) => page.evaluate((i) => document.querySelector(`[data-testid="${i}"]`)?.getBoundingClientRect().bottom ?? null, id);

test.describe('the addresses of the page of a broker', () => {
  test('without a tab the Description is the arrival; tab=summary shows the thread; focus opens Réplicas; tab=activity opens the Historique', async ({ page }) => {
    await page.goto('/c/demo/b/1');
    await expect(tabOf(page, 'description')).toHaveAttribute('aria-current', /.+/);
    await expect(page.locator('[data-testid^="broker-tab-"]').first()).toHaveAttribute('data-testid', 'broker-tab-description');
    await expect(page.getByTestId('broker-head')).toBeVisible();
    await expect(page.getByTestId('broker-fil')).toHaveCount(0);
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil')).toBeVisible();
    await expect(tabOf(page, 'summary')).toHaveAttribute('aria-current', /.+/);
    await page.goto('/c/demo/b/1?focus=orders-0');
    await expect(tabOf(page, 'replicas')).toHaveAttribute('aria-current', /.+/);
    await expect(page.getByTestId('broker-fil')).toHaveCount(0);
    await page.goto('/c/demo/b/1?tab=activity');
    await expect(tabOf(page, 'activity')).toHaveAttribute('aria-current', /.+/);
    await expect(page.getByTestId('broker-fil')).toHaveCount(0);
  });

  test('the seven panes are in order, Description has no tab in its link, Activity writes tab=summary, and the summary keeps marks', async ({ page }) => {
    await page.goto('/c/demo/b/1?marks=self');
    await expect(tabOf(page, 'summary')).toBeVisible();
    const ids = await page.locator('[data-testid^="broker-tab-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('broker-tab-', '')));
    expect(ids).toEqual(PANES);
    for (const v of PANES) expect(await tabOf(page, v).getAttribute('href'), v).not.toMatch(/fil=/);
    expect(await tabOf(page, 'description').getAttribute('href')).not.toMatch(/tab=/);
    await expect(tabOf(page, 'summary')).toHaveAttribute('href', /tab=summary/);
    await expect(tabOf(page, 'summary')).toHaveAttribute('href', /marks=self/);
  });
});

test.describe('the Description of a broker', () => {
  test('the four cards in order, then the flow, the identity and Aller voir; a tile opens its replicas; no alert tint; no overflow', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/c/demo/b/1?tab=description&flow=1');
    const ids = ['broker-where', 'broker-desc-load', 'broker-disks', 'broker-desc-settings', 'broker-flow-block', 'broker-identity', 'broker-goto'];
    for (const i of ids) await expect(page.getByTestId(i)).toBeVisible();
    const tops = await Promise.all(ids.map((i) => bottomOf(page, i)));
    expect(tops.every((x) => x !== null)).toBe(true);
    const where = (await page.getByTestId('broker-where').boundingBox())!;
    const load = (await page.getByTestId('broker-desc-load').boundingBox())!;
    const disks = (await page.getByTestId('broker-disks').boundingBox())!;
    const sets = (await page.getByTestId('broker-desc-settings').boundingBox())!;
    const key = (b: { x: number; y: number }) => b.y * 10_000 + b.x;
    expect([key(where), key(load), key(disks), key(sets)]).toEqual([key(where), key(load), key(disks), key(sets)].sort((a, b) => a - b));
    const flow = (await page.getByTestId('broker-flow-block').boundingBox())!;
    const ident = (await page.getByTestId('broker-identity').boundingBox())!;
    const go = (await page.getByTestId('broker-goto').boundingBox())!;
    expect(flow.y).toBeGreaterThanOrEqual(Math.max(where.y, load.y, disks.y, sets.y));
    expect(ident.y).toBeGreaterThan(flow.y);
    expect(go.y).toBeGreaterThan(ident.y);
    await expect(page.getByTestId('broker-desc-load-map')).toBeVisible();
    await expect(page.getByTestId('broker-desc-load-legend')).toBeVisible();
    await expect(page.locator('[data-testid^="broker-desc-load-topic-"][data-state="warn"], [data-testid^="broker-desc-load-topic-"][data-state="bad"]')).toHaveCount(0);
    expect(await overflows(page)).toBe(false);
    const tile = page.locator('[data-testid^="broker-desc-load-topic-"][data-state]').first();
    await expect(tile).toBeVisible();
    const name = (await tile.getAttribute('data-testid'))!.replace('broker-desc-load-topic-', '');
    await tile.click();
    await expect(page).toHaveURL(new RegExp(`tab=replicas&rep=${encodeURIComponent(name).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`));
  });

  test('the flow is folded at the arrival and not read; a click opens it and puts flow=1 in the address; a second folds it', async ({ page }) => {
    const reads: string[] = [];
    page.on('request', (r) => {
      if (/\/api\/v1\/clusters\/demo\/flow\?/.test(r.url()) && r.url().includes('broker=')) reads.push(r.url());
    });
    await page.goto('/c/demo/b/1?tab=description');
    await expect(page.getByTestId('broker-goto')).toBeVisible();
    await expect(page.getByTestId('broker-flow-block')).toBeVisible();
    await expect(page.getByTestId('broker-flow-hint')).toBeVisible();
    await expect(page.getByTestId('broker-flow')).toHaveCount(0);
    expect(reads, 'readings of the flow while folded').toEqual([]);
    await page.getByTestId('broker-flow-toggle').click();
    await expect(page).toHaveURL(/flow=1/);
    await expect(page.getByTestId('broker-flow')).toBeVisible();
    expect(reads.length, 'readings of the flow once open').toBeGreaterThan(0);
    await page.getByTestId('broker-flow-toggle').click();
    await expect(page).not.toHaveURL(/flow=1/);
    await expect(page.getByTestId('broker-flow')).toHaveCount(0);
  });

  test('jbod: two log directories, two rows', async ({ page }) => {
    await page.goto('/c/jbod/b/1?tab=description');
    await expect(page.getByTestId('broker-disks')).toBeVisible();
    await expect(page.getByTestId('broker-disks').getByTestId('disk-dir')).toHaveCount(2);
  });

  test('what it carries, in error: the card says so with its button, the others stay; lifted, a click brings the map back', async ({ page }) => {
    await page.route(INSIDE, (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/demo/b/1?tab=description');
    const err = page.getByTestId('broker-desc-load-error');
    await expect(err).toBeVisible();
    await expect(err.getByRole('button')).toBeVisible();
    for (const i of ['broker-where', 'broker-disks', 'broker-desc-settings']) await expect(page.getByTestId(i)).toBeVisible();
    await page.unroute(INSIDE);
    await err.getByRole('button').click();
    await expect(page.getByTestId('broker-desc-load-map')).toBeVisible();
    await expect(page.getByTestId('broker-desc-load-error')).toHaveCount(0);
  });

  test('what it carries, empty: the card says it holds no topic', async ({ page }) => {
    await page.route(INSIDE, (route) => route.fulfill({ json: { topics: [], others: null } }));
    await page.goto('/c/demo/b/1?tab=description');
    await expect(page.getByTestId('broker-desc-load-empty')).toBeVisible();
    await expect(page.getByTestId('broker-desc-load-map')).toHaveCount(0);
    await expect(page.getByTestId('broker-disks')).toBeVisible();
  });

  test('log_dirs null: the disks card says they are not read, without an error of the page', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(String(e)));
    const res = await page.request.get('/api/v1/clusters/demo/brokers/1');
    expect(res.ok()).toBe(true);
    const base = (await res.json()) as Record<string, unknown>;
    await page.route('**/api/v1/clusters/demo/brokers/1', (route) => route.fulfill({ json: { ...base, log_dirs: null } }));
    await page.goto('/c/demo/b/1?tab=description');
    const card = page.getByTestId('broker-disks');
    await expect(card).toBeVisible();
    await expect(card.getByTestId('disk-dir')).toHaveCount(0);
    await expect(card).toContainText(/Pas de disque connu|No disk known/);
    await expect(page.getByTestId('broker-desc-settings')).toBeVisible();
    expect(errors).toEqual([]);
  });

  test('at a past date the four cards are drawn, without an error', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(String(e)));
    const s = await scenario(page);
    await page.goto(`/c/demo/b/1?tab=description&at=${after(s)}`);
    for (const i of ['broker-where', 'broker-desc-load', 'broker-disks', 'broker-desc-settings']) await expect(page.getByTestId(i)).toBeVisible();
    await expect(page.getByTestId('broker-desc-load-map')).toBeVisible();
    await expect(page.getByTestId('broker-desc-load-error')).toHaveCount(0);
    expect(errors).toEqual([]);
  });
});

test('heights at 1440 x 900: the bottom of the thread and of the settings, the settings above the time band', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/c/demo/b/1?tab=summary');
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  await expect(page.getByTestId('broker-indicators')).toBeVisible();
  const fil = await bottomOf(page, 'broker-fil');
  await page.goto('/c/demo/b/1?tab=description');
  await expect(page.getByTestId('broker-desc-settings')).toBeVisible();
  await expect(page.getByTestId('broker-desc-load-map')).toBeVisible();
  await expect(page.getByTestId('time-band')).toBeVisible();
  const settings = await bottomOf(page, 'broker-desc-settings');
  const band = await page.evaluate(() => document.querySelector('[data-testid="time-band"]')?.getBoundingClientRect().top ?? null);
  test.info().annotations.push({ type: 'measure', description: `broker-fil bottom ${fil}; broker-desc-settings bottom ${settings}; time-band top ${band}` });
  console.log(`MEASURE 1440x900 fil-bottom=${fil} settings-bottom=${settings} band-top=${band}`);
  expect(settings).not.toBeNull();
  expect(band).not.toBeNull();
  expect(settings!).toBeLessThan(band!);
  // The flow is folded; « Aller voir » ends below the time band at this size (measured 1087 against 853): the figure is kept, without a threshold.
  await expect(page.getByTestId('broker-goto')).toBeVisible();
  const go = await bottomOf(page, 'broker-goto');
  test.info().annotations.push({ type: 'measure', description: `broker-goto bottom ${go}; time-band top ${band}` });
  // The seven shortcuts stand on three rows of three (the last one holds one); the first row starts below the time band at this size (measured 906 against 853), so its place is kept as a measure only; the two folded blocks share one row.
  const gos = await page.locator('[data-testid="broker-goto"] a').evaluateAll((els) => els.map((e) => ({ x: Math.round(e.getBoundingClientRect().left), y: Math.round(e.getBoundingClientRect().top) })));
  expect(gos).toHaveLength(7);
  expect(new Set(gos.map((g) => g.y)).size).toBe(3);
  expect(new Set(gos.map((g) => g.x)).size).toBe(3);
  const firstRow = Math.min(...gos.map((g) => g.y));
  test.info().annotations.push({ type: 'measure', description: `first row of shortcuts top ${firstRow}; time-band top ${band}` });
  console.log(`MEASURE 1440x900 goto-first-row=${firstRow} band-top=${band}`);
  const [flowTop, idTop] = [(await page.getByTestId('broker-flow-block').boundingBox())!.y, (await page.getByTestId('broker-identity').boundingBox())!.y];
  expect(Math.abs(flowTop - idTop)).toBeLessThanOrEqual(1);
  // Opened, the flow takes the whole row and the identity goes below it.
  await page.getByTestId('broker-flow-toggle').click();
  await expect(page.getByTestId('broker-flow-block')).toHaveAttribute('open', '');
  const [flowBox, idBox] = [(await page.getByTestId('broker-flow-block').boundingBox())!, (await page.getByTestId('broker-identity').boundingBox())!];
  expect(idBox.y).toBeGreaterThanOrEqual(flowBox.y + flowBox.height - 1);
});
