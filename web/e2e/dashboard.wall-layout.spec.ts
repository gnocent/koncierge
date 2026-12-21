import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';

// Lot C of the dashboard: one read-only column under 900 px, the grid at its places from 900 px, and the wall view (?wall=1) at 1920 x 1080.
// The sets are written by the real routes and emptied before and after each test; every check bears on rectangles, counts, addresses or
// requests observed, with no real-time wait and no dependence on the order of the tests.
// The file name sorts after dashboard.spec.ts on purpose: the first test of that one expects the star of the header to be absent, which holds
// only while no board was ever written by the account (the scopes come from the versions kept, which an emptied board still has).
const headers = async (page: Page) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
};
const base = (cluster: string) => `/api/v1/clusters/${cluster}/dashboard`;
const BOARD = 'demo';
type Size = { w: number; h: number };
type View = { blocks: { id: string; w: number; h: number; form: string }[]; layout: { col: number; row: number }[]; rows: number; forms: { name: string; min: Size; default: Size; max: Size }[] };

async function put(page: Page, id: string, block: Record<string, unknown>) {
  const r = await page.request.put(`${base(BOARD)}/blocks/${id}`, {
    data: { clusters: [BOARD], reduce: 'each', window: 'now', ...block },
    headers: await headers(page),
  });
  expect(r.ok(), `put ${id}`).toBe(true);
}
const indicator = { form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [BOARD] }, measure: 'cluster_partitions' };
const viewOf = async (page: Page): Promise<View> => (await page.request.get(base(BOARD))).json();
async function empty(page: Page) {
  for (const b of (await viewOf(page)).blocks ?? []) await page.request.delete(`${base(BOARD)}/blocks/${b.id}`, { headers: await headers(page) });
}
const formOf = (v: View, name: string) => {
  const f = v.forms.find((x) => x.name === name);
  expect(f, `the catalogue lists the form ${name}`).toBeTruthy();
  return f!;
};
const heat = { form: 'heat', object: 'group', selection: { mode: 'top', n: 3, by: 'group_lag' }, measure: 'group_lag', window: '1h' };
/** Stacks heat maps of their biggest size until the board has at least `rows` rows (sizes from the catalogue of the API). */
async function compose(page: Page, rows: number) {
  const max = formOf(await viewOf(page), 'heat').max;
  for (let i = 0; i < 60; i++) {
    const v = await viewOf(page);
    if (v.rows >= rows) return v;
    await put(page, `m${i}`, { ...heat, w: max.w, h: max.h });
  }
  throw new Error(`cannot reach ${rows} rows`);
}
/** Three indicators at the three sizes and a heat map at its biggest one (more than 4 rows when the form allows it). */
async function mixed(page: Page) {
  const v = await viewOf(page);
  const f = formOf(v, 'indicator');
  const h = formOf(v, 'heat');
  let i = 0;
  for (const s of [f.min, f.default, f.max]) await put(page, `n${i++}`, { ...indicator, w: s.w, h: s.h });
  await put(page, 'n9', { ...heat, w: h.max.w, h: h.max.h });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page);
});
test.afterEach(async ({ page }) => {
  await empty(page);
});

type Box = { x: number; y: number; width: number; height: number };
const rect = async (l: Locator): Promise<Box> => {
  const b = await l.boundingBox();
  expect(b, 'the element has a rectangle').not.toBeNull();
  return b as Box;
};
const cells = (page: Page) => page.getByTestId('dashboard-cell');
const grid = (page: Page) => page.getByTestId('dashboard-grid');
/** The writes toward the dashboard seen from now on. */
const watchWrites = (page: Page) => {
  const seen: string[] = [];
  page.on('request', (r) => {
    if (r.method() !== 'GET' && r.url().includes('/dashboard')) seen.push(`${r.method()} ${r.url()}`);
  });
  return seen;
};

