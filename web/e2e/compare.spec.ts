import { test, expect } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { listLevel } from './frame-helpers';
import { eventsList } from './exploitation-helpers';
import { tableView } from './physique-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('comparing around a lost machine shows what went with it', async ({ page }) => {
  const s = await scenario(page);
  const lostFrom = s.lost - 40_000;
  await page.goto(`/c/demo/compare?from=${lostFrom}&to=${s.lost + 5_000}`);

  await expect(page.getByTestId('compare-left')).toHaveText('4');
  const losses = page.getByTestId('compare-losses');
  await expect(losses).toBeVisible();
  await expect(losses.locator('summary')).toHaveCount(4);

  // The figures say what the API says, and a loss what its broker held.
  const diff = await (await page.request.get(`/api/v1/clusters/demo/diff?from=${lostFrom}&to=${s.lost + 5_000}`)).json();
  await expect(page.getByTestId('compare-leaders')).toHaveText(new Intl.NumberFormat('fr-FR').format(diff.leaders));
  const first = diff.losses[0];
  const line = page.getByTestId(`compare-loss-${first.id}`);
  await expect(line).toContainText(`${first.replicas} réplicas`);
  await expect(line).toContainText(`${first.leaders} leaders`);

  await line.click();
  await expect(losses.getByRole('link').filter({ hasText: /\/\d+.*ISR/ }).first()).toBeVisible();
});

test('a line of the journal compares before and after', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/events?at=${after(s)}&win=1h`);
  await eventsList(page);
  const line = page.locator('[data-testid="events-line"][data-type="broker_left"]');
  await line.click();
  await page.getByTestId('events-diff').getByRole('link').click();
  await expect(page).toHaveURL(/\/c\/demo\/compare\?/);
  await expect(page.getByTestId('compare-left')).toHaveText('4');
  await expect(listLevel(page, 'Événements')).toBeVisible();
});

test('the replicas of a reassignment are followed from broker to broker', async ({ page }) => {
  const s = await scenario(page);
  const r = await page.request.get(`/api/v1/clusters/demo/events?from=${s.lost - 600_000}&to=${Date.now()}&types=reassignment_started&limit=10`);
  const started = (await r.json()).items as { ts_lo: number; ts_hi: number; subject: string }[];
  expect(started.length).toBeGreaterThan(0);
  const done = Date.now();
  await page.goto(`/c/demo/compare?from=${started[0].ts_lo}&to=${done}`);
  // 0.59: the moves are on the drawing of the brokers, no longer a view of their own. A replica that no broker gives (a factor raised)
  // has no arc: the foot of the drawing counts it (expectation changed by an intended evolution).
  const diff = await (await page.request.get(`/api/v1/clusters/demo/diff?from=${started[0].ts_lo}&to=${done}`)).json();
  const moved = (diff.moves ?? []) as { from: number; to: number; count: number }[];
  const added = moved.filter((m) => m.from < 0).reduce((n, m) => n + m.count, 0);
  expect(moved.length).toBeGreaterThan(0);
  if (added) await expect(page.getByTestId('compare-added')).toContainText(`${added} réplicas ajoutés`);
  if (moved.some((m) => m.from >= 0 && m.to >= 0)) await expect(page.getByTestId('compare-moves')).toBeVisible();
  await tableView(page, 'compare');
  await expect(page.getByTestId('compare-partitions')).toContainText(/legacy-events p\d+/);
});

test('nothing changed says so, and two dates the wrong way round too', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/compare?from=${s.healed + 500}&to=${s.healed + 1_000}`);
  await expect(page.getByTestId('compare-empty')).toBeVisible();
  await page.goto(`/c/demo/compare?from=${s.healed}&to=${s.lost}`);
  await expect(page.getByTestId('compare-order')).toBeVisible();
});

test('the dates of a comparison can be changed, and replayed on the map', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}`);
  await expect(page.getByTestId('compare-left')).toHaveText('4');
  const brokers = page.locator('[data-testid^="compare-broker-"]');
  const gone = page.locator('[data-testid^="compare-broker-"][aria-label*="parti"]');
  await expect(gone).toHaveCount(4);
  // To the minute: a value of the field is its normal form, and the seconds of a round minute are
  // not in it ("…T20:40:00" is refused by fill() as malformed, one second in sixty). The date is the
  // minute that holds the one wanted: still past the end of the incident.
  await page.getByTestId('compare-dates-open').first().click();
  await page.getByTestId('compare-to').fill(new Date(s.healed + 60_000 - new Date().getTimezoneOffset() * 60_000).toISOString().slice(0, 16));
  await page.getByTestId('compare-to').blur();
  await expect(page).toHaveURL(new RegExp(`to=${Math.floor((s.healed + 60_000) / 60_000) * 60_000}`));
  // A figure that is nothing is not written: the four brokers are all there again, and none is said gone.
  await expect(page.getByTestId('compare-left')).toHaveCount(0);
  await expect(brokers).toHaveCount(12);
  await expect(gone).toHaveCount(0);

  await page.getByTestId('compare-play').click();
  await expect(page).toHaveURL(/\/c\/demo(\?|$)/);
  await expect.poll(() => new URL(page.url()).searchParams.get('at')).not.toBeNull();
  expect(new URL(page.url()).searchParams.get('play_from')).toBeNull();
  const first = Number(new URL(page.url()).searchParams.get('at'));
  await expect.poll(() => Number(new URL(page.url()).searchParams.get('at')), { timeout: 10_000 }).toBeGreaterThan(first);
});

test('a replay of hours keeps its dates', async ({ page }) => {
  // A long period goes beyond the slices the API takes: the replay still plays.
  const s = await scenario(page);
  const asked = page.waitForResponse((r) => r.url().includes('/timeline') && r.url().includes('buckets=2000'));
  await page.goto(`/c/demo?play_from=${after(s) - 8 * 3_600_000}&play_to=${after(s)}`);
  expect((await asked).status()).toBe(200);
  await expect.poll(() => new URL(page.url()).searchParams.get('at')).not.toBeNull();
});
