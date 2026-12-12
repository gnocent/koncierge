import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The scale B of the heatmap of the brokers («cruising rate», v28 lot 1): around the median of all the cells, bn within ±10 % of it,
// bu* above (yellow to dark red), bd* below (teal to blue); and the value at the right of each row. Run on the simulated agents of
// `agents`, as heat.spec.ts does.

/** The 24 h of the tab Évolution of the overview, in 96 columns: what the screen draws, read from the route it draws from. */
const COLS = 96;
interface Broker {
  id: number;
  cells: (number | null)[];
  /** The row is the estimate of the partitions the broker leads (≈): it has no agent that gave a measure. */
  estimated: boolean;
}

/** The bytes in of each broker over 24 h, as the screen draws them: the agent's (`grid`, kind broker_metric), else the estimate of the partitions it leads (kind broker_est, ≈). */
async function bytesIn(page: Page): Promise<Broker[]> {
  const map = await (await page.request.get('/api/v1/clusters/agents/map')).json();
  const ids: number[] = map.racks.flatMap((d: { machines: { brokers: { id: number }[] }[] }) => d.machines.flatMap((m) => m.brokers.map((b) => b.id)));
  const to = Date.now();
  const keys = ids.map((id) => `key=${encodeURIComponent(`${id}|bytes_in`)}`).join('&');
  const g = await (await page.request.get(`/api/v1/clusters/agents/grid?kind=broker_metric&${keys}&from=${to - 86_400_000}&to=${to}&cols=${COLS}`)).json();
  const rows = new Map<string, (number | null)[]>((g.rows ?? []).map((r: { key: string; cells: (number | null)[] }) => [r.key, r.cells]));
  const e = await (await page.request.get(`/api/v1/clusters/agents/grid?kind=broker_est&${keys}&from=${to - 86_400_000}&to=${to}&cols=${COLS}`)).json();
  const est = new Map<string, (number | null)[]>((e.rows ?? []).map((r: { key: string; cells: (number | null)[] }) => [r.key, r.cells]));
  const some = (c: (number | null)[] | undefined): c is (number | null)[] => !!c && c.some((v) => v !== null);
  return ids.map((id) => {
    const [x, y] = [rows.get(`${id}|bytes_in`), est.get(`${id}|bytes_in`)];
    return some(x) ? { id, cells: x, estimated: false } : some(y) ? { id, cells: y, estimated: true } : { id, cells: [], estimated: false };
  });
}

/** The median as the screen takes it (lib/heat.ts): the cells of all the brokers, nulls out. */
const median = (values: number[]): number => {
  const a = [...values].sort((x, y) => x - y);
  return a.length % 2 ? a[(a.length - 1) / 2] : (a[a.length / 2 - 1] + a[a.length / 2]) / 2;
};

test('the heatmap of the brokers is on the scale B around the median, with the value of each row at its right', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const has = (b: Broker) => b.cells.some((v) => v !== null);
  await expect.poll(async () => (await bytesIn(page)).filter(has).length, { timeout: 120_000, intervals: [2000] }).toBeGreaterThan(3);
  // The overview draws it in its tab Évolution (the produced, in bytes), one scale for every broker of the cluster.
  await page.goto('/c/agents?map=evolution&measure=produced&unit=bytes');
  const grid = page.getByTestId('evo-heat');
  await expect(grid).toBeVisible({ timeout: 30_000 });
  await expect(grid.getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });
  await expect(grid).toHaveAttribute('data-scale', 'cruise');

  // The API at the moment the cells are drawn: both are read once the agents have answered, so the cells are compared to what is drawn.
  const all = await bytesIn(page);
  const med = median(all.flatMap((b) => b.cells.filter((v): v is number => v !== null)));
  expect(med).toBeGreaterThan(0);

  const drawn = await grid.getByTestId('heat-cell').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-v')), e.getAttribute('data-level') ?? '', e.getAttribute('class') ?? '']));
  expect(drawn.length).toBeGreaterThan(0);
  const seen = new Set<string>();
  for (const [v, level, cls] of drawn as [number, string, string][]) {
    const d = v / med - 1;
    const want = Math.abs(d) <= 0.1 ? 'bn' : d > 0 ? 'bu' : 'bd';
    const family = level.replace(/\d+$/, '');
    expect(family, `a cell of ${v} (median ${med})`).toBe(want);
    expect(cls.split(' ')).toContain(level);
    expect(level).toMatch(/^(bn|bu\d+|bd\d+)$/);
    seen.add(family);
  }
  // One cell at the median, one above it and one under it, all of the three on these data.
  expect([...seen].sort()).toEqual(['bd', 'bn', 'bu']);

  // The value of the latest column is at the right of every row, a broker without agent having an empty one.
  const rows = grid.getByTestId('heat-row');
  await expect(rows).toHaveCount(all.length);
  await expect(grid.getByTestId('heat-value')).toHaveCount(all.length);
  for (const b of all) {
    const value = grid.locator(`[data-testid="heat-row"][data-key="b${b.id}"]`).getByTestId('heat-value');
    await expect(value).toHaveCount(1);
    if (has(b)) await expect(value).toContainText('/s');
    else await expect(value).toHaveText('');
    // The estimate says so: « ≈ », the agent's measure does not.
    if (has(b) && b.estimated) await expect(value).toContainText('≈');
    if (has(b) && !b.estimated) await expect(value).not.toContainText('≈');
  }
});
