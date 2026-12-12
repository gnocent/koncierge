import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';

// The heatmaps (v25, point 6): the lag of the partitions that a group has on a topic, hour by hour over 72 hours (page of a
// group, view History), and the bytes in of the brokers (page of the cluster and of a broker). They run on the simulator:
// `kafka4-replay` has 72 hours of history (serve.sh), `agents` the simulated agents of its brokers (15 minutes of replay, so
// the grid has two columns of data, not 72), `demo` no agent at all, `wide` a group that reads 2,000 topics (a few minutes).
// Not provable here, by the 12 h at most of history and the topics of 12 partitions at most: the row that folds the
// partitions beyond 48, and the grid that says it did not read them all (the tests of the route do), and a grid of a rack
// of several brokers with an agent that began part-way through.
const REPLAY = 'kafka4-replay';

interface Grid {
  /** The date of the reading, ms. */
  at: number;
  from: number;
  hours: number;
  partitions: number;
  complete: boolean;
  thresholds: { warn: number; bad: number } | null;
  rows: { partition: number; max: number; cells: (number | null)[] }[];
  rest?: unknown;
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

// Without a period the route answers the 72 hours, hour by hour; the page asks for the period of its band (24 h, 96 columns).
const grid = async (page: Page, cluster: string, group: string, topic: string, period?: { from: number; to: number; cols: number }): Promise<Grid> => {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}/lag-grid`, { params: { topic, ...period } });
  expect(r.ok()).toBe(true);
  return r.json();
};

/** Waits for the replay of the cluster to be over: the busiest partition has a lag in most of the 72 hours, the group has a speed, and the
 * clock of the cluster is at the date of the browser (a page asks for the period that ends now). */
async function replayed(page: Page) {
  await expect
    .poll(
      async () => {
        const g = await grid(page, REPLAY, 'clickstream-agg', 'clickstream');
        return g.thresholds !== null && (g.rows[0]?.cells ?? []).filter((v) => v !== null).length > 60 && g.at > Date.now() - 120_000;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBe(true);
}

const fmt = (n: number) => n.toLocaleString('fr-FR');

test('the lag of a group by partition and hour: the cells are those of the route, the scale is in numbers, the pointer and the keys say a cell', async ({
  page,
}) => {
  test.setTimeout(300_000);
  await replayed(page);
  // The page asks for the period of its band (24 h, 96 columns): the answer it draws is the one compared here.
  const asked = page.waitForResponse((r) => r.url().includes('/groups/clickstream-agg/lag-grid'), { timeout: 60_000 });
  await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=heatmap`);
  const api = (await (await asked).json()) as Grid;
  expect(api.hours).toBe(96);
  const heat = page.getByTestId('group-heat');
  await expect(heat).toBeVisible({ timeout: 30_000 });
  // The topic is a block, the most behind one taken; the partitions are in rows, the most late first, the columns of the period.
  await expect(heat.getByTestId('heat-topic-clickstream')).toHaveAttribute('aria-pressed', 'true');
  const rows = heat.getByTestId('heat-row');
  await expect(rows).toHaveCount(api.rows.length);
  expect(api.rows.length).toBe(12);
  await expect(rows.first()).toHaveAttribute('data-key', `p${api.rows[0].partition}`);
  // The cells are the ones of the route: as many as it has measures, and the one of the last hour says the same value.
  const first = rows.first();
  const measured = api.rows[0].cells.filter((v) => v !== null).length;
  await expect(first.getByTestId('heat-cell')).toHaveCount(measured);
  const last = api.rows[0].cells.length - 1;
  expect(Number(await first.locator(`rect[data-i="${last}"]`).getAttribute('data-v'))).toBeGreaterThan(0);

  // The legend writes the steps of the lag in time, not in messages, and says what has no data.
  const legend = heat.getByTestId('heat-legend');
  await expect(legend).toContainText('15 min et plus');
  await expect(legend).toContainText('5 min');
  await expect(legend).toContainText('pas de donnée');
  // The colour follows the lag: the higher the lag, the higher the step of the scale A (the same divisor for every cell), the end
  // of the scale (a39) is red, and a lag of 0 is its green end (a0), and only that is.
  const drawn = (await heat.getByTestId('heat-cell').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-v')), e.getAttribute('data-level') ?? '']))) as [number, string][];
  const level = (c: string) => Number(c.slice(1));
  const byLag = [...drawn].sort((x, y) => x[0] - y[0]);
  for (let i = 1; i < byLag.length; i++) expect(level(byLag[i][1])).toBeGreaterThanOrEqual(level(byLag[i - 1][1]));
  for (const [v, cls] of drawn) if (v === 0) expect(cls).toBe('a0');
  expect(drawn.some(([v]) => v > 0)).toBe(true);
  const red = heat.locator('rect.a39').first();
  if (await red.count()) {
    const [r, g, b] = (await red.evaluate((e) => getComputedStyle(e).fill)).match(/\d+/g)!.map(Number);
    expect(r).toBeGreaterThan(150);
    expect(g).toBeLessThan(80);
    expect(b).toBeLessThan(80);
  }
  // The hours before the history are hatched and said, never drawn as a zero: the grid has fewer cells than 72 × 12.
  expect(await heat.getByTestId('heat-cell').count()).toBeLessThanOrEqual(api.hours * api.rows.length);

  // The pointer on a cell says the partition, the hour and the value, in a tip and under the grid.
  await first.locator('svg').scrollIntoViewIfNeeded();
  const box = await first.locator('svg').boundingBox();
  expect(box).not.toBeNull();
  const col = 40;
  const v = api.rows[0].cells[col];
  expect(v).not.toBeNull();
  await page.mouse.move(box!.x + (box!.width * (col + 0.5)) / api.hours, box!.y + box!.height / 2);
  const tip = heat.getByTestId('heat-tip');
  await expect(tip).toBeVisible();
  await expect(tip).toContainText(`partition ${api.rows[0].partition}`);
  await expect(tip).toContainText(`retard maximal : ${fmt(v!)}`);
  await expect(heat.getByTestId('heat-readout')).toContainText(`retard maximal : ${fmt(v!)}`);
  await page.mouse.move(0, 0);
  await expect(tip).toHaveCount(0);

  // The keys: the grid takes the focus, the arrows walk the cells, Escape lets go.
  await heat.getByTestId('heat-lag').focus();
  await expect(tip).toBeVisible();
  await expect(heat.getByTestId('heat-readout')).toContainText(`partition ${api.rows[0].partition}`);
  await page.keyboard.press('ArrowLeft');
  const before = api.rows[0].cells[last - 1];
  await expect(heat.getByTestId('heat-readout')).toContainText(`retard maximal : ${fmt(before!)}`);
  await page.keyboard.press('ArrowDown');
  await expect(heat.getByTestId('heat-readout')).toContainText(`partition ${api.rows[1].partition}`);
  await page.keyboard.press('Escape');
  await expect(tip).toHaveCount(0);

  // The order by number is a block, and the rows follow.
  await heat.getByTestId('heat-order-num').click();
  await expect(heat.getByTestId('heat-order-num')).toHaveAttribute('aria-pressed', 'true');
  await expect(rows.first()).toHaveAttribute('data-key', 'p0');
  await expect(rows.nth(11)).toHaveAttribute('data-key', 'p11');
  // No fold row: 12 partitions are all drawn.
  await expect(heat.locator('.r.fold')).toHaveCount(0);
  await expect(heat.getByTestId('heat-said')).toContainText('12 sur 12 partitions affichées');
});

