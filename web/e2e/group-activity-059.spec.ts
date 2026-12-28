import { test, expect, type Page } from '@playwright/test';
import { pickAtFoot } from './foot-helpers';
import { login } from './helpers';

// The Activity tab of a consumer group (0.59). `demo`: `billing` reads one topic.
const ONE = '/c/demo/g/billing';
const BANDS = ['activity-flux', 'activity-topics', 'activity-members', 'activity-partitions', 'activity-tank'];

async function drawn(page: Page) {
  await expect(page.getByTestId('group-activity')).toBeVisible();
  await expect(page.getByTestId('activity-flux')).toBeVisible({ timeout: 30_000 });
}
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('choosing with the keyboard: Tab reaches an object, Enter chooses it, Escape frees it', async ({ page }) => {
  await page.goto(ONE);
  await drawn(page);
  for (const id of BANDS) await expect(page.getByTestId(id)).toBeVisible();
  const picks = page.getByTestId('activity-pick');
  await picks.first().focus();
  await page.keyboard.press('Shift+Tab');
  await page.keyboard.press('Tab');
  await expect(picks.first()).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(picks.nth(1)).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=/);
  await expect(picks.nth(1)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('object-detail')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
});

test('a past date: no projection and no « Que faire ? »', async ({ page }) => {
  await page.goto(ONE);
  await drawn(page);
  const ahead = page.getByTestId('group-activity').getByText(/à venir|to come|estim/i);
  await expect(ahead.first()).toBeVisible();
  await page.goto(`${ONE}?at=${Date.now() - 20_000}`);
  await drawn(page);
  await expect(ahead).toHaveCount(0);
  await expect(page.locator('[data-testid^="group-advice-do-"]')).toHaveCount(0);
});

test('a past date: the axis ends at the hour of the view, never at « maintenant »', async ({ page }) => {
  await page.goto(ONE);
  await drawn(page);
  const text = page.getByTestId('group-activity').locator('svg.draw text');
  const now = text.filter({ hasText: /^maintenant$|^now$/ });
  await expect(now).toHaveCount(1);
  const at = Date.now() - 20_000;
  await page.goto(`${ONE}?at=${at}`);
  await drawn(page);
  await expect(now).toHaveCount(0);
  const hour = await page.evaluate((ms) => new Date(ms).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' }), at);
  await expect(text.filter({ hasText: new RegExp(`^${hour}$`) })).toHaveCount(1);
});

test('the period of the foot rules the hours of the axis', async ({ page }) => {
  // The demo is younger than the period: the cut axis writes the same hours. The bounds asked for tell the period.
  let spans: number[] = [];
  page.on('request', (r) => {
    const url = new URL(r.url());
    if (url.pathname.endsWith('/groups/billing/lag-grid')) spans.push(Number(url.searchParams.get('to')) - Number(url.searchParams.get('from')));
  });
  await page.goto(`${ONE}?win=24h`);
  await drawn(page);
  await expect.poll(() => spans.at(-1)).toBe(24 * 3_600_000);
  spans = [];
  const six = page.getByTestId('win-6h');
  if (!(await six.isVisible())) await page.getByTestId('band-pill').click();
  await six.click();
  await expect.poll(() => spans.at(-1)).toBe(6 * 3_600_000);
});

test('« Comparer à » chosen at the foot adds a line and its legend', async ({ page }) => {
  // The demo is younger than the shift and the block would be greyed: the summary claims an old history (as in curves.spec.ts).
  await page.route('**/api/v1/clusters', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.items ?? []) c.history_from = 1;
    await route.fulfill({ response: r, json: body });
  });
  // And it has no series a day back: the one moved back is the real series of today, a day earlier.
  const DAY = 86_400_000;
  await page.route('**/api/v1/clusters/demo/curve?*', async (route) => {
    const url = new URL(route.request().url());
    const [from, to] = [Number(url.searchParams.get('from')), Number(url.searchParams.get('to'))];
    if (to > Date.now() - DAY / 2) return route.continue();
    url.searchParams.set('from', String(from + DAY));
    url.searchParams.set('to', String(to + DAY));
    const r = await route.fetch({ url: url.toString() });
    const body = await r.json();
    for (const p of body.points ?? []) p.t -= DAY / 1000;
    await route.fulfill({ response: r, json: body });
  });
  await page.goto(ONE);
  await drawn(page);
  const legend = page.getByTestId('group-activity').getByText(/la veille|the day before/i);
  await expect(page.getByTestId('activity-cmp')).toHaveCount(0);
  const before = await legend.count();
  await pickAtFoot(page, 'foot-compare-1d');
  await expect(page.getByTestId('activity-cmp').first()).toBeAttached({ timeout: 30_000 });
  await expect.poll(() => legend.count()).toBeGreaterThan(before);
});

test('the marks asked for are drawn when the chronicle has some', async ({ page }) => {
  await expect
    .poll(async () => (await (await page.request.get('/api/v1/clusters/storm/groups/stock-reservations')).json()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] })
    .toBeGreaterThan(0);
  const from = Date.now() - 86_400_000;
  const res = await page.request.get(`/api/v1/clusters/storm/chronicle?kind=group&name=stock-reservations&from=${from}&to=${Date.now()}&near=near`);
  const items = res.ok() ? ((await res.json()).items ?? []) : [];
  test.skip(!items.length, 'the chronicle of this group is empty');
  await page.goto('/c/storm/g/stock-reservations?marks=self');
  await drawn(page);
  await expect(page.getByTestId('activity-mark').first()).toBeAttached({ timeout: 30_000 });
});

