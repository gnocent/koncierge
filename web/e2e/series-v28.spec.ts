import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The series of the v28 (lot 6), read by `grid`: the size and the readers of a partition, the size of a group in partitions,
// and what a broker takes in, estimated. Nothing is drawn here: the calls are those of the heatmaps and of the micro-curves.

const REPLAY = 'kafka4-replay'; // 72 hours of history (serve.sh)

type Cells = (number | null)[];
type Grid = { kind: string; speed: boolean; rows: { key: string; cells: Cells }[] };

async function grid(page: Page, cluster: string, params: Record<string, string | number | string[]>): Promise<Grid> {
  const query = new URLSearchParams(); // a key is repeated, which the params of the request would not do
  for (const [k, v] of Object.entries(params)) for (const one of [v].flat()) query.append(k, String(one));
  const r = await page.request.get(`/api/v1/clusters/${cluster}/grid?${query}`);
  expect(r.ok(), `${cluster} grid ${JSON.stringify(params)}`).toBe(true);
  return (await r.json()) as Grid;
}

const filled = (cells: Cells) => cells.filter((c) => c !== null).length;

test('on three days of history: the size of a group, the size of a topic by its partitions, the readers of a partition', async ({ page }) => {
  test.setTimeout(300_000);
  const topic = 'commandes.v1.validees'; // read by commandes-facturation (two members) and a manual group that stopped
  // The replay of the cluster writes its three days in the first seconds of the server: it is over when the last quarter of an hour has a point.
  await expect
    .poll(async () => (await grid(page, REPLAY, { kind: 'group_parts', key: 'commandes-facturation', cols: 1, from: Date.now() - 15 * 60_000, to: Date.now() })).rows[0].cells[0], {
      timeout: 200_000,
      intervals: [2000],
    })
    .not.toBeNull();

  // A group is as large as the partitions where it has a position: commandes-facturation reads the six of the topic.
  const size = await grid(page, REPLAY, { kind: 'group_parts', key: 'commandes-facturation', cols: 48, from: Date.now() - 24 * 3_600_000, to: Date.now() });
  expect(size.speed).toBe(false);
  expect(filled(size.rows[0].cells)).toBeGreaterThanOrEqual(20);
  for (const c of size.rows[0].cells.filter((c) => c !== null)) expect(c).toBe(6);

  // The partitions of a topic add up to it, the size of a partition being a point an hour: the topic has grown a little since (5 %).
  const win = { from: Date.now() - 30 * 60_000, to: Date.now(), cols: 1 };
  const parts = await grid(page, REPLAY, { kind: 'part_bytes', topic, ...win });
  expect(parts.rows).toHaveLength(6);
  const sum = parts.rows.reduce((n, row) => n + (row.cells[0] ?? NaN), 0);
  const whole = (await grid(page, REPLAY, { kind: 'topic_bytes', key: topic, ...win })).rows[0].cells[0];
  expect(whole).not.toBeNull();
  expect(sum).toBeGreaterThan(0);
  expect(Math.abs(sum - (whole as number)) / (whole as number)).toBeLessThan(0.05);

  // The readers of a partition are the groups that have it: at most the two groups of the topic, and billing's members read each one.
  const readers = await grid(page, REPLAY, { kind: 'part_readers', topic, from: Date.now() - 24 * 3_600_000, to: Date.now(), cols: 24 });
  expect(readers.rows).toHaveLength(6);
  for (const row of readers.rows) {
    expect(filled(row.cells), row.key).toBeGreaterThanOrEqual(20); // a measure that does not change is held, not a hole
    for (const c of row.cells.filter((c) => c !== null)) {
      expect(c as number).toBeGreaterThanOrEqual(0);
      expect(c as number).toBeLessThanOrEqual(2);
    }
  }
});

test('without agents, what the brokers take in is what the topics receive, to 5 %', async ({ page }) => {
  test.setTimeout(120_000);
  const topics = (await (await page.request.get('/api/v1/clusters/demo/topics?limit=10000')).json()).items as { name: string }[];
  expect(topics.length).toBeGreaterThan(0);
  const brokers = Array.from({ length: 12 }, (_, i) => ({ id: i + 1 })); // the preset small: three machines of four brokers
  const speeds = async (kind: string, keys: string[]) => {
    const g = await grid(page, 'demo', { kind, key: keys, cols: 1, from: Date.now() - 14 * 60_000, to: Date.now() });
    return g.rows.reduce((n, row) => n + (row.cells[0] ?? 0), 0);
  };
  // The replay of `demo` puts fifteen minutes behind the server in 30 s; two slices of 5 minutes make a speed.
  await expect
    .poll(async () => speeds('broker_est', brokers.map((b) => `${b.id}|messages_in`)), { timeout: 90_000, intervals: [2000] })
    .toBeGreaterThan(0);
  const taken = await speeds('broker_est', brokers.map((b) => `${b.id}|messages_in`));
  const received = await speeds('topic_end', topics.map((t) => t.name));
  expect(received).toBeGreaterThan(0);
  expect(Math.abs(taken - received) / received).toBeLessThan(0.05);
});

test('with agents, a broker has its exact bytes and its estimate', async ({ page }) => {
  test.setTimeout(120_000);
  const from = Date.now() - 14 * 60_000;
  const cell = async (kind: string) => (await grid(page, 'agents', { kind, key: '1|bytes_in', cols: 1, from, to: Date.now() })).rows[0].cells[0];
  await expect.poll(() => cell('broker_est'), { timeout: 90_000, intervals: [2000] }).not.toBeNull();
  await expect.poll(() => cell('broker_metric'), { timeout: 90_000, intervals: [2000] }).not.toBeNull();
  expect(await cell('broker_est')).toBeGreaterThan(0);
});
