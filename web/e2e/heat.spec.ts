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


// 0.57: the heatmap of a group is the third band of its trajectory (TrajectoryHeat): the partitions of the most behind topics, grouped by an
// axis, one row per partition, one cell per column of the band above. Its rows are the texts « p<partition> » at the right of the drawing,
// its cells the rects whose fill is not the sheen (`url(#th-sheen)`).
const heatOf = (page: Page) => page.getByTestId('group-trajectory-heat');
const cellFills = (page: Page) => heatOf(page).locator('svg rect').evaluateAll((els) => els.filter((e) => !(e.getAttribute('fill') ?? '').startsWith('url')).map((e) => getComputedStyle(e).fill));
const rowLabels = (page: Page) => heatOf(page).locator('svg text.ax').allTextContents();
const rgb = (f: string) => (f.match(/\d+/g) ?? []).map(Number);

test('the lag of a group by partition and column: rows and cells are those of the route, a lag in time colours the cells', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // The page asks for the period of its band (24 h, 96 columns): the answer it draws is the one compared here.
  const asked = page.waitForResponse((r) => r.url().includes('/groups/clickstream-agg/lag-grid') && r.url().includes('topic=clickstream'), { timeout: 60_000 });
  await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory`);
  const api = (await (await asked).json()) as Grid;
  expect(api.hours).toBe(96);
  await expect(heatOf(page)).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  // One row per partition of the route, each named by its partition.
  expect(api.rows.length).toBe(12);
  const labels = await rowLabels(page);
  expect(labels.length).toBe(api.rows.length);
  for (const r of api.rows) expect(labels.some((l) => new RegExp(`^p${r.partition}\\b`).test(l.trim())), `row p${r.partition}`).toBe(true);
  // One cell per column and per row (a hole is drawn neutral, never as a zero).
  const fills = await cellFills(page);
  expect(fills.length).toBe(api.rows.length * api.rows[0].cells.length);
  // The lag in time colours the cells: at least one is past the green end of the scale (red leads), and a lag of 0 is green.
  expect(fills.some((f) => { const [r, g] = rgb(f); return r > g; })).toBe(true);
});

test('the grid of the trajectory keeps the width of a narrow screen', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory`);
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  await page.setViewportSize({ width: 375, height: 800 });
  const box = await heatOf(page).boundingBox();
  expect(box).not.toBeNull();
  expect(box!.x + box!.width).toBeLessThanOrEqual(375 + 1);
});

test('a group that is up to date has no amber and no red; a group that reads nothing says its cells are neutral', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // billing is up to date on orders: nothing over the period, no cell is amber or red (the green channel leads or the cell is neutral).
  await page.goto(`/c/${REPLAY}/g/billing?view=topics&sub=trajectory`);
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  const fills = await cellFills(page);
  expect(fills.length).toBeGreaterThan(0);
  for (const f of fills) {
    const [r, g] = rgb(f);
    expect(g, f).toBeGreaterThanOrEqual(r);
  }
  // Not an all-neutral grid: an up to date group has green cells (the step a0 of the scale), and nothing but green and neutral.
  const green = await page.evaluate(() => {
    const probe = document.createElement('div');
    document.body.appendChild(probe);
    probe.style.backgroundColor = 'var(--hm-a0)';
    const c = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return c;
  });
  expect(fills.filter((f) => f === green).length, 'green cells (hm-a0)').toBeGreaterThan(0);
  // analytics is stopped: it reads nothing over the period, so there is no rate to convert its lag in time: its cells are neutral, and the page says why.
  await page.goto(`/c/${REPLAY}/g/analytics?view=topics&sub=trajectory`);
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  await expect(heatOf(page)).toContainText('Sans débit de lecture connu');
  for (const f of await cellFills(page)) {
    const [r, g, b] = rgb(f);
    expect(Math.max(r, g, b) - Math.min(r, g, b), f).toBeLessThan(30);
  }
});

// The count of « more topics » is the one of the group (all its topics), not of the page of positions loaded.
test('a group that reads thousands of topics shows the eight most behind, and says there are more', async ({ page }) => {
  const names = ((await (await page.request.get('/api/v1/clusters/wide/groups/archive')).json()).topics as { topic: string; lag: number }[]).map((x) => x.topic);
  expect(names.length).toBeGreaterThan(100);
  await page.goto('/c/wide/g/archive?view=topics&sub=trajectory');
  await expect(heatOf(page)).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('group-trajectory-heat-more-topics')).toContainText(`${names.length - 8}`, { timeout: 60_000 });
});


test('the cells and the neutral of the heatmap of the trajectory follow the tokens of the theme, in the dark one too', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await page.goto(`/c/${REPLAY}/g/clickstream-agg?view=topics&sub=trajectory`);
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible({ timeout: 30_000 });
  const tokens = () =>
    page.evaluate(() => {
      const of = (v: string) => {
        const probe = document.createElement('div');
        document.body.appendChild(probe);
        probe.style.backgroundColor = `var(${v})`;
        const c = getComputedStyle(probe).backgroundColor;
        probe.remove();
        return c;
      };
      return [...['--hm-a0', '--hm-a12', '--hm-a22', '--hm-a31', '--hm-a39'], '--surface-2'].map(of);
    });
  await page.emulateMedia({ colorScheme: 'light' });
  const lightFills = await cellFills(page);
  const lightTokens = await tokens();
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect.poll(() => tokens(), { timeout: 10_000 }).not.toEqual(lightTokens);
  const darkTokens = await tokens();
  const darkFills = await cellFills(page);
  await page.emulateMedia({ colorScheme: 'light' });
  expect(darkFills.length).toBe(lightFills.length);
  // Each cell is one of the tokens of the theme (never a fixed colour), and the dark theme does not keep the light grey nor a white ground.
  for (const f of darkFills) {
    expect(darkTokens, f).toContain(f);
    expect(f).not.toBe('rgb(227, 230, 238)');
    expect(f).not.toBe('rgb(255, 255, 255)');
  }
  expect(darkFills).not.toEqual(lightFills);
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

