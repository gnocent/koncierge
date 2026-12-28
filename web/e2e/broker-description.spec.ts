import { test, expect, type Page } from '@playwright/test';
import { login, scenario, after } from './helpers';

// The page of a broker in 0.40: its addresses (the thread is the arrival), then the Description (`?tab=description`) nominal and in its awkward
// states: what it carries in error or empty, log directories not read, a past date, the heights at 1440 x 900.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const PANES = ['description', 'summary', 'replicas', 'health', 'restarts', 'config', 'activity'];
const overflows = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
const FLOW = /\/api\/v1\/clusters\/demo\/brokers\/1\/flow(\?.*)?$/;
const tabOf = (page: Page, v: string) => page.getByTestId(`broker-tab-${v}`);
const bottomOf = (page: Page, id: string) => page.evaluate((i) => document.querySelector(`[data-testid="${i}"]`)?.getBoundingClientRect().bottom ?? null, id);

test.describe('the addresses of the page of a broker', () => {
  test('without a tab the Description is the arrival; tab=summary shows the thread; focus opens Réplicas; tab=activity opens the Historique', async ({ page }) => {
    await page.goto('/c/demo/b/1');
    await expect(tabOf(page, 'description')).toHaveAttribute('aria-current', /.+/);
    await expect(page.locator('[data-testid^="broker-tab-"]').first()).toHaveAttribute('data-testid', 'broker-tab-description');
    await expect(page.getByTestId('broker-description')).toBeVisible();
    await expect(page.getByTestId('through')).toHaveCount(0);
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('through')).toBeVisible();
    await expect(tabOf(page, 'summary')).toHaveAttribute('aria-current', /.+/);
    await page.goto('/c/demo/b/1?focus=orders-0');
    await expect(tabOf(page, 'replicas')).toHaveAttribute('aria-current', /.+/);
    await expect(page.getByTestId('through')).toHaveCount(0);
    await page.goto('/c/demo/b/1?tab=activity');
    await expect(tabOf(page, 'activity')).toHaveAttribute('aria-current', /.+/);
    await expect(page.getByTestId('through')).toHaveCount(0);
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
  test('the drawing: what it carries, itself, its disks, the column; a topic chosen leads to its replicas; no overflow', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/c/demo/b/1?tab=description');
    for (const i of ['broker-description-top', 'broker-description-body', 'broker-identity', 'broker-disks', 'broker-description-side', 'broker-to-topology']) await expect(page.getByTestId(i)).toBeVisible();
    const row = page.getByTestId('broker-description-first');
    await expect(row).toBeVisible();
    expect(await overflows(page)).toBe(false);
    await row.click();
    await expect(page).toHaveURL(/lu=topic/);
    const name = new URL(page.url()).searchParams.get('lu')!.replace(/^topic:/, '');
    await page.getByTestId('broker-description-side').locator(`a[href*="tab=replicas"][href*="lu="]`).click();
    await expect(page).toHaveURL(/tab=replicas/);
    expect(new URL(page.url()).searchParams.get('lu')).toBe(`topic:${name}`);
  });

  test('jbod: two log directories, two rows', async ({ page }) => {
    await page.goto('/c/jbod/b/1?tab=description');
    await expect(page.getByTestId('broker-disks')).toBeVisible();
    await expect(page.getByTestId('broker-disks').getByTestId('disk-dir')).toHaveCount(2);
  });

  test('what it carries, in error: the card says so with its button; lifted, a click brings the drawing back', async ({ page }) => {
    await page.route(FLOW, (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/demo/b/1?tab=description');
    const err = page.getByTestId('broker-description-failed');
    await expect(err).toBeVisible();
    await expect(page.getByTestId('broker-tab-description')).toBeVisible();
    await page.unroute(FLOW);
    await page.getByTestId('broker-description-retry').click();
    await expect(page.getByTestId('broker-description-body')).toBeVisible();
    await expect(err).toHaveCount(0);
  });

  test('what it carries, empty: the drawing says it, the disks stay', async ({ page }) => {
    const res = await page.request.get('/api/v1/clusters/demo/brokers/1/flow');
    expect(res.ok()).toBe(true);
    const base = (await res.json()) as Record<string, unknown>;
    await page.route(FLOW, (route) => route.fulfill({ json: { ...base, rows: [], others: undefined, groups: [] } }));
    await page.goto('/c/demo/b/1?tab=description');
    await expect(page.getByTestId('broker-description-none')).toBeVisible();
    await expect(page.getByTestId('broker-description-first')).toHaveCount(0);
    await expect(page.getByTestId('broker-disks')).toBeVisible();
  });

  test('no log directory read: the disks say so, without an error of the page', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(String(e)));
    const res = await page.request.get('/api/v1/clusters/demo/brokers/1/flow');
    const base = (await res.json()) as Record<string, unknown>;
    await page.route(FLOW, (route) => route.fulfill({ json: { ...base, disks: [] } }));
    await page.goto('/c/demo/b/1?tab=description');
    const disks = page.getByTestId('broker-disks');
    await expect(disks).toBeVisible();
    await expect(disks.getByTestId('disk-dir')).toHaveCount(0);
    await expect(disks).toContainText(/pas lu|not read/);
    expect(errors).toEqual([]);
  });

  test('at a past date the drawing is there, without an error', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(String(e)));
    const s = await scenario(page);
    await page.goto(`/c/demo/b/1?tab=description&at=${after(s)}`);
    for (const i of ['broker-description-top', 'broker-description-body', 'broker-disks', 'broker-description-first']) await expect(page.getByTestId(i)).toBeVisible();
    await expect(page.getByTestId('broker-description-failed')).toHaveCount(0);
    expect(errors).toEqual([]);
  });
});

test('at 1440 x 900 the drawing of the Description holds above the time band', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/c/demo/b/1?tab=description');
  await expect(page.getByTestId('broker-disks')).toBeVisible();
  await expect(page.getByTestId('time-band')).toBeVisible();
  const card = (await page.getByTestId('broker-description-card').boundingBox())!;
  const band = (await page.getByTestId('time-band').boundingBox())!;
  expect(card.y + card.height).toBeLessThanOrEqual(band.y + 1);
});
