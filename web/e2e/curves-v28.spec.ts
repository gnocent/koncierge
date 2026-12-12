import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The comparisons decided ahead of the click (history_from of the summary of the cluster) and the curves of a broker (v28, lot 1).

const REPLAY = 'kafka4-replay'; // 72 hours of history (serve.sh)
const KINDS = ['broker_disk_ratio', 'broker_replicas', 'broker_leaders'];

/** Where the list of the clusters says that the history of one starts. */
async function historyFrom(page: Page, id: string): Promise<number> {
  const r = await page.request.get('/api/v1/clusters');
  expect(r.ok()).toBe(true);
  return ((await r.json()).items as { id: string; history_from: number }[]).find((c) => c.id === id)?.history_from ?? -1;
}

test('the list of the clusters says where the history starts: a date for a cluster that was read', async ({ page }) => {
  test.setTimeout(300_000);
  // The replay of the cluster has put its first capture three days back.
  await expect.poll(() => historyFrom(page, REPLAY), { timeout: 200_000, intervals: [2000] }).toBeGreaterThan(0);
  const from = await historyFrom(page, REPLAY);
  expect(from).toBeLessThan(Date.now() - 24 * 3_600_000);
  expect(from).toBeGreaterThan(Date.now() - 15 * 24 * 3_600_000);
});

test('on a young cluster every comparison is out of the history before any click', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream?tab=curves&win=24h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve.getByTestId('curve-compare')).toBeVisible({ timeout: 30_000 });
  for (const c of ['1h', '1d', '1w']) {
    await expect(curve.getByTestId(`curve-compare-${c}`)).toBeDisabled();
    await expect(curve.getByTestId(`curve-compare-${c}`)).toContainText('hors historique');
  }
  await expect(curve.getByTestId('curve-compare-1w')).toHaveAttribute('aria-label', /Le cluster n’a pas d’historique aussi loin/);
  await expect(curve.getByTestId('curve-compare-note')).toHaveCount(0);
  // Nothing was read to learn it.
  await expect(curve.getByTestId('curve-cmp-line')).toHaveCount(0);
});

test('a shift read empty greys that shift only: Yesterday, then None, then Week before greys nothing it should not', async ({ page }) => {
  // The summary claims a history as old as it can be, so that only the readings tell: the demo has less than a day.
  await page.route('**/api/v1/clusters', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.items ?? []) c.history_from = 1;
    await route.fulfill({ response: r, json: body });
  });
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve.getByTestId('curve-compare')).toBeVisible({ timeout: 30_000 });
  for (const c of ['1h', '1d', '1w']) await expect(curve.getByTestId(`curve-compare-${c}`)).toBeEnabled();
  await curve.getByTestId('curve-compare-1d').click();
  // The day before is proved empty: this block says it, and it alone.
  await expect(curve.getByTestId('curve-compare-1d')).toContainText('passé absent', { timeout: 30_000 });
  await curve.getByTestId('curve-compare-none').click();
  await expect(page).not.toHaveURL(/cmp=/);
  await expect(curve.getByTestId('curve-compare-1w')).toBeEnabled();
  await expect(curve.getByTestId('curve-compare-1w')).not.toContainText('passé absent');
  await curve.getByTestId('curve-compare-1w').click();
  await expect(page).toHaveURL(/[?&]cmp=1w(&|$)/);
  await expect(curve.getByTestId('curve-compare-1w')).toHaveAttribute('aria-pressed', 'true');
});

test('with three days of history Yesterday, None, then Yesterday again stay open, and only the week is out of history', async ({ page }) => {
  test.setTimeout(300_000);
  // The replay is over when the last hour of the series has points.
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${REPLAY}/curve?kind=topic_end&key=prod.commandes&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points ?? []).length : 0;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  await page.goto(`/c/${REPLAY}/t/prod.commandes?tab=curves&win=24h`);
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve.getByTestId('curve-compare')).toBeVisible({ timeout: 30_000 });
  await expect(curve.getByTestId('curve-compare-1w')).toBeDisabled();
  await expect(curve.getByTestId('curve-compare-1w')).toContainText('hors historique');
  for (const c of ['1h', '1d']) await expect(curve.getByTestId(`curve-compare-${c}`)).toBeEnabled();
  await curve.getByTestId('curve-compare-1d').click();
  await expect(curve.getByTestId('curve-cmp-line').first()).toBeVisible({ timeout: 30_000 });
  await curve.getByTestId('curve-compare-none').click();
  await expect(curve.getByTestId('curve-cmp-line')).toHaveCount(0);
  for (const c of ['1h', '1d']) {
    await expect(curve.getByTestId(`curve-compare-${c}`)).toBeEnabled();
    await expect(curve.getByTestId(`curve-compare-${c}`)).not.toContainText(/passé absent|hors historique/);
  }
  await curve.getByTestId('curve-compare-1d').click();
  await expect(curve.getByTestId('curve-cmp-line').first()).toBeVisible({ timeout: 30_000 });
});