for (const [width, height] of [
  [412, 900],
  [768, 1000],
] as const) {
  test(`under 900 px (${width} x ${height}) the dashboard is one read-only column, in the order of the document`, async ({ page }) => {
    await mixed(page);
    await page.setViewportSize({ width, height });
    const writes = watchWrites(page);
    const doc = await viewOf(page);
    await page.goto(`/c/${BOARD}/dashboard`);
    await expect(cells(page)).toHaveCount(doc.blocks.length);
    await expect(grid(page)).toHaveClass(/narrow/);
    expect(await cells(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-block')))).toEqual(doc.blocks.map((b) => b.id));

    const g = await rect(grid(page));
    let prevBottom = -Infinity;
    for (let i = 0; i < doc.blocks.length; i++) {
      const c = cells(page).nth(i);
      const r = await rect(c);
      expect(Math.abs(r.width - g.width), `cell ${i} has the width of the grid`).toBeLessThanOrEqual(1);
      expect(r.y, `cell ${i} lies under the previous one`).toBeGreaterThanOrEqual(prevBottom - 1);
      prevBottom = r.y + r.height;
      const want = Math.min(doc.blocks[i].h, 4) * Math.min(g.width / 4, 120);
      expect(Math.abs(r.height - want), `cell ${i} is ${want} px high`).toBeLessThanOrEqual(2);
      await c.hover();
    }
    const over = await grid(page).evaluate((e) => ({ s: e.scrollWidth, c: e.clientWidth }));
    expect(over.s).toBeLessThanOrEqual(over.c);
    await expect(page.getByTestId('dashboard-readonly')).toBeVisible();
    for (const t of ['dashboard-undo', 'dashboard-handle', 'dashboard-remove', 'dashboard-wall', 'dashboard-add-block', 'dashboard-edit']) await expect(page.getByTestId(t)).toHaveCount(0);
    expect(writes).toEqual([]);

    // A block written by the API is there after a reload.
    await put(page, 'late', { ...indicator });
    await page.reload();
    await expect(cells(page)).toHaveCount(doc.blocks.length + 1);
    await expect(page.locator('[data-testid="dashboard-cell"][data-block="late"]')).toHaveCount(1);
    expect(writes).toEqual([]);
  });
}

test('under 900 px an empty cluster board shows its proposals without an Add button, and writes nothing', async ({ page }) => {
  await page.setViewportSize({ width: 412, height: 900 });
  const writes = watchWrites(page);
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(3);
  await expect(page.getByTestId('dashboard-add')).toHaveCount(0);
  await page.getByTestId('dashboard-proposal').first().hover();
  expect(writes).toEqual([]);
});

for (const [width, height] of [
  [900, 1000],
  [1440, 1000],
] as const) {
  test(`from 900 px (${width} x ${height}) the cells are at the places of the layout and the gestures are there`, async ({ page }) => {
    await mixed(page);
    await page.setViewportSize({ width, height });
    const doc = await viewOf(page);
    await page.goto(`/c/${BOARD}/dashboard`);
    await expect(cells(page)).toHaveCount(doc.blocks.length);
    await expect(grid(page)).not.toHaveClass(/narrow/);
    for (let i = 0; i < doc.blocks.length; i++) {
      const style = (await cells(page).nth(i).getAttribute('style')) ?? '';
      const p = doc.layout[i];
      expect(style, `cell ${i} style`).toMatch(new RegExp(`grid-area:\\s*${p.row + 1} / ${p.col + 1} / span ${doc.blocks[i].h} / span ${doc.blocks[i].w}`));
    }
    await expect(page.getByTestId('dashboard-undo')).toBeVisible();
    await expect(page.getByTestId('dashboard-readonly')).toHaveCount(0);
  });
}

// The wall view, at 1920 x 1080.
const wall = (page: Page) => page.getByTestId('dashboard-wall-view');
const hasWall = (page: Page) => page.evaluate(() => new URL(location.href).searchParams.has('wall'));
async function enter(page: Page) {
  await page.getByTestId('dashboard-wall').click();
  await expect(wall(page)).toBeVisible();
  expect(await hasWall(page)).toBe(true);
  expect(new URL(page.url()).searchParams.get('wall')).toBe('1');
}
async function leftWall(page: Page) {
  await expect(wall(page)).toHaveCount(0);
  expect(await hasWall(page)).toBe(false);
  await expect(grid(page)).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(`/c/${BOARD}/dashboard`);
}

for (const rows of [6, 13]) {
  test(`wall view at 1920 x 1080 with ${rows} rows: one screen, no scroll, centered, read only, and every way out`, async ({ page }) => {
    await compose(page, rows);
    await page.setViewportSize({ width: 1920, height: 1080 });
    await page.goto(`/c/${BOARD}/dashboard`);
    await expect(grid(page)).toBeVisible();
    await enter(page);

    const layer = await rect(wall(page));
    expect(layer).toEqual({ x: 0, y: 0, width: 1920, height: 1080 });
    expect(await page.evaluate(() => !!document.elementFromPoint(960, 2)?.closest('[data-testid="dashboard-wall-view"]'))).toBe(true);

    const n = await page.getByTestId('dashboard-wall-cell').count();
    expect(n).toBeGreaterThan(0);
    const boxes: Box[] = [];
    for (let i = 0; i < n; i++) boxes.push(await rect(page.getByTestId('dashboard-wall-cell').nth(i)));
    const left = Math.min(...boxes.map((b) => b.x));
    const right = Math.max(...boxes.map((b) => b.x + b.width));
    const top = Math.min(...boxes.map((b) => b.y));
    const bottom = Math.max(...boxes.map((b) => b.y + b.height));
    const head = await rect(page.getByTestId('dashboard-wall-head'));
    expect(left).toBeGreaterThanOrEqual(layer.x - 1);
    expect(right).toBeLessThanOrEqual(layer.x + layer.width + 1);
    expect(bottom).toBeLessThanOrEqual(layer.y + layer.height + 1);
    expect(top).toBeGreaterThanOrEqual(head.y + head.height - 1);
    // Centered: the grid (the cells need not touch both sides) leaves the same margin on each side.
    const g = await rect(page.locator('.wall-grid'));
    expect(Math.abs(g.x - (layer.width - (g.x + g.width)))).toBeLessThanOrEqual(2);
    expect(left).toBeGreaterThanOrEqual(g.x - 1);
    expect(right).toBeLessThanOrEqual(g.x + g.width + 1);

    const sc = await wall(page).evaluate((e) => ({ s: e.scrollHeight, c: e.clientHeight, ds: document.documentElement.scrollHeight, dc: document.documentElement.clientHeight }));
    expect(sc.s).toBe(sc.c);
    expect(sc.ds).toBe(sc.dc);

    await page.getByTestId('dashboard-wall-cell').first().hover();
    await expect(page.getByTestId('dashboard-handle')).toHaveCount(0);
    await expect(page.getByTestId('dashboard-remove')).toHaveCount(0);

    // Out by the button, then by Escape, then by the back button.
    await page.getByTestId('dashboard-wall-quit').click();
    await leftWall(page);
    await enter(page);
    await page.keyboard.press('Escape');
    await leftWall(page);
    await enter(page);
    await page.goBack();
    await leftWall(page);
  });
}

test('wall view opened from its address: Quit leaves the address without wall, on the board', async ({ page }) => {
  await compose(page, 6);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`/c/${BOARD}/dashboard?wall=1`);
  await expect(wall(page)).toBeVisible();
  await page.getByTestId('dashboard-wall-quit').click();
  await leftWall(page);
});

test('wall view of an empty board says so and offers Quit', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`/c/${BOARD}/dashboard?wall=1`);
  await expect(page.getByTestId('dashboard-wall-empty')).toBeVisible();
  await expect(page.getByTestId('dashboard-wall-quit')).toBeVisible();
});

