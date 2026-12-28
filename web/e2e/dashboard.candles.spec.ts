import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `candles` of the dashboard: one candle per step of the lag of a group, on `lente`, where eta-predictor-consumer reads half as fast
// on one machine for its last 3 hours. The screen is compared with the answer the page itself has received, so the bench may move on.
const cluster = 'lente';
const GROUP = 'eta-predictor-consumer';
const block = { form: 'candles', object: 'group', selection: { mode: 'names', names: [GROUP] }, measure: 'group_lag', window: '24h', clusters: [cluster] };
const path = `/c/${cluster}/dashboard`;
// A measure with no bad side, on a topic of `lente` that is written to.
const plain = { form: 'candles', object: 'topic', selection: { mode: 'names', names: ['shipments.tracking-events.v1'] }, measure: 'topic_rate', window: '24h', clusters: [cluster] };
const STILL = 0.004; // of the scale: below it, a candle reads as unmoved

type Cell = { o: number; c: number; lo: number; hi: number };
type Served = { candles?: { from: number; step: number; worse: '' | 'up' | 'down'; cells: (Cell | null)[] } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

const drawnCells = (s: Served) => (s.candles?.cells ?? []).flatMap((k, i) => (k ? [{ i, ...k }] : []));

/** Waits until the route of the block serves candles. */
async function candlesServed(page: Page, where: string, id: string) {
  await expect
    .poll(async () => drawnCells((await (await page.request.get(`${base(where)}/blocks/${id}/data`)).json()) as Served).length, { timeout: 120_000, intervals: [2000] })
    .toBeGreaterThan(0);
}

/** The replay of `lente` takes minutes: the lag is there once it has caught up with the present, and the block then has its candles. */
async function lagServed(page: Page, id: string) {
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/${cluster}/groups/${GROUP}`)).json()).summary?.lag ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(5000);
  await candlesServed(page, cluster, id);
}

/** The last answer of the block that the page has received. */
function received(page: Page, id: string) {
  const last: { data: Served } = { data: {} };
  page.on('response', async (r) => {
    if (!r.url().includes(`/blocks/${id}/data`) || !r.ok()) return;
    try {
      last.data = (await r.json()) as Served;
    } catch {
      // The page left before the body was read: the next answer replaces it.
    }
  });
  return last;
}

/** The kind each candle should have: the scale runs from zero (or the lowest) to the highest, with a margin, and a move too small for it is still. */
function kinds(s: Served) {
  const drawn = drawnCells(s);
  const min = Math.min(0, ...drawn.map((k) => k.lo));
  const max = Math.max(0, ...drawn.map((k) => k.hi));
  const pad = (max - min) * 0.08 || 1;
  const span = (max > 0 || min === 0 ? max + pad : 0) - (min < 0 ? min - pad : 0);
  const worse = s.candles!.worse;
  return drawn.map((k) => {
    const dir = k.c > k.o ? 'up' : 'down';
    const kind = Math.abs(k.c - k.o) < STILL * span ? 'still' : !worse ? dir : dir === worse ? 'worse' : 'better';
    return { ...k, kind };
  });
}

const onScreen = (cell: Locator) =>
  cell.getByTestId('candles-candle').evaluateAll((els) =>
    els.map((e) => {
      const n = (a: string) => Number(e.getAttribute(a));
      return { i: n('data-i'), o: n('data-o'), c: n('data-c'), lo: n('data-lo'), hi: n('data-hi'), kind: e.getAttribute('data-kind') };
    }),
  );

/** The screen says what the answer says: a candle per filled slice, with its raw values and its sense. */
async function sameAsAnswer(cell: Locator, last: { data: Served }) {
  await expect(async () => {
    const drawn = await onScreen(cell);
    expect(drawn.length).toBeGreaterThan(0);
    expect(drawn).toEqual(kinds(last.data));
  }).toPass({ timeout: 30_000 });
}

test('the candles of a lag at their three sizes are those of the answer, the rises toward the bad', async ({ page }) => {
  test.setTimeout(720_000);
  const last = received(page, 'cn-lag');
  await sweep(page, 'candles', cluster, 'cn-lag', block, path, {
    ready: () => lagServed(page, 'cn-lag'),
    each: async (cell, i, size) => {
      await sameAsAnswer(cell, last);
      await expect(cell.getByTestId('candles-legend'), size).toHaveCount(i === 2 ? 1 : 0);
      const [w, h] = size.split('x').map(Number);
      const mini = w <= 4 && h <= 2;
      await expect(cell.getByTestId('candles-move'), size).toHaveCount(mini ? 0 : 1);
      expect(last.data.candles!.worse).toBe('up');
      expect(kinds(last.data).some((k) => k.kind === 'worse'), 'the lag has a candle toward the bad').toBe(true);
      if (mini) return;
      // The move written is the strongest rise.
      await expect(async () => {
        const rises = drawnCells(last.data);
        const best = rises.reduce((a, b) => (b.c - b.o > a.c - a.o ? b : a));
        await expect(cell.getByTestId('candles-move')).toHaveAttribute('data-i', String(best.i), { timeout: 1000 });
      }).toPass({ timeout: 30_000 });
    },
  });
});

test('the hover reads a candle and a click leads to the page of the group', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'candles');
  expect((await put(page, cluster, 'cn-hover', { ...block, ...def })).ok()).toBe(true);
  await lagServed(page, 'cn-hover');
  const last = received(page, 'cn-hover');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await sameAsAnswer(cell, last);
  // The strongest rise among the slices that are over: the one in progress still moves.
  const over = drawnCells(last.data).filter((k) => k.i < last.data.candles!.cells.length - 1);
  const { i } = over.reduce((a, b) => (b.c - b.o > a.c - a.o ? b : a));
  const candle = cell.locator(`[data-testid=candles-candle][data-i="${i}"]`);
  const tip = page.getByTestId('readout');
  await expect(async () => {
    await candle.locator('rect').hover();
    await expect(tip).toBeVisible({ timeout: 1000 });
    const text = (await tip.textContent()) ?? '';
    const { from, step } = last.data.candles!;
    const k = last.data.candles!.cells[i]!;
    // The start and the end of the slice, on the clock of the browser.
    const hours = await page.evaluate((ts) => ts.map((t) => new Date(t * 1000).getHours()), [from + i * step, from + (i + 1) * step]);
    for (const h of hours) expect(text).toMatch(new RegExp(`(?<!\\d)0?${h}(\\s?h|:00)`));
    const figure = async (word: string) => Number(((await tip.locator('.readout-line', { hasText: word }).locator('.v').textContent()) ?? 'none').replace(/[\s,.]/g, ''));
    expect(await figure('minimum')).toBe(Math.round(k.lo));
    expect(await figure('maximum')).toBe(Math.round(k.hi));
  }).toPass({ timeout: 30_000 });
  const href = `/c/${cluster}/g/${GROUP}`;
  await expect(cell.getByTestId('candles-link')).toHaveAttribute('href', href);
  await candle.locator('rect').click();
  await expect(page).toHaveURL(new RegExp(href));
});

test('the candles in the light and the dark theme', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'candles');
  expect((await put(page, cluster, 'cn-theme', { ...block, ...def })).ok()).toBe(true);
  await lagServed(page, 'cn-theme');
  for (const [theme, name] of [['light', 'clair'], ['dark', 'sombre']]) {
    await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell.getByTestId('candles-candle').first()).toBeVisible({ timeout: 60_000 });
    await cell.screenshot({ path: `../captures/v059-rendus/candles-${name}.png` });
  }
});

test('a measure with no bad side gives candles that are neither bad nor good', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'candles');
  expect((await put(page, cluster, 'cn-rate', { ...plain, ...def })).ok()).toBe(true);
  await lagServed(page, 'cn-rate');
  const last = received(page, 'cn-rate');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await sameAsAnswer(cell, last);
  expect(last.data.candles!.worse).toBe('');
  const seen = (await onScreen(cell)).map((k) => k.kind);
  expect(seen.filter((k) => k === 'worse' || k === 'better'), 'no candle toward the bad or the good').toEqual([]);
  expect(seen.some((k) => k !== 'still'), 'a candle moves').toBe(true);
});