test('folded partitions: one line per member or machine, chosen like the others', async ({ page }) => {
  test.setTimeout(120_000);
  // All partitions late, on a consumer group of the new screen, found by the API.
  let found: string | undefined;
  for (const cluster of ['demo', 'streams', 'clients', 'gestes', 'storm']) {
    const r = await page.request.get(`/api/v1/clusters/${cluster}/groups`);
    if (!r.ok()) continue;
    const names = ((await r.json()).items ?? []).map((g: { name?: string; group?: string }) => g.name ?? g.group).filter(Boolean) as string[];
    for (const group of names.slice(0, 40)) {
      const d = await page.request.get(`/api/v1/clusters/${cluster}/groups/${encodeURIComponent(group)}`);
      if (!d.ok()) continue;
      const g = await d.json();
      const pos = (g.positions ?? []) as { behind?: number }[];
      if (g.summary?.type !== 'share' && pos.length >= 6 && pos.length <= 48 && pos.every((p) => (p.behind ?? 0) >= 60_000)) { found = `/c/${cluster}/g/${group}`; break; }
    }
    if (found) break;
  }
  test.skip(!found, 'no e2e consumer group has all its partitions late');
  await page.goto(found!);
  await drawn(page);
  const owners = page.locator('[data-testid="activity-pick"][data-kind="member"], [data-testid="activity-partitions"] [data-testid="activity-pick"][data-kind="host"]');
  await expect(owners.first()).toBeVisible({ timeout: 30_000 });
  await owners.first().click();
  await expect(page).toHaveURL(/[?&]lu=(member|host)/);
});

/** A consumer group of the new screen that reads two topics at least, found by the API. */
async function manyTopics(page: Page): Promise<{ url: string; topics: string[] }> {
  for (const cluster of ['demo', 'streams', 'clients', 'gestes', 'storm']) {
    const r = await page.request.get(`/api/v1/clusters/${cluster}/groups`);
    if (!r.ok()) continue;
    const names = ((await r.json()).items ?? []).map((g: { name?: string; group?: string }) => g.name ?? g.group).filter(Boolean) as string[];
    for (const group of names.slice(0, 40)) {
      const d = await page.request.get(`/api/v1/clusters/${cluster}/groups/${encodeURIComponent(group)}`);
      if (!d.ok()) continue;
      const g = await d.json();
      const pos = (g.positions ?? []) as { topic: string }[];
      const topics = [...new Set(pos.map((p) => p.topic))].sort();
      // What the new screen does not draw: a share group, a manual one, more than 4 topics or 48 partitions.
      if (g.summary?.type === 'share' || g.summary?.coordination === 'manual' || topics.length < 2 || topics.length > 4 || pos.length > 48) continue;
      return { url: `/c/${cluster}/g/${encodeURIComponent(group)}`, topics };
    }
  }
  throw new Error('no e2e consumer group reads two topics on the new screen');
}

/** The answer and the labels of the figures (their values move with the collection). */
const headOf = async (page: Page) => (await page.getByTestId('group-activity-top').innerText()).replace(/\d[\d\s.,]*/g, '#');

test('the filter of the card: one topic in the drawing, the answer and the figures stay those of the whole, the tabs keep it', async ({ page }) => {
  const { url, topics } = await manyTopics(page);
  await page.goto(url);
  await drawn(page);
  const drawing = page.getByTestId('group-activity').locator('svg.draw');
  for (const name of topics) await expect(drawing.locator(`[data-testid="activity-pick"][data-kind="topic"][data-key="${name}"]`)).toHaveCount(1);
  const head = await headOf(page);
  // An ordinary group filters as one types, in the field at the head of the card.
  const field = page.getByTestId('group-filter-topic');
  await field.fill(topics[0]);
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBe(topics[0]);
  const picked = drawing.locator('[data-testid="activity-pick"][data-kind="topic"]');
  await expect(picked).toHaveCount(1);
  await expect(picked).toHaveAttribute('data-key', topics[0]);
  expect(await headOf(page)).toBe(head);

  await page.getByTestId('group-view-members').click();
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBe(topics[0]);
  await page.getByTestId('group-view-flow').click();
  await drawn(page);
  await expect(picked).toHaveCount(1);
  await field.fill('');
  await expect(page).not.toHaveURL(/[?&]q=/);
  await expect(picked).toHaveCount(topics.length);
});

test('a filter that keeps nothing says it and is removed', async ({ page }) => {
  await page.goto(`${ONE}?q=no-such-thing`);
  const empty = page.getByTestId('group-activity-nothing');
  await expect(empty).toContainText('no-such-thing', { timeout: 30_000 });
  await expect(page.getByTestId('group-activity').locator('svg.draw')).toHaveCount(0);
  await empty.getByRole('button').click();
  await expect(page).not.toHaveURL(/[?&]q=/);
  await drawn(page);
});

test('at 390 px only the drawing scrolls sideways', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(ONE);
  await drawn(page);
  const box = page.getByTestId('group-activity').locator('.box');
  expect(await box.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
  const [scroll, inner] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth]);
  expect(scroll).toBeLessThanOrEqual(inner);
});