// The broker 5 of `saturation` has the line of its disk (the projection shows at "Now" only) and three days of history.
async function projected(page: Page) {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/saturation/saturation', { timeout: 5_000 });
        const items = r.ok() ? (((await r.json()).items ?? []) as { scope: string; name: string; status: string }[]) : [];
        return items.some((i) => i.scope === 'broker' && i.name === '5' && i.status === 'full_in');
      },
      { timeout: 15_000, intervals: [1000] },
    )
    .toBe(true);
}

const widths = (page: Page) => Promise.all(KINDS.map(async (k) => Math.round((await page.getByTestId(`curve-${k}`).boundingBox())!.width)));

test('the three curves of a broker have the same width at "Now" and in the past', async ({ page }) => {
  test.setTimeout(120_000);
  await projected(page);
  // A date of the past that the cluster has read: its first capture is the start of the server, and the history before it holds series only.
  await expect.poll(async () => Date.now() - (await historyFrom(page, 'saturation')), { timeout: 90_000, intervals: [1000] }).toBeGreaterThan(40_000);
  const past = (await historyFrom(page, 'saturation')) + 20_000;
  await page.goto('/c/saturation/b/5?tab=health&win=1h');
  await expect(page.getByTestId('broker-curves').getByTestId('saturation-line')).toBeVisible({ timeout: 30_000 });
  for (const k of KINDS) await expect(page.getByTestId(`curve-${k}`)).toBeVisible();
  const now = await widths(page);
  expect(new Set(now).size).toBe(1);
  // The projection leaves the grid: it stands above the curves, it is not one of their cells.
  const [sat, grid] = await Promise.all([page.getByTestId('saturation').boundingBox(), page.getByTestId('broker-curves-grid').boundingBox()]);
  expect(sat!.y + sat!.height).toBeLessThanOrEqual(grid!.y + 1);

  await page.goto(`/c/saturation/b/5?tab=health&win=1h&at=${past}`);
  await expect(page.getByTestId('saturation')).toHaveCount(0);
  for (const k of KINDS) await expect(page.getByTestId(`curve-${k}`)).toBeVisible({ timeout: 30_000 });
  expect(await widths(page)).toEqual(now);
});

/** Every comparison bar under `scope` has its six blocks (None, an hour, a day, a week, hidden, band) at one top: none dropped to a second line. */
async function oneLine(page: Page, scope: Locator, what: string) {
  const bars = scope.getByTestId('curve-cmpbar');
  await expect(bars.first()).toBeVisible({ timeout: 30_000 });
  const n = await bars.count();
  expect(n, `${what}: bars`).toBeGreaterThan(0);
  for (let i = 0; i < n; i++) {
    const bar = bars.nth(i);
    await expect(bar).toBeVisible({ timeout: 30_000 });
    const tops = await bar.getByRole('button').evaluateAll((bs) => bs.map((e) => Math.round(e.getBoundingClientRect().top)));
    // Six blocks; ten on a latency curve, which adds its band and its mean (v32): the bar says which it is.
    const latency = (await bar.getByTestId('lat-spread').count()) > 0;
    expect(tops.length, `${what} #${i}: ${tops.length} blocks`).toBe(latency ? 10 : 6);
    expect(new Set(tops).size, `${what} #${i}: ${tops}`).toBe(1);
  }
}

test('the comparison blocks and the usual stand on one line past 900 px of window, on each curve of a broker', async ({ page }) => {
  await projected(page);
  for (const width of [950, 1280, 1500, 1920]) {
    await page.setViewportSize({ width, height: 950 });
    await page.goto('/c/saturation/b/5?tab=health&win=1h');
    await expect(page.getByTestId('broker-curves').getByTestId('saturation-line')).toBeVisible({ timeout: 30_000 });
    for (const k of KINDS) await oneLine(page, page.getByTestId(`curve-${k}`), `${k} at ${width} px`);
  }
});

test('the comparison blocks stand on one line on the curves of the agents of a broker, and on a page of topic and of group at 950 px', async ({ page }) => {
  for (const width of [950, 1280, 1920]) {
    await page.setViewportSize({ width, height: 950 });
    await page.goto('/c/agents/b/1?tab=health&win=1h&view=sat');
    await oneLine(page, page.getByTestId('agent-curves'), `agent curves at ${width} px`);
  }
  await page.setViewportSize({ width: 950, height: 950 });
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  await expect(page.getByTestId('curve-topic_end')).toBeVisible({ timeout: 30_000 });
  await oneLine(page, page.getByTestId('topic-curves'), 'curves of a topic at 950 px');
  // The history of a group has the same grid.
  await page.goto('/c/banc/g/billing?view=history');
  await expect(page.getByTestId('group-curves')).toBeVisible({ timeout: 30_000 });
  await oneLine(page, page.getByTestId('group-curves'), 'curves of a group at 950 px');
});
