import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Two facts of one kind may have the same date: two rebalances read at once, two alerts that one rule opens on two objects. A list
// named by the date alone stops the whole page. The real answers of the e2e server are used, one of their dates moved onto another.

function problemsOf(page: Page): string[] {
  const problems: string[] = [];
  page.on('pageerror', (e) => problems.push(String(e)));
  return problems;
}

/** The answers of `url`, changed; the count of those changed. */
async function change(page: Page, url: RegExp, how: (body: any) => boolean): Promise<() => number> {
  let n = 0;
  await page.route(url, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    if (how(body)) n++;
    await route.fulfill({ response: res, json: body });
  });
  return () => n;
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('two rebalances at the same date: the activity of the consumer group draws them both', async ({ page }) => {
  test.setTimeout(150_000);
  const problems = problemsOf(page);
  const group = async () => (await (await page.request.get('/api/v1/clusters/storm/groups/stock-reservations')).json()) as { summary?: { rebalances?: { count: number } } };
  await expect.poll(async () => (await group()).summary?.rebalances?.count ?? 0, { timeout: 90_000, intervals: [1000] }).toBeGreaterThanOrEqual(4);
  const changed = await change(page, /\/api\/v1\/clusters\/storm\/events\?/, (body) => {
    const turns = ((body.items ?? []) as { type: string; ts_hi: number }[]).filter((e) => e.type === 'group_rebalanced').sort((p, q) => p.ts_hi - q.ts_hi);
    if (turns.length < 3) return false;
    turns.at(-2)!.ts_hi = turns.at(-1)!.ts_hi;
    return true;
  });
  await page.goto('/c/storm/g/stock-reservations');
  await expect(page.getByTestId('activity-turns')).toBeVisible({ timeout: 30_000 });
  expect(changed()).toBeGreaterThan(0);
  expect(await page.getByTestId('activity-turn').count()).toBeGreaterThanOrEqual(3);
  expect(problems).toEqual([]);
});

test('two rebalances of a Streams application at the same date: its instances are drawn', async ({ page }) => {
  test.setTimeout(150_000);
  const problems = problemsOf(page);
  const changed = await change(page, /\/api\/v1\/clusters\/streams33\/streams\/orders-enricher(\?.*)?$/, (body) => {
    if (!body.presence || !body.at) return false;
    // The preset may show no rebalance: one is told twice, a minute before the reading.
    const turn = body.presence.rebalances?.at(-1) ?? { at: body.at - 60_000, kind: 'rebalance' };
    body.presence.rebalances = [...(body.presence.rebalances ?? []), turn, { ...turn }];
    return true;
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  await expect(page.getByTestId('stream-presence')).toBeVisible({ timeout: 120_000 });
  await expect.poll(changed, { timeout: 30_000 }).toBeGreaterThan(0);
  await expect.poll(() => page.locator('[data-testid="stream-presence"] line.mark').count(), { timeout: 30_000 }).toBeGreaterThanOrEqual(2);
  expect(problems).toEqual([]);
});

test('two alerts of one rule opened at the same date: the column of the rule lists them both', async ({ page }) => {
  const problems = problemsOf(page);
  const changed = await change(page, /\/api\/v1\/clusters\/demo\/rules(\?.*)?$/, (body) => {
    const rule = ((body.shipped ?? []) as { kind: string; episodes?: { start: number; end?: number }[] }[]).find((r) => r.kind === 'growing_lag');
    if (!rule) return false;
    const start = rule.episodes?.[0]?.start ?? Date.now() - 3_600_000;
    rule.episodes = [{ start, end: start + 600_000 }, { start, end: start + 900_000 }];
    return true;
  });
  await page.goto('/c/demo/alerts?view=rules&lu=shipped%3Agrowing_lag');
  await expect(page.getByTestId('rules-detail')).toBeVisible();
  expect(changed()).toBeGreaterThan(0);
  await expect(page.getByTestId('rules-episode')).toHaveCount(2);
  expect(problems).toEqual([]);
});
