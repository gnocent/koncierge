import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, checkFits } from './dashboard-fit';

// The form `ranking` of the dashboard: the curves of the screen are the rows of the route of the block (same objects, same order), and
// the rank where each curve ends (the dot at its last known slice) is the last rank of its row in the route: the dots, read from the
// top, come in the order of those ranks. Run on `tidy` (the demo replayed over 10 days). Nothing is assumed of the bench: the spec reads
// the answer of the real route.
const cluster = 'tidy';
const path = `/c/${cluster}/dashboard`;
const block = { form: 'ranking', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: 'topic_rate', window: '24h' };
type Row = { name: string; ranks: (number | null)[] };
type Served = { ranking?: { rows: Row[] } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The rows of the route of the block, once the replay has ranked something (or after the wait, an empty answer is the answer). */
async function served(page: Page, id: string): Promise<Row[]> {
  let got: Served = {};
  await expect
    .poll(
      async () => {
        got = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served;
        return (got.ranking?.rows ?? []).filter((r) => r.ranks.some((v) => v != null)).length;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return got.ranking?.rows ?? [];
}

/** The rank of a row in its last known slice (null: never ranked). */
const finalRank = (r: Row): number | null => {
  for (let i = r.ranks.length - 1; i >= 0; i--) if (r.ranks[i] != null) return r.ranks[i] as number;
  return null;
};

test('a ranking block is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, 'rk1', block)).ok()).toBe(true);
  await served(page, 'rk1');
  for (const s of await sizesOf(page, 'ranking')) {
    expect((await put(page, cluster, 'rk1', { ...block, ...s })).ok()).toBe(true);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId('dashboard-ranking')).toBeVisible({ timeout: 60_000 });
    await checkFits(cell, 'ranking', true, `${s.w}x${s.h}`);
  }
});

test('the curves of the screen are the rows of the route and end at their final rank', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'ranking');
  expect((await put(page, cluster, 'rk2', { ...block, ...max })).ok()).toBe(true);
  const rows = await served(page, 'rk2');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-ranking')).toBeVisible({ timeout: 60_000 });
  console.log(`ranking ${max.w}x${max.h}: route rows=${rows.length}`);
  const drawn = cell.getByTestId('ranking-row');
  if (!rows.some((r) => finalRank(r) != null)) {
    await expect(cell.getByTestId('dashboard-empty-series')).toBeVisible();
    await expect(drawn).toHaveCount(0);
    return;
  }
  await expect(drawn).toHaveCount(rows.length);
  expect(await drawn.evaluateAll((els) => els.map((e) => e.getAttribute('data-name') ?? ''))).toEqual(rows.map((r) => r.name));
  // The end dot of each curve is its last circle (the ones before it are lone points of earlier runs): its height says its rank.
  const ys = await drawn.evaluateAll((els) =>
    els.map((e) => {
      const c = e.querySelectorAll('circle');
      return c.length ? Math.round(c[c.length - 1].getBoundingClientRect().top + c[c.length - 1].getBoundingClientRect().height / 2) : null;
    }),
  );
  const ranked = rows.map((r, i) => ({ name: r.name, rank: finalRank(r), y: ys[i] })).filter((r) => r.rank != null);
  for (const a of ranked) expect(a.y, `${a.name} ends with a dot`).not.toBeNull();
  for (const a of ranked)
    for (const b of ranked) {
      const [ra, rb, ya, yb] = [a.rank as number, b.rank as number, a.y as number, b.y as number];
      if (ra < rb) expect(ya, `${a.name} (rank ${ra}) ends above ${b.name} (rank ${rb})`).toBeLessThan(yb);
      if (ra === rb) expect(Math.abs(ya - yb), `${a.name} and ${b.name} end at the same rank ${ra}`).toBeLessThanOrEqual(1);
    }
});
