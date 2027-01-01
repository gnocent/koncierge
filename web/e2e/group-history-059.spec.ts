import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The History tab of the page of a consumer group (0.59): what disturbed it, on one axis of time. Clusters of the e2e server only.
const url = (cluster: string, group: string, query = '') => `/c/${cluster}/g/${group}?view=activity${query}`;
const card = (page: Page) => page.getByTestId('group-history');
const verdict = (page: Page) => page.getByTestId('group-history-top-verdict');
const detail = (page: Page) => page.getByTestId('group-history-detail');
/** The rebalances of the drawing. */
const moves = (page: Page) => card(page).getByRole('group', { name: 'Rééquilibrages' }).getByRole('button');
const atOf = async (page: Page, cluster: string) => (await (await page.request.get(`/api/v1/clusters/${cluster}/summary`)).json()).at as number;
/** A past date at which the group had been read: how far back the replay goes depends on when the server started. */
async function pastOf(page: Page, cluster: string, group: string) {
  const now = await atOf(page, cluster);
  for (const back of [600_000, 300_000, 120_000, 60_000]) {
    if ((await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}?at=${now - back}`)).ok()) return now - back;
  }
  throw new Error(`${group} was not read a minute ago`);
}

function problemsOf(page: Page): string[] {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  return problems;
}

/** The replay has made at least `n` rebalances of the group. */
async function rebalanced(page: Page, cluster: string, group: string, n: number) {
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}`)).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
    .toBeGreaterThanOrEqual(n);
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a group that keeps rebalancing: the answer says who leaves, the last cycle is on the right, another is chosen by pointer and keyboard', async ({ page }) => {
  test.setTimeout(150_000);
  const problems = problemsOf(page);
  await rebalanced(page, 'storm', 'stock-reservations', 5);
  await page.goto(url('storm', 'stock-reservations'));
  await expect(verdict(page)).toContainText(/\d+ rééquilibrages en \d+ (min|h)/, { timeout: 30_000 });
  await expect(verdict(page)).toContainText(/part et revient/);
  await expect(page.getByTestId('group-history-stopped')).toContainText(/à l’arrêt, au moins \d+ %/);
  await expect(page.getByTestId('group-rebalance-body')).toContainText('Cause');
  await expect(moves(page).first()).toBeVisible();

  await moves(page).first().click();
  await expect(page).toHaveURL(/[?&]rb=\d+/);
  const first = new URL(page.url()).searchParams.get('rb');
  await expect(moves(page).first()).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-rebalance-body')).toContainText('Cause');
  // A second click changes nothing; Escape lets go.
  await moves(page).first().click();
  await expect(page).toHaveURL(new RegExp(`[?&]rb=${first}(&|$)`));
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]rb=/);

  await moves(page).first().focus();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]rb=\d+/);
  expect(new URL(page.url()).searchParams.get('rb')).not.toBe(first);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]rb=/);

  await moves(page).first().click();
  await expect(page).toHaveURL(/[?&]rb=/);
  await page.reload();
  await expect(card(page).locator('[aria-pressed="true"]')).toHaveCount(1, { timeout: 30_000 });
  await expect(page.getByTestId('group-rebalance-body')).toBeVisible();
  expect(problems).toEqual([]);
});

test('a rebalance read only by a capture taken before its end does not show the members of before as those after', async ({ page }) => {
  test.setTimeout(150_000);
  await rebalanced(page, 'storm', 'stock-reservations', 3);
  // Every reading of the group at a date is said to be an old one, whatever the server holds.
  await page.route(/\/api\/v1\/clusters\/storm\/groups\/stock-reservations\?(.*&)?at=/, async (route) => {
    const answer = await route.fetch();
    await route.fulfill({ response: answer, json: { ...(await answer.json()), read_at: 1 } });
  });
  await page.goto(url('storm', 'stock-reservations'));
  await expect(moves(page).first()).toBeVisible({ timeout: 30_000 });
  // The one before the latest: the first ones may have ended more than half an hour ago (« missed »), the latest too soon to be read.
  await moves(page).nth(-2).click();
  const body = page.getByTestId('group-rebalance-body');
  // The answer that is imposed has come when the members of before are there.
  await expect(body.getByTestId('group-rebalance-before').getByTestId('group-rebalance-member').first()).toBeVisible({ timeout: 60_000 });
  await expect(body.getByTestId('group-rebalance-after-unread')).toBeVisible({ timeout: 60_000 });
  await expect(body.getByTestId('group-rebalance-after').getByTestId('group-rebalance-member')).toHaveCount(0);
  // The period is still open: the next reading is awaited, and « Pas encore lu. » is true.
  await expect(body.getByTestId('group-rebalance-moved-count')).toHaveText('Pas encore lu.');
});

