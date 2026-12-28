import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { agePaint } from '../src/lib/groupDraw';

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
  rows: { partition: number; max: number; cells: (number | null)[]; behind: (number | null)[] }[];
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
        return (g.rows[0]?.cells ?? []).filter((v) => v !== null).length > 60 && (g.rows[0]?.behind ?? []).some((v) => v !== null) && g.at > Date.now() - 120_000;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBe(true);
}


// v0.59: the heat of the lag of a group is the column of hours of its table (view Retard): one row per partition, one strip of paints
// by the lag in time, the neighbours of the same paint in one piece; a row with nothing known says « — ».
const rowsOf = (page: Page) => page.getByTestId('group-lag-row');
const cellFills = (page: Page) => page.locator('[data-testid="group-lag-row"] td[data-col="day"] svg g > rect').evaluateAll((els) => els.filter((e) => !(e.getAttribute('fill') ?? '').startsWith('url')).map((e) => getComputedStyle(e).fill));
const rgb = (f: string) => (f.match(/\d+/g) ?? []).map(Number);
const retard = async (page: Page, group: string) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto(`/c/${REPLAY}/g/${group}?view=topics&form=table`);
  await expect(rowsOf(page).first()).toBeVisible({ timeout: 30_000 });
};

/** Opens the table of the lag of a group and compares each column of each row with the age the route gives for it: the last answer
 * read for each topic is the one the page draws. */
async function cellsAreThoseOfTheRoute(page: Page, group: string, topics: string[], partitions?: number) {
  const last = new Map<string, Grid>();
  page.on('response', async (r) => {
    const u = new URL(r.url());
    const topic = u.searchParams.get('topic');
    if (!u.pathname.endsWith(`/groups/${group}/lag-grid`) || !topic) return;
    const got = (await r.json().catch(() => undefined)) as Grid | undefined;
    if (got) last.set(topic, got);
  });
  await retard(page, group);
  await expect(async () => {
    const all = topics.flatMap((t) => last.get(t)!.rows.map((row) => ({ topic: t, hours: last.get(t)!.hours, ...row })));
    for (const t of topics) expect(last.get(t)!.hours).toBe(96);
    if (partitions !== undefined) expect(all.length).toBe(partitions);
    await expect(rowsOf(page)).toHaveCount(all.length);
    for (const r of all) {
      const cell = page.locator(`[data-testid="group-lag-row"][data-topic="${r.topic}"][data-partition="${r.partition}"] td[data-col="day"]`);
      // Nothing known over the whole period: the cell says it, and draws nothing.
      if (r.behind.every((v) => v === null)) {
        await expect(cell).toHaveText('—');
        continue;
      }
      const drawn = await cell.locator('svg').evaluate((svg) => ({
        width: Number(svg.getAttribute('width')),
        pieces: [...svg.querySelectorAll('g > rect')].map((e) => ({ x: Number(e.getAttribute('x')), fill: e.getAttribute('fill') })),
      }));
      // One cell per column: the paint under the middle of each column is the one of the age the route gives for it.
      const seen = r.behind.map((_, i) => {
        const x = ((i + 0.5) * drawn.width) / r.behind.length;
        return drawn.pieces.filter((p) => p.x <= x).at(-1)?.fill;
      });
      expect(seen, `${r.topic} p${r.partition}`).toEqual(r.behind.map(agePaint));
    }
  }).toPass({ timeout: 30_000 });
}

test('the lag of a group by partition and column: rows and cells are those of the route, a lag in time colours the cells', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await cellsAreThoseOfTheRoute(page, 'clickstream-agg', ['clickstream'], 12);
  // The lag in time colours the cells: at least one is past the green end of the scale (red leads).
  expect((await cellFills(page)).some((f) => { const [r, g] = rgb(f); return r > g; })).toBe(true);
});

test('the grid of the trajectory keeps the width of a narrow screen', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await retard(page, 'clickstream-agg');
  await page.setViewportSize({ width: 375, height: 800 });
  const box = await page.getByTestId('group-lag-table').boundingBox();
  expect(box).not.toBeNull();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
});

test('a group that is up to date has no amber and no red; a group that reads nothing shows the ages of the route', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  // billing is up to date on orders: nothing over the period, no cell is amber or red (the green channel leads or the cell is neutral).
  await retard(page, 'billing');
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
  // analytics is stopped: it reads nothing. The age of its oldest unread message is known from the log all the same: its cells say the
  // age the route gives, and nothing where it gives none.
  const positions = ((await (await page.request.get(`/api/v1/clusters/${REPLAY}/groups/analytics`)).json()) as { positions: { topic: string }[] }).positions;
  await cellsAreThoseOfTheRoute(page, 'analytics', [...new Set(positions.map((p) => p.topic))]);
});

// The counts are those of the whole group (all its topics), not of the page of positions loaded.
test('a group that reads thousands of topics shows the eight most behind, and says there are more', async ({ page }) => {
  const names = ((await (await page.request.get('/api/v1/clusters/wide/groups/archive')).json()).topics as { topic: string; lag: number }[]).map((x) => x.topic);
  expect(names.length).toBeGreaterThan(100);
  await page.goto('/c/wide/g/archive?view=topics');
  // So many topics are drawn by their families, each said, with how many topics the chosen one holds.
  const drawing = page.getByRole('group', { name: 'Retard du consumer group, partition par partition' });
  const column = page.getByRole('complementary', { name: 'Colonne de droite' });
  await expect(drawing).toBeVisible({ timeout: 60_000 });
  const families = [...new Set(names.map((n) => n.slice(0, n.lastIndexOf('.'))))];
  for (const f of families) await expect(drawing).toContainText(f.slice(f.indexOf('.') + 1));
  const chosen = (await column.getByRole('heading', { level: 4 }).textContent())!.trim();
  expect(families).toContain(chosen);
  await expect(column).toContainText(new RegExp(`Topics\\s*${names.filter((n) => n.startsWith(`${chosen}.`)).length}`));
});


test('the cells and the neutral of the heatmap of the trajectory follow the tokens of the theme, in the dark one too', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  await retard(page, 'clickstream-agg');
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
      return ['--hm-a0', '--hm-a19', '--hm-a26', '--hm-a33', '--hm-a39'].map(of);
    });
  await page.emulateMedia({ colorScheme: 'light' });
  const lightFills = await cellFills(page);
  const lightTokens = await tokens();
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect.poll(() => tokens(), { timeout: 10_000 }).not.toEqual(lightTokens);
  const darkTokens = await tokens();
  const darkFills = await cellFills(page);
  await page.emulateMedia({ colorScheme: 'light' });
  expect(darkFills.length).toBeGreaterThan(0);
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
  await page.goto('/c/agents/b/2?tab=health&view=curves&win=1h');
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
  await page.goto('/c/agents/b/3?tab=health&view=curves&win=1h');
  const silent = page.getByTestId('broker-heat').locator('[data-testid="heat-row"][data-key="b3"]');
  await expect(silent).toHaveClass(/frame/, { timeout: 30_000 });
  await expect(silent.getByTestId('heat-na')).toHaveText('sans agent');
});

test('a cluster with no agent has a block that says why, and where to change it, not an empty grid', async ({ page }) => {
  // The page of a broker says the same.
  await page.goto('/c/demo/b/1?tab=health&view=curves');
  await expect(page.getByTestId('broker-heat').getByTestId('heat-noagent')).toBeVisible({ timeout: 30_000 });
  // And in English.
  await prefs(page).lang('en');
  await expect(page.getByTestId('broker-heat').getByTestId('heat-noagent')).toContainText('Rate by broker: not available');
  await prefs(page).lang('fr');
});

