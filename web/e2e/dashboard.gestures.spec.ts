import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';

// The pointer and keyboard gestures of the dashboard (lot D): drag with the mouse, handle, Escape, refusal, focus, first block of an empty board.
// Every test writes its own board by the real routes. The file runs as the `supa` account: the boards of a user are its own, so nothing here
// touches the admin boards of dashboard.spec.ts (whose first test expects an account that never wrote a board, and whose undo test counts
// the history of its own gestures); the board `demo` of this account is emptied before and after each test.
test.use({ viewport: { width: 1440, height: 900 } });
const USER = 'supa';
const BOARD = 'demo';
const base = `/api/v1/clusters/${BOARD}/dashboard`;

type Place = { col: number; row: number; w: number; h: number };
type Size = { w: number; h: number };
type View = { version: number; blocks: { id: string; w: number; h: number }[]; layout: { col: number; row: number }[]; rows: number; forms: { name: string; min: Size; default: Size; max: Size }[] };
type Box = { x: number; y: number; width: number; height: number };

const headers = async (page: Page) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
};
const viewOf = async (page: Page): Promise<View> => (await page.request.get(base)).json();
const places = async (page: Page): Promise<Record<string, Place>> => {
  const v = await viewOf(page);
  return Object.fromEntries((v.blocks ?? []).map((b, i) => [b.id, { col: v.layout[i].col, row: v.layout[i].row, w: b.w, h: b.h }]));
};
async function put(page: Page, id: string, block: Record<string, unknown>) {
  const r = await page.request.put(`${base}/blocks/${id}`, { data: { clusters: [BOARD], reduce: 'each', window: 'now', ...block }, headers: await headers(page) });
  expect(r.ok(), `put ${id}`).toBe(true);
}
async function empty(page: Page) {
  for (const b of (await viewOf(page)).blocks ?? []) await page.request.delete(`${base}/blocks/${b.id}`, { headers: await headers(page) });
}
const indicator = { form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [BOARD] }, measure: 'cluster_partitions' };
const heat = { form: 'heat', object: 'group', selection: { mode: 'top', n: 3, by: 'group_lag' }, measure: 'group_lag', window: '1h' };
const at = (col: number, row: number, w: number, h: number) => ({ col, row, w, h });

test.beforeEach(async ({ page }) => {
  await login(page, USER);
  await empty(page);
});
test.afterEach(async ({ page }) => {
  await empty(page);
});

const cells = (page: Page) => page.getByTestId('dashboard-cell');
const cell = (page: Page, id: string) => page.locator(`[data-testid="dashboard-cell"][data-block="${id}"]`);
const ghost = (page: Page) => page.getByTestId('dashboard-ghost');
const refusal = (page: Page) => page.getByTestId('dashboard-refusal');
const rect = async (l: Locator): Promise<Box> => {
  const b = await l.boundingBox();
  expect(b, 'the element has a rectangle').not.toBeNull();
  return b as Box;
};
/** The rectangle on screen of every cell, by block. */
const boxes = (page: Page) =>
  cells(page).evaluateAll((els) =>
    Object.fromEntries(
      els.map((e) => {
        const r = e.getBoundingClientRect();
        return [e.getAttribute('data-block'), { x: r.x, y: r.y, width: r.width, height: r.height }];
      }),
    ),
  ) as Promise<Record<string, Box>>;