test('over a Monday the numbers of the events start again: the table keeps a line per rebalance, and the one chosen is the one told', async ({ page }) => {
  test.setTimeout(150_000);
  const problems = problemsOf(page);
  await rebalanced(page, 'storm', 'stock-reservations', 6);
  // The real answer, numbered as two weeks number their events: from 1 each.
  await page.route(/\/api\/v1\/clusters\/storm\/events\?/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const items = [...((body.items ?? []) as { id: number; ts_hi: number }[])].sort((p, q) => p.ts_hi - q.ts_hi);
    const half = Math.floor(items.length / 2);
    await route.fulfill({ response: res, json: { ...body, items: items.map((e, i) => ({ ...e, id: i < half ? i + 1 : i - half + 1 })) } });
  });
  await page.goto(url('storm', 'stock-reservations', `&at=${await atOf(page, 'storm')}&rbview=table`));
  const lines = page.getByTestId('group-rebalance');
  await expect(lines.first()).toBeVisible({ timeout: 30_000 });
  const others = page.locator('[data-testid="group-change"][aria-expanded="false"]');
  if (await others.count()) await others.click();
  const names = await lines.evaluateAll((els) => els.map((e) => e.getAttribute('data-id') ?? ''));
  expect(names.length).toBeGreaterThanOrEqual(6);
  expect(new Set(names).size, 'a name each').toBe(names.length);
  expect(new Set(names.map((n) => n.split('-')[0])).size, 'some numbers are borne twice').toBeLessThan(names.length);
  await lines.last().click();
  await expect(page).toHaveURL(new RegExp(`[?&]rb=${names.at(-1)}(&|$)`));
  await expect(page.locator('[data-testid="group-rebalance"].chosen')).toHaveCount(1);
  await expect(lines.last()).toHaveClass(/chosen/);
  expect(problems).toEqual([]);
});

test('the Table has a line per rebalance with its duration and its members; a line chosen is told on the right and stays chosen', async ({ page }) => {
  test.setTimeout(150_000);
  await rebalanced(page, 'storm', 'stock-reservations', 5);
  const at = await atOf(page, 'storm');
  await page.goto(url('storm', 'stock-reservations', `&at=${at}`));
  await expect(moves(page).first()).toBeVisible({ timeout: 30_000 });
  const drawn = await moves(page).count();
  await page.getByTestId('group-rebalances-view-table').click();
  await expect(page).toHaveURL(/rbview=table/);
  const lines = page.getByTestId('group-rebalance');
  await expect(lines.first()).toBeVisible();
  // Past 24 rebalances, the oldest are one line, which opens.
  if (drawn > 24) await page.locator('[data-testid="group-change"][aria-expanded="false"]').click();
  await expect(lines).toHaveCount(drawn);
  await expect(page.getByTestId('group-rebalance-took')).toHaveCount(drawn);
  await expect(page.getByTestId('group-rebalance-counts').first()).toHaveText(/\d/);
  await lines.last().click();
  await expect(page).toHaveURL(/[?&]rb=\d+/);
  await expect(page.getByTestId('group-rebalance-body')).toBeVisible();
  await page.getByTestId('group-rebalances-view-ribbon').click();
  await expect(page).toHaveURL(/[?&]rb=\d+/);
  await expect(moves(page).and(card(page).locator('[aria-pressed="true"]'))).toHaveCount(1);
});

test('the consumer protocol: an arrival stops nobody, its convergence is one link away', async ({ page }) => {
  test.setTimeout(150_000);
  await page.goto(url('convergence', 'orders-enrichment'));
  await expect(page.getByTestId('group-history-stops')).toContainText('0 arrêt', { timeout: 90_000 });
  await expect(verdict(page)).toContainText(/arrivée/);
  await expect(detail(page).locator('a[href*="axe=partitions"]')).toBeVisible();
});

