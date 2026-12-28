import { test, expect, type Page } from '@playwright/test';
import { login, shownTime } from './helpers';
import { problems } from './physique-helpers';

// A broker that the collection set aside is told stale in the views of the dates of its silence, as it was in
// the live view then (v12, step 5). The cluster `meta` (web/e2e/seed/meta.go) has broker 3 set aside by the
// captures 6 and 7, 30 s apart from the first: silent from 03:00 of the script, its values from 02:30, and it
// answers again at 04:00. Nothing is stale in the live view of `meta`: only the history says it.

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The times as the screen writes them: with the day when it is not today (the suite may run just after midnight).
const hm = (ms: number) => shownTime(ms);
const hms = (ms: number) => shownTime(ms, true);

/** The date of the first capture of the script: the exact event of seed/meta.go that stands 4:55.207 after it. */
async function firstCapture(page: Page): Promise<number> {
  const now = Date.now();
  const r = await page.request.get(`/api/v1/clusters/meta/events?from=${now - 3_600_000}&to=${now}&types=topic_created&limit=500`);
  expect(r.ok()).toBe(true);
  const created = ((await r.json()).items as { ts_hi: number; subject: string }[]).find((e) => e.subject === 'payments.orders.retry');
  expect(created, 'payments.orders.retry created').toBeTruthy();
  return (created as { ts_hi: number }).ts_hi - (4 * 60_000 + 55_000 + 207);
}

const STEP = 30_000;

interface Broker {
  id: number;
  stale_since?: number;
  values_at?: number;
}

test('the API tells the broker stale at the dates of its silence, and fresh before and after', async ({ page }) => {
  const t0 = await firstCapture(page);
  const brokers = async (at: number) => {
    const r = await page.request.get(`/api/v1/clusters/meta/brokers?at=${at}`);
    expect(r.ok()).toBe(true);
    return ((await r.json()).brokers as Broker[]).find((b) => b.id === 3) as Broker;
  };
  expect((await brokers(t0 + 5 * STEP + 10_000)).stale_since).toBeUndefined();
  for (const at of [t0 + 6 * STEP, t0 + 6 * STEP + 20_000, t0 + 7 * STEP + 29_000]) {
    expect(await brokers(at)).toMatchObject({ stale_since: t0 + 6 * STEP, values_at: t0 + 5 * STEP });
  }
  expect((await brokers(t0 + 8 * STEP)).stale_since).toBeUndefined();
  expect((await brokers(t0 + 20 * STEP)).stale_since).toBeUndefined();
  // Nothing is stale now.
  const now = await (await page.request.get('/api/v1/clusters/meta/brokers')).json();
  expect((now.brokers as Broker[]).filter((b) => b.stale_since)).toEqual([]);
});

test('the map of a date during the silence hatches the tile and says since when; after it, no mark', async ({ page }) => {
  const t0 = await firstCapture(page);
  const since = t0 + 6 * STEP;
  await page.goto(`/c/meta?at=${t0 + 6 * STEP + 20_000}`);
  const tile = page.getByTestId('board-broker-3');
  await expect(tile).toHaveAttribute('data-stale', 'true');
  await expect(tile).toContainText(`lu à ${hm(t0 + 5 * STEP)}`);
  // Whatever its size, a silent broker has its own frame, and says why in its bubble.
  await expect(tile.locator('rect.frame')).toHaveClass(/\bstale\b/);
  await tile.hover();
  await expect(page.getByTestId('readout')).toContainText(`muet : ne répond plus, valeurs lues à ${hm(t0 + 5 * STEP)}`);
  await problems(page, 'broker_mute');
  const issue = page.getByTestId('issue-broker_mute');
  await expect(issue).toHaveCount(1);
  await expect(issue).toContainText('Broker 3 muet');
  await issue.click();
  await expect(page.getByTestId('issues-panel')).toContainText(`il ne répond plus depuis ${hms(since)}, ses valeurs datent de ${hms(t0 + 5 * STEP)}`);

  await page.goto(`/c/meta?at=${t0 + 8 * STEP + 10_000}`);
  await expect(tile).toHaveAttribute('data-stale', 'false');
  await expect(tile).not.toContainText('lu à');
  await expect(tile.locator('rect.frame')).not.toHaveClass(/\bstale\b/);
  await expect(page.getByTestId('issue-broker_mute')).toHaveCount(0);
});

test('the page of the broker of a date during the silence has its badge and its banner, without an age counted to today', async ({ page }) => {
  const t0 = await firstCapture(page);
  const since = t0 + 6 * STEP;
  await page.goto(`/c/meta/b/3?at=${t0 + 7 * STEP + 5_000}`);
  await expect(page.getByRole('heading', { name: 'Broker 3' })).toBeVisible();
  await expect(page.getByTestId('broker-stale')).toHaveText(`périmé depuis ${hm(since)}`);
  const banner = page.getByTestId('broker-mute-banner');
  await expect(banner).toContainText(`écarté de la collecte depuis ${hms(since)}, valeurs du ${hms(t0 + 5 * STEP)}`);
  // Counted to the date of the view (a minute at most), not to now.
  await expect(banner).not.toContainText('(depuis');

  await page.goto(`/c/meta/b/3?at=${t0 + 9 * STEP}`);
  await expect(page.getByRole('heading', { name: 'Broker 3' })).toBeVisible();
  await expect(page.getByTestId('broker-stale')).toHaveCount(0);
  await expect(page.getByTestId('broker-mute-banner')).toHaveCount(0);
});