test('the colours come from the tokens of the theme, and the grid keeps the width of a narrow screen', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=heatmap`);
  const heat = page.getByTestId('group-heat');
  await expect(heat.getByTestId('heat-row').first()).toBeVisible({ timeout: 30_000 });
  const fill = () => heat.getByTestId('heat-cell').first().evaluate((e) => getComputedStyle(e).fill);
  await page.emulateMedia({ colorScheme: 'light' });
  const light = await fill();
  await page.emulateMedia({ colorScheme: 'dark' });
  const dark = await fill();
  expect(light).not.toBe(dark);
  await page.emulateMedia({ colorScheme: 'light' });

  await page.setViewportSize({ width: 375, height: 800 });
  await expect(heat.getByTestId('heat-lag')).toBeVisible();
  // The page of a group is wider than a phone by itself (its band of the time), with or without the grid: the grid is what
  // is judged here, it must not go past the width of the screen.
  const panelOnScreen = await heat.boundingBox();
  expect(panelOnScreen!.x + panelOnScreen!.width).toBeLessThanOrEqual(375);
  const gridBox = await heat.getByTestId('heat-lag').boundingBox();
  const panelBox = await heat.boundingBox();
  expect(gridBox!.x + gridBox!.width).toBeLessThanOrEqual(panelBox!.x + panelBox!.width + 1);
});

test('a group that is up to date says so; a group that reads nothing has no threshold, no amber and no red', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // billing is up to date on orders: nothing over the period, the grid is neutral and the legend is « 0 ».
  await page.goto(`/c/${REPLAY}/g/billing?view=topics&sub=heatmap`);
  const heat = page.getByTestId('group-heat');
  await expect(heat.getByTestId('heat-zero')).toContainText('Aucun retard sur la période');
  await expect(heat.getByTestId('heat-legend').locator('li')).toHaveText([/0/, /pas de donnée/]);
  const zero = heat.locator('rect.a0').first();
  await expect(zero).toBeVisible();
  await expect(heat.locator('rect[data-testid="heat-cell"]:not(.a0)')).toHaveCount(0);
  // The green of a lag of 0: the green channel leads.
  const [r, g, b] = (await zero.evaluate((e) => getComputedStyle(e).fill)).match(/\d+/g)!.map(Number);
  expect(g).toBeGreaterThan(r);
  expect(g).toBeGreaterThan(b);

  // analytics is stopped: it reads nothing over the period, so there is no rate to convert its lag in time: its rows are grey,
  // with their word, and the page says why.
  await page.goto(`/c/${REPLAY}/g/analytics?view=topics&sub=heatmap`);
  await expect(page.getByTestId('group-heat').getByTestId('heat-row').first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-heat').getByTestId('heat-said')).toContainText('Pas de conversion en temps');
  await expect(page.getByTestId('group-heat').getByTestId('heat-legend')).not.toContainText('15 min');
  // No cell at all: no amber, no red, no green either.
  await expect(page.getByTestId('group-heat').getByTestId('heat-cell')).toHaveCount(0);
});

test('a group that reads thousands of topics has a few blocks, and the address opens another', async ({ page }) => {
  const names = ((await (await page.request.get('/api/v1/clusters/wide/groups/archive')).json()).topics as { topic: string; lag: number }[]).map((x) => x.topic);
  expect(names.length).toBeGreaterThan(100);
  await page.goto('/c/wide/g/archive?view=topics&sub=heatmap');
  const heat = page.getByTestId('group-heat');
  await expect(heat).toBeVisible({ timeout: 30_000 });
  const blocks = heat.getByTestId('heat-topic').getByRole('button');
  await expect(blocks).toHaveCount(8);
  await expect(heat.getByTestId('heat-topic-note')).toContainText('sur 2');
  // A topic that is not among the eight is the ninth block, taken, once the address names it.
  const shown = await blocks.allTextContents();
  const far = names.find((n) => !shown.some((s) => s.includes(n))) ?? names[1500];
  await page.goto(`/c/wide/g/archive?view=topics&sub=heatmap&heat=${encodeURIComponent(far)}`);
  await expect(page.getByTestId('group-heat')).toHaveAttribute('data-topic', far, { timeout: 30_000 });
  await expect(page.getByTestId('group-heat').getByTestId('heat-topic').getByRole('button')).toHaveCount(8);
  await expect(page.getByTestId('group-heat').getByTestId('heat-topic').locator('[aria-pressed="true"]')).toHaveText(far);
  // The group archive is stopped: it reads nothing over the period, so its lag has no rate to be converted at. The rows are grey, with
  // their word, and the page says why (and the columns before the few minutes of history of this cluster cannot be told apart from it).
  await expect(page.getByTestId('group-heat').getByTestId('heat-ref')).toContainText('Pas de conversion en temps', { timeout: 30_000 });
  await expect(page.getByTestId('group-heat').getByTestId('heat-row').first()).toContainText('sans débit lu');
});

test('no grid beside the treemaps of the organization', async ({ page }) => {
  await page.goto(`/c/${REPLAY}/org`);
  await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
  await expect(page.getByTestId('heat-lag')).toHaveCount(0);
  await expect(page.getByTestId('heat-in')).toHaveCount(0);
});

interface BytesIn {
  with: number;
  brokers: number;
  from: number;
  hours: number;
  racks: { rack: string; brokers: { id: number; agent: boolean; cells?: (number | null)[] }[] }[];
}

const bytesIn = async (page: Page, cluster: string): Promise<BytesIn> => (await page.request.get(`/api/v1/clusters/${cluster}/brokers/bytes-in-grid`)).json();

/** The simulated agents have been read: the brokers that answer have a value in the hour in progress. */
async function agentsRead(page: Page) {
  await expect
    .poll(async () => (await bytesIn(page, 'agents')).racks.flatMap((r) => r.brokers).filter((b) => b.cells?.some((v) => v !== null)).length, {
      timeout: 120_000,
      intervals: [2000],
    })
    .toBeGreaterThan(3);
}

test('on the page of a broker the grid is its rack, its row framed', async ({ page }) => {
  test.setTimeout(240_000);
  await agentsRead(page);
  const api = await bytesIn(page, 'agents');
  const mine = api.racks.find((r) => r.brokers.some((b) => b.id === 2))!;
  await page.goto('/c/agents/b/2?tab=health&win=1h');
  const heat = page.getByTestId('broker-heat');
  await expect(heat.getByTestId('heat-in')).toBeVisible({ timeout: 30_000 });
  // Its rack only, compared with its peers.
  await expect(heat.getByTestId('heat-row')).toHaveCount(mine.brokers.length);
  await expect(heat.getByTestId('heat-block')).toHaveCount(1);
  const own = heat.locator('[data-testid="heat-row"][data-key="b2"]');
  await expect(own).toHaveClass(/frame/);
  await expect(own).toContainText('ce broker');
  expect(await own.evaluate((e) => getComputedStyle(e).outlineStyle)).toBe('solid');
  // A broker whose agent never answers is framed too, and says it has none.
  await page.goto('/c/agents/b/3?tab=health&win=1h');
  const silent = page.getByTestId('broker-heat').locator('[data-testid="heat-row"][data-key="b3"]');
  await expect(silent).toHaveClass(/frame/, { timeout: 30_000 });
  await expect(silent.getByTestId('heat-na')).toHaveText('sans agent');
});

test('a cluster with no agent has a block that says why, and where to change it, not an empty grid', async ({ page }) => {
  // The page of a broker says the same.
  await page.goto('/c/demo/b/1?tab=health');
  await expect(page.getByTestId('broker-heat').getByTestId('heat-noagent')).toBeVisible({ timeout: 30_000 });
  // And in English.
  await prefs(page).lang('en');
  await expect(page.getByTestId('broker-heat').getByTestId('heat-noagent')).toContainText('Rate by broker: not available');
  await prefs(page).lang('fr');
});

test('the grid opens on the topic with the most lag of the route, not on the one the page lists first for its health', async ({ page }) => {
  // `wide`, the group audit: its lag grows over a thousand topics. The page puts a topic in trouble first (its health), which
  // is not the one the route says is the most behind; the grid is of the lag, and follows the lag.
  let most = '';
  await page.route('**/api/v1/clusters/wide/groups/audit', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const sums = body.topics as { topic: string; lag: number }[];
    const byLag = [...sums].sort((a, b) => b.lag - a.lag || (a.topic < b.topic ? -1 : 1));
    most = byLag[0].topic;
    const lowest = byLag[byLag.length - 1].topic;
    body.readings = [...(body.readings ?? []).filter((r: { topic: string }) => r.topic !== lowest), { topic: lowest, health: 'bad', lag: byLag[byLag.length - 1].lag, rate: 0 }];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/wide/g/audit?view=topics&sub=heatmap');
  const heat = page.getByTestId('group-heat');
  await expect(heat).toBeVisible({ timeout: 30_000 });
  expect(most).not.toBe('');
  await expect(heat).toHaveAttribute('data-topic', most);
});