test('a late group: the line of the start of the lag, and what changes an hour before and after', async ({ page }) => {
  await page.goto(url('lente', 'eta-predictor-consumer'));
  await expect(card(page)).toContainText(/début du retard|le retard remonte/, { timeout: 60_000 });
  await expect(detail(page)).toContainText('ce qui change');
  await expect(detail(page)).toContainText('1 h avant → 1 h après');
  await expect(card(page).locator('[data-disc]').first()).toBeAttached();
});

test('a group without member: the answer says it, and nothing false', async ({ page }) => {
  const problems = problemsOf(page);
  await page.goto(url('gestes', 'legacy-reporting'));
  await expect(page.getByTestId('group-history-members')).toContainText('0 membre', { timeout: 30_000 });
  await expect(verdict(page)).not.toContainText(/Rien ne l’a perturbé|sans un arrêt/);
  await expect(card(page)).toContainText('personne ne lit');
  expect(problems).toEqual([]);
});

test('« Montrer » hides a band, writes it in the address, and leaves the figures of the top', async ({ page }) => {
  test.setTimeout(150_000);
  await rebalanced(page, 'storm', 'stock-reservations', 5);
  const at = await atOf(page, 'storm');
  await page.goto(url('storm', 'stock-reservations', `&at=${at}`));
  await expect(moves(page).first()).toBeVisible({ timeout: 30_000 });
  const before = await verdict(page).innerText();
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('group-history-show-move').click();
  await expect(page).toHaveURL(/show=alerts(,|%2C)done(,|%2C)commit/);
  await expect(card(page).getByRole('group', { name: 'Rééquilibrages' })).toHaveCount(0);
  expect(await verdict(page).innerText()).toBe(before);
});

test('at a past date: no commit of after it, the commits say it is the past', async ({ page }) => {
  const problems = problemsOf(page);
  const at = await pastOf(page, 'banc', 'analytics');
  const live: string[] = [];
  const points: number[] = [];
  page.on('request', (r) => /\/groups\/analytics\/commits/.test(r.url()) && live.push(r.url()));
  page.on('response', async (r) => {
    const u = new URL(r.url());
    if (u.pathname.endsWith('/clusters/banc/curve') && u.searchParams.get('kind') === 'group_commits') points.push(Number(u.searchParams.get('to')));
  });
  await page.goto(url('banc', 'analytics', `&at=${at}`));
  await expect(verdict(page)).toBeVisible({ timeout: 30_000 });
  await card(page).getByRole('button', { name: 'Voir les commits par partition' }).click();
  await expect(page.getByTestId('group-commits-past')).toBeVisible();
  await expect(page.getByTestId('group-commit-row')).toHaveCount(0);
  await expect(page.getByTestId('group-commits-source')).toHaveCount(0);
  expect(live).toEqual([]);
  expect(points.length).toBeGreaterThan(0);
  for (const to of points) expect(to).toBeLessThanOrEqual(at);
  expect(problems).toEqual([]);
});

test('a failed read of the events is said, and nothing false with it', async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.route(/\/api\/v1\/clusters\/banc\/events(\?|$)/, (route) => route.fulfill({ status: 500, json: { error: 'down' } }));
  await page.goto(url('banc', 'analytics'));
  await expect(verdict(page)).toContainText('Événements non lus', { timeout: 30_000 });
  await expect(card(page)).toBeVisible();
  await expect(card(page).getByRole('group', { name: 'Rééquilibrages' })).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('Rien ne l’a perturbé');
  await page.getByTestId('group-rebalances-view-table').click();
  await expect(page.getByTestId('group-rebalance-list')).not.toContainText(/aucun rééquilibrage/i);
  expect(errors).toEqual([]);
});

test('the screen holds at 1440 x 900, and at 390 px only the drawing scrolls sideways', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(url('lente', 'eta-predictor-consumer'));
  await expect(verdict(page)).toBeVisible({ timeout: 60_000 });
  await expect(card(page).locator('[data-disc]').first()).toBeAttached({ timeout: 60_000 });
  const bottom = await card(page).evaluate((e) => e.getBoundingClientRect().bottom);
  const band = await page.getByTestId('time-band').evaluate((e) => e.getBoundingClientRect().top);
  expect(bottom).toBeLessThanOrEqual(band + 1);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
});