test('under 900 px there is no wall button and ?wall=1 opens no layer', async ({ page }) => {
  await mixed(page);
  await page.setViewportSize({ width: 768, height: 1000 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page).first()).toBeVisible();
  await expect(page.getByTestId('dashboard-wall')).toHaveCount(0);
  await expect(page.getByTestId('dashboard-add-block')).toHaveCount(0);
  await expect(page.getByTestId('dashboard-edit')).toHaveCount(0);
  await page.goto(`/c/${BOARD}/dashboard?wall=1`);
  await expect(cells(page).first()).toBeVisible();
  await expect(wall(page)).toHaveCount(0);
});

test('on the wall every block asks its data again after a minute of the clock', async ({ page }) => {
  await mixed(page);
  const ids = (await viewOf(page)).blocks.length;
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.clock.install();
  let reads = 0;
  page.on('request', (r) => {
    if (r.method() === 'GET' && /\/dashboard\/blocks\/[^/]+\/data/.test(r.url())) reads++;
  });
  await page.goto(`/c/${BOARD}/dashboard?wall=1`);
  await expect(wall(page)).toBeVisible();
  await expect(page.getByTestId('dashboard-add-block')).toHaveCount(0);
  await expect(page.getByTestId('dashboard-edit')).toHaveCount(0);
  await expect(page.getByTestId('dashboard-wall-cell')).toHaveCount(ids);
  await expect.poll(() => reads).toBeGreaterThanOrEqual(ids);
  const before = reads;
  await page.clock.fastForward(60_000);
  await expect.poll(() => reads).toBeGreaterThanOrEqual(before + ids);
});

