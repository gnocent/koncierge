import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The scale B of the heatmap of the brokers («cruising rate», v28 lot 1): around the median of all the cells, bn within ±10 % of it,
// bu* above (yellow to dark red), bd* below (teal to blue); and the value at the right of each row. Since 0.59 the heatmap is on the
// curves of a broker (its rack, the median of the whole cluster), and never estimates. Run on the simulated agents of `agents`, as
// heat.spec.ts does.

interface Broker {
  id: number;
  agent: boolean;
  cells?: (number | null)[];
  now?: number | null;
}
interface BytesIn {
  with: number;
  racks: { rack: string; brokers: Broker[] }[];
}

/** The bytes in of each broker, by rack, hour by hour: the route the screen draws from. */
const bytesIn = async (page: Page): Promise<BytesIn> => (await page.request.get('/api/v1/clusters/agents/brokers/bytes-in-grid')).json();

/** The median as the screen takes it (lib/heat.ts): the cells of all the brokers, nulls out. */
const median = (values: number[]): number => {
  const a = [...values].sort((x, y) => x - y);
  return a.length % 2 ? a[(a.length - 1) / 2] : (a[a.length / 2 - 1] + a[a.length / 2]) / 2;
};

test('the heatmap of the brokers is on the scale B around the median, with the value of each row at its right', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await expect.poll(async () => (await bytesIn(page)).with, { timeout: 120_000, intervals: [2000] }).toBeGreaterThan(3);
  // One rack at a time: the curves of a broker draw its rack. The first broker of each leads to its own.
  const racks = (await bytesIn(page)).racks;
  const seen = new Set<string>();
  for (const { brokers } of racks) {
    await page.goto(`/c/agents/b/${brokers[0].id}?tab=health&view=curves`);
    const grid = page.getByTestId('heat-in');
    await expect(grid).toBeVisible({ timeout: 30_000 });
    await expect(grid).toHaveAttribute('data-scale', 'cruise');
    if (brokers.some((b) => b.agent)) await expect(grid.getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });

    // The API at the moment the cells are drawn; the median is that of all the brokers of the cluster, whatever the rack.
    const all = await bytesIn(page);
    const med = median(all.racks.flatMap((r) => r.brokers.flatMap((b) => (b.agent ? (b.cells ?? []).filter((v): v is number => v !== null) : []))));
    expect(med).toBeGreaterThan(0);
    const drawn = await grid.getByTestId('heat-cell').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-v')), e.getAttribute('data-level') ?? '', e.getAttribute('class') ?? '']));
    for (const [v, level, cls] of drawn as [number, string, string][]) {
      const d = v / med - 1;
      const want = Math.abs(d) <= 0.1 ? 'bn' : d > 0 ? 'bu' : 'bd';
      const family = level.replace(/\d+$/, '');
      expect(family, `a cell of ${v} (median ${med})`).toBe(want);
      expect(cls.split(' ')).toContain(level);
      expect(level).toMatch(/^(bn|bu\d+|bd\d+)$/);
      seen.add(family);
    }

    // The value of now is at the right of every row; a broker without agent has none, and says so (never an estimate).
    const mine = all.racks.find((r) => r.brokers.some((b) => b.id === brokers[0].id))!.brokers;
    await expect(grid.getByTestId('heat-row')).toHaveCount(mine.length);
    await expect(grid.getByTestId('heat-value')).toHaveCount(mine.length);
    for (const b of mine) {
      const row = grid.locator(`[data-testid="heat-row"][data-key="b${b.id}"]`);
      if (b.agent && b.now != null) await expect(row.getByTestId('heat-value')).toContainText('/s');
      else await expect(row.getByTestId('heat-value')).toHaveText('');
      if (!b.agent) await expect(row.getByTestId('heat-na')).toBeVisible();
      await expect(row).not.toContainText('≈');
    }
  }
  // One cell at the median, one above it and one under it, all of the three on these data.
  expect([...seen].sort()).toEqual(['bd', 'bn', 'bu']);
});
