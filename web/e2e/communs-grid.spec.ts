import { test, expect } from '@playwright/test';
import { login } from './helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The route `grid` (v28, lot 1 bis): one kind of series for many keys, cut into the columns that Heat and Spark draw.

const REPLAY = 'kafka4-replay'; // 72 hours of history (serve.sh)

type Cells = (number | null)[];

test('the grid of a partition has as many cells as columns, each the point of the curve of the same step', async ({ page }) => {
  test.setTimeout(300_000);
  // Two hours, ten hours back, on whole minutes: the series of a partition is kept at 1 min there.
  const from = Math.floor((Date.now() - 10 * 3_600_000) / 60_000) * 60_000;
  const to = from + 2 * 3_600_000;
  const cols = 120;
  const key = 'clickstream/0';
  const curve = () =>
    page.request.get(`/api/v1/clusters/${REPLAY}/curve`, { params: { kind: 'end', key, from, to } }).then(async (r) => (r.ok() ? ((await r.json()).points as { t: number; v: number }[]) : []));
  // The replay of the cluster writes its three days in the first seconds of the server.
  await expect.poll(async () => (await curve()).length, { timeout: 200_000, intervals: [2000] }).toBeGreaterThan(30);
  const points = await curve();

  const r = await page.request.get(`/api/v1/clusters/${REPLAY}/grid`, { params: { kind: 'end', key, from, to, cols } });
  expect(r.ok()).toBe(true);
  const g = (await r.json()) as { kind: string; from: number; step: number; cols: number; speed: boolean; rows: { key: string; cells: Cells }[] };
  expect(g).toMatchObject({ kind: 'end', from: from / 1000, step: 60, cols, speed: true });
  expect(g.rows).toHaveLength(1);
  expect(g.rows[0].key).toBe(key);
  expect(g.rows[0].cells).toHaveLength(cols);
  // The cell of a point is its minute: the same speed.
  for (const p of points.slice(0, 40)) {
    const cell = g.rows[0].cells[Math.floor((p.t - g.from) / g.step)];
    expect(cell).not.toBeNull();
    expect(cell as number).toBeCloseTo(p.v, 9);
  }

  // The partitions of the topic come by `topic`, and a window that is too wide for its columns is folded, not refused.
  const t = await page.request.get(`/api/v1/clusters/${REPLAY}/grid`, { params: { kind: 'end', topic: 'clickstream', from, to, cols: 12 } });
  expect(t.ok()).toBe(true);
  const rows = ((await t.json()) as { rows: { key: string; cells: Cells }[] }).rows;
  expect(rows.length).toBeGreaterThan(0);
  expect(rows[0].key).toBe('clickstream/0');
  for (const row of rows) expect(row.cells).toHaveLength(12);
});