/** The grid: its origin on screen and the pitch of one cell (side plus gap). */
async function gridOf(page: Page) {
  const g = page.getByTestId('dashboard-grid');
  const b = await rect(g);
  const gap = await g.evaluate((e) => parseFloat(getComputedStyle(e).columnGap) || 0);
  return { x: b.x, y: b.y, pitch: (b.width - 11 * gap) / 12 + gap };
}
/** The grid cell (col, row) where a rectangle starts. */
async function cellOf(page: Page, b: Box) {
  const g = await gridOf(page);
  return { col: Math.round((b.x - g.x) / g.pitch), row: Math.round((b.y - g.y) / g.pitch) };
}
const center = (b: Box) => ({ x: b.x + b.width / 2, y: b.y + b.height / 2 });
/** The writes toward the dashboard seen from now on. */
const watch = (page: Page) => {
  const seen: string[] = [];
  page.on('request', (r) => {
    if (r.method() !== 'GET' && r.url().includes('/dashboard')) seen.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  return seen;
};
const isWrite = (kind: string) => (r: { url(): string; request(): { method(): string } }) => r.request().method() === 'POST' && r.url().endsWith(`/${kind}`);
const focused = (page: Page) => page.evaluate(() => document.activeElement?.getAttribute('data-block') ?? null);
/** Presses on the middle of a cell and moves by (dx, dy) cells, in 12 steps (the threshold of 5 px is crossed on the way). */
async function lift(page: Page, id: string, dx: number, dy: number) {
  const { pitch } = await gridOf(page);
  const c = center(await rect(cell(page, id)));
  await page.mouse.move(c.x, c.y);
  await page.mouse.down();
  await page.mouse.move(c.x + dx * pitch, c.y + dy * pitch, { steps: 12 });
}

test('dragging a block with the mouse: the preview shows the places the server then writes', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await put(page, 'b', { ...indicator, ...at(3, 0, 3, 1) });
  await put(page, 'c', { ...indicator, ...at(0, 1, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(3);
  const writes = watch(page);

  await lift(page, 'b', -3, 1); // b over c: c is pushed below
  await expect(ghost(page)).toBeVisible();
  await expect.poll(async () => cellOf(page, await rect(ghost(page)))).toEqual({ col: 0, row: 1 });
  const preview = await boxes(page);
  preview.b = await rect(ghost(page)); // the dragged block follows the pointer: its place is the ghost's
  const [response] = await Promise.all([page.waitForResponse(isWrite('move')), page.mouse.up()]);
  expect(response.ok()).toBe(true);
  await expect.poll(() => places(page)).toEqual({ a: at(0, 0, 3, 1), b: at(0, 1, 3, 1), c: at(0, 2, 3, 1) });

  await expect(ghost(page)).toHaveCount(0);
  await expect
    .poll(async () => {
      const now = await boxes(page);
      return Math.max(...Object.keys(preview).flatMap((id) => (['x', 'y', 'width', 'height'] as const).map((k) => Math.abs(now[id][k] - preview[id][k]))));
    })
    .toBeLessThanOrEqual(1);
  expect(writes.filter((w) => w.endsWith('/move'))).toHaveLength(1);
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('a block dropped on another pushes it below', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await put(page, 'b', { ...indicator, ...at(3, 0, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(2);
  await lift(page, 'a', 3, 0);
  await expect(ghost(page)).toBeVisible();
  await expect.poll(async () => cellOf(page, await rect(ghost(page)))).toEqual({ col: 3, row: 0 });
  await Promise.all([page.waitForResponse(isWrite('move')), page.mouse.up()]);
  await expect.poll(() => places(page)).toEqual({ a: at(3, 0, 3, 1), b: at(3, 1, 3, 1) });
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('dropping a block where it started writes nothing', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await put(page, 'b', { ...indicator, ...at(3, 0, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(2);
  const before = await viewOf(page);
  const writes = watch(page);
  const { pitch } = await gridOf(page);
  const c = center(await rect(cell(page, 'a')));
  await page.mouse.move(c.x, c.y);
  await page.mouse.down();
  await page.mouse.move(c.x, c.y + 2 * pitch, { steps: 10 });
  await expect(ghost(page)).toBeVisible();
  await page.mouse.move(c.x, c.y, { steps: 10 });
  await page.mouse.up();
  await expect(ghost(page)).toHaveCount(0);
  const after = await viewOf(page); // a round trip: a write sent at the release would be seen by now
  expect(writes.filter((w) => w.endsWith('/move'))).toEqual([]);
  expect(after.version).toBe(before.version);
  expect(after.layout).toEqual(before.layout);
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('Escape during a drag cancels it: no request, the cells stay, no ghost', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await put(page, 'b', { ...indicator, ...at(3, 0, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(2);
  const before = await viewOf(page);
  const boxesBefore = await boxes(page);
  const writes = watch(page);
  await lift(page, 'a', 3, 1);
  await expect(ghost(page)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(ghost(page)).toHaveCount(0);
  await page.mouse.up();
  const after = await viewOf(page);
  expect(writes).toEqual([]);
  expect(after.version).toBe(before.version);
  expect(after.layout).toEqual(before.layout);
  await expect.poll(() => boxes(page)).toEqual(boxesBefore);
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('a click on the ↗ of a block navigates and writes nothing', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(1);
  const writes = watch(page);
  const here = page.url();
  await cell(page, 'a').hover();
  await cell(page, 'a').getByTestId('dashboard-open').click();
  await expect.poll(() => page.url()).not.toBe(here);
  expect(writes.filter((w) => w.endsWith('/move'))).toEqual([]);
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('the handle resizes: the bubble tells the size aimed at, stops at the maximum of the form, and a neighbour is pushed', async ({ page }) => {
  const forms = (await viewOf(page)).forms;
  const f = forms.find((x) => x.name === 'heat')!;
  await put(page, 'c', { ...heat, ...at(0, 0, f.min.w, f.min.h) });
  await put(page, 'n', { ...indicator, ...at(f.min.w, 0, 2, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(2);
  const before = await places(page);
  const { pitch } = await gridOf(page);
  const handle = async () => {
    await cell(page, 'c').hover();
    await expect(cell(page, 'c').getByTestId('dashboard-handle')).toBeVisible();
    return center(await rect(cell(page, 'c').getByTestId('dashboard-handle')));
  };

  // Far beyond the bound: the bubble stops at the biggest size of the form (the right edge of the grid included), nothing is written on Escape.
  let h = await handle();
  await page.mouse.move(h.x, h.y);
  await page.mouse.down();
  await page.mouse.move(h.x + 8 * pitch, h.y + 6 * pitch, { steps: 12 });
  await expect(page.getByTestId('dashboard-size')).toHaveText(`${f.max.w} × ${f.max.h}`);
  await page.keyboard.press('Escape');
  await page.mouse.up();
  await expect(page.getByTestId('dashboard-size')).toHaveCount(0);
  expect(await places(page)).toEqual(before);

  // One column and one row more.
  h = await handle();
  await page.mouse.move(h.x, h.y);
  await page.mouse.down();
  await page.mouse.move(h.x + pitch, h.y + pitch, { steps: 12 });
  await expect(page.getByTestId('dashboard-size')).toHaveText(`${f.min.w + 1} × ${f.min.h + 1}`);
  await Promise.all([page.waitForResponse(isWrite('resize')), page.mouse.up()]);
  await expect.poll(async () => (await places(page)).c).toEqual(at(0, 0, f.min.w + 1, f.min.h + 1));
  const now = await places(page);
  expect(now.n).not.toEqual(before.n);
  await expect(page.getByTestId('dashboard-size')).toHaveCount(0);
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('a gesture that would need a 17th row is refused with its text, changes nothing, and the next accepted gesture clears the text', async ({ page }) => {
  // Two indicators on row 0 and three full-width heat maps of 5 rows below: 16 rows. One more row for the first indicator pushes them to 17.
  await put(page, 'i1', { ...indicator, ...at(0, 0, 4, 1) });
  await put(page, 'i2', { ...indicator, ...at(4, 0, 3, 1) });
  for (const [i, row] of [1, 6, 11].entries()) await put(page, `h${i}`, { ...heat, ...at(0, row, 12, 5) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(5);
  const before = await viewOf(page);
  expect(before.rows).toBe(16);
  const writes = watch(page);
  const { pitch } = await gridOf(page);

  await cell(page, 'i1').hover();
  const handle = center(await rect(cell(page, 'i1').getByTestId('dashboard-handle')));
  await page.mouse.move(handle.x, handle.y);
  await page.mouse.down();
  await page.mouse.move(handle.x, handle.y + pitch, { steps: 12 });
  await page.mouse.up();
  await expect(refusal(page)).toContainText('16 rangées');
  const after = await viewOf(page);
  expect(writes).toEqual([]);
  expect(after.version).toBe(before.version);
  expect(after.layout).toEqual(before.layout);

  await cell(page, 'i2').focus();
  await Promise.all([page.waitForResponse(isWrite('resize')), page.keyboard.press('Shift+ArrowRight')]);
  await expect.poll(async () => (await places(page)).i2.w).toBe(4);
  await expect(refusal(page)).toHaveText('');
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('the keyboard keeps the focus on the block that moved, and passes it to another block on Delete', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await put(page, 'b', { ...indicator, ...at(6, 0, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(2);
  await cell(page, 'a').focus();
  await page.keyboard.press('ArrowRight');
  await expect.poll(async () => (await places(page)).a.col).toBe(1);
  await expect.poll(() => focused(page)).toBe('a');
  await page.keyboard.press('Delete');
  await expect(cells(page)).toHaveCount(1);
  await expect.poll(() => focused(page)).toBe('b');
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('adding a proposal to an empty board puts the block in the first cell', async ({ page }) => {
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(3);
  await page.getByTestId('dashboard-proposal').first().getByTestId('dashboard-add').click();
  await expect(cells(page)).toHaveCount(1);
  const v = await viewOf(page);
  expect(v.blocks).toHaveLength(1);
  expect(v.layout[0]).toMatchObject({ col: 0, row: 0 });
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('dragging a block down into the empty space: it comes back, no move request, version unchanged', async ({ page }) => {
  await put(page, 'a', { ...indicator, ...at(0, 0, 3, 1) });
  await put(page, 'b', { ...indicator, ...at(3, 0, 3, 1) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(2);
  const before = await viewOf(page);
  const boxesBefore = await boxes(page);
  const writes = watch(page);
  await lift(page, 'a', 0, 5); // nothing below: the layout packs back upwards, the block keeps its cell
  await expect(ghost(page)).toBeVisible();
  await expect.poll(async () => cellOf(page, await rect(ghost(page)))).toEqual({ col: 0, row: 0 });
  await page.mouse.up();
  await expect(ghost(page)).toHaveCount(0);
  const after = await viewOf(page);
  expect(writes.filter((w) => w.endsWith('/move'))).toEqual([]);
  expect(after.version).toBe(before.version);
  expect(after.layout).toEqual(before.layout);
  await expect.poll(() => boxes(page)).toEqual(boxesBefore);
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('a press then a release without moving on the body of a block writes nothing and lets the click through', async ({ page }) => {
  await put(page, 'h', { ...heat, ...at(0, 0, 6, 3) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(1);
  const before = await viewOf(page);
  const writes = watch(page);
  await cell(page, 'h').evaluate((el) => {
    (window as unknown as { __clicks: number }).__clicks = 0;
    el.addEventListener('click', () => ((window as unknown as { __clicks: number }).__clicks += 1));
  });
  const c = center(await rect(cell(page, 'h')));
  await page.mouse.move(c.x, c.y);
  await page.mouse.down();
  await page.mouse.up();
  await expect.poll(() => page.evaluate(() => (window as unknown as { __clicks: number }).__clicks)).toBe(1);
  const after = await viewOf(page);
  expect(writes.filter((w) => w.endsWith('/move'))).toEqual([]);
  expect(after.version).toBe(before.version);
  await expect(ghost(page)).toHaveCount(0);
});

test('keyboard refusal: Shift + ArrowDown that would pass 16 rows shows the refusal, writes nothing', async ({ page }) => {
  await put(page, 'i1', { ...indicator, ...at(0, 0, 4, 1) });
  for (const [i, row] of [1, 6, 11].entries()) await put(page, `h${i}`, { ...heat, ...at(0, row, 12, 5) });
  await page.goto(`/c/${BOARD}/dashboard`);
  await expect(cells(page)).toHaveCount(4);
  const before = await viewOf(page);
  expect(before.rows).toBe(16);
  const writes = watch(page);
  await cell(page, 'i1').focus();
  await page.keyboard.press('Shift+ArrowDown');
  await expect(refusal(page)).toContainText('16 rangées');
  const after = await viewOf(page);
  expect(writes).toEqual([]);
  expect(after.version).toBe(before.version);
});