// The three forms of the 20/12 (small multiples, treemap, measured topology) follow the wall and the single column like the others: each
// draws inside its cell, with nothing wider than the grid.
const newForms: [string, string, Record<string, unknown>][] = [
  ['dashboard-multiples', 'multiples', { object: 'broker', selection: { mode: 'all' }, measure: 'broker_in', window: '24h' }],
  ['dashboard-treemap', 'treemap', { object: 'topic', selection: { mode: 'top', n: 8, by: 'topic_size' }, measure: 'topic_size', window: '7d' }],
  ['dashboard-topology', 'topology', { object: 'broker', selection: { mode: 'all' }, measure: 'broker_disk', window: '24h' }],
];
async function threeForms(page: Page, forms = newForms) {
  const v = await viewOf(page);
  let i = 0;
  for (const [, form, block] of forms) {
    const d = formOf(v, form).default;
    await put(page, `f${i++}`, { form, ...block, w: d.w, h: d.h });
  }
}
async function drawnInside(page: Page, cell: string, forms = newForms) {
  for (const [testid] of forms) {
    const d = page.getByTestId(testid);
    await expect(d, `${testid} is drawn`).toHaveCount(1);
    const r = await rect(d);
    const c = await rect(page.locator(`[data-testid="${cell}"]`, { has: d }));
    expect(r.width, `${testid} has a width`).toBeGreaterThan(40);
    expect(r.height, `${testid} has a height`).toBeGreaterThan(40);
    expect(r.x, `${testid} starts in its cell`).toBeGreaterThanOrEqual(c.x - 1);
    expect(r.x + r.width, `${testid} ends in its cell`).toBeLessThanOrEqual(c.x + c.width + 1);
    expect(r.y + r.height, `${testid} stops in its cell`).toBeLessThanOrEqual(c.y + c.height + 1);
    await expect(d.locator('svg').first(), `${testid} has its drawing`).toBeVisible();
  }
}
test('the three new forms are drawn inside their cell in the single column under 900 px', async ({ page }) => {
  await threeForms(page);
  await page.setViewportSize({ width: 412, height: 900 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(newForms.length);
  await drawnInside(page, 'dashboard-cell');
  const over = await grid(page).evaluate((e) => ({ s: e.scrollWidth, c: e.clientWidth }));
  expect(over.s).toBeLessThanOrEqual(over.c);
});
test('the three new forms are drawn inside their cell on the wall at 1920 x 1080', async ({ page }) => {
  await threeForms(page);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(grid(page)).toBeVisible();
  await enter(page);
  await expect(page.getByTestId('dashboard-wall-cell')).toHaveCount(newForms.length);
  await drawnInside(page, 'dashboard-wall-cell');
});

// The forms of the thread, the frieze of events and the saturation of the disks follow the wall and the single column the same way.
const moreForms: [string, string, Record<string, unknown>][] = [
  ['dashboard-thread', 'thread', { object: 'topic', selection: { mode: 'names', names: ['clickstream'] }, window: '1h' }],
  ['dashboard-events', 'events', { object: 'cluster', selection: { mode: 'all' }, window: '24h' }],
  ['dashboard-saturation', 'saturation', { object: 'broker', selection: { mode: 'all' }, window: 'now' }],
];
test('the thread, events and saturation forms are drawn inside their cell in the single column under 900 px', async ({ page }) => {
  await threeForms(page, moreForms);
  await page.setViewportSize({ width: 412, height: 900 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(moreForms.length);
  await drawnInside(page, 'dashboard-cell', moreForms);
  const over = await grid(page).evaluate((e) => ({ s: e.scrollWidth, c: e.clientWidth }));
  expect(over.s).toBeLessThanOrEqual(over.c);
});
test('the thread, events and saturation forms are drawn inside their cell on the wall at 1920 x 1080', async ({ page }) => {
  await threeForms(page, moreForms);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(grid(page)).toBeVisible();
  await enter(page);
  await expect(page.getByTestId('dashboard-wall-cell')).toHaveCount(moreForms.length);
  await drawnInside(page, 'dashboard-wall-cell', moreForms);
});

// The forms of the partitions of a topic, the matrix of the groups and the calendar of the days follow the wall and the single column the same way.
const lastForms: [string, string, Record<string, unknown>][] = [
  ['dashboard-partitions', 'partitions', { object: 'topic', selection: { mode: 'names', names: ['orders'] }, window: 'now' }],
  ['dashboard-matrix', 'matrix', { object: 'group', selection: { mode: 'top', n: 12, by: 'group_lag' }, window: 'now' }],
  ['dashboard-calendar', 'calendar', { object: 'topic', selection: { mode: 'names', names: ['orders'] }, measure: 'topic_size', window: '7d' }],
];
test('the partitions, matrix and calendar forms are drawn inside their cell in the single column under 900 px', async ({ page }) => {
  await threeForms(page, lastForms);
  await page.setViewportSize({ width: 412, height: 900 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(lastForms.length);
  await drawnInside(page, 'dashboard-cell', lastForms);
  const over = await grid(page).evaluate((e) => ({ s: e.scrollWidth, c: e.clientWidth }));
  expect(over.s).toBeLessThanOrEqual(over.c);
});
test('the partitions, matrix and calendar forms are drawn inside their cell on the wall at 1920 x 1080', async ({ page }) => {
  await threeForms(page, lastForms);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(grid(page)).toBeVisible();
  await enter(page);
  await expect(page.getByTestId('dashboard-wall-cell')).toHaveCount(lastForms.length);
  await drawnInside(page, 'dashboard-wall-cell', lastForms);
});
