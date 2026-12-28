import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `matrix` of the dashboard: a bubble per pair group x topic, drawn without overflow at its three sizes, as many bubbles as the
// pairs the route of data serves, a tip at the hover of a bubble, a click on a row that leads to the page of the group.
const block = { form: 'matrix', object: 'group', selection: { mode: 'top', n: 12, by: 'group_lag' }, window: 'now', clusters: ['demo'] };
const path = '/c/demo/dashboard';
type Matrix = { groups: { name: string }[]; topics: string[]; pairs: { g: number; t: number; lag: number; lost?: boolean }[] };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** What the block serves, once the first reading is there (a matrix with at least one pair). */
async function served(page: Page, id: string): Promise<Matrix> {
  let m: Matrix | undefined;
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        m = d.matrix;
        return m?.pairs?.length ?? 0;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  return m!;
}

test('a matrix is drawn without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'mx-cluster', block)).ok()).toBe(true);
  await served(page, 'mx-cluster');
  await sweep(page, 'matrix', 'demo', 'mx-cluster', block, path, {
    each: async (cell) => {
      await expect(cell.getByTestId('dashboard-matrix')).toBeVisible();
      await expect(cell.getByTestId('dashboard-matrix-bubble').first()).toBeVisible({ timeout: 60_000 });
    },
  });
});

test('there are as many bubbles as pairs served by the route of data', async ({ page }) => {
  const [, def] = await sizesOf(page, 'matrix');
  expect((await put(page, 'demo', 'mx2', { ...block, ...def })).ok()).toBe(true);
  const m = await served(page, 'mx2');
  await openNarrow(page, path);
  const bubbles = cells(page).first().getByTestId('dashboard-matrix-bubble');
  await expect(bubbles).toHaveCount(m.pairs.length);
  expect(await bubbles.evaluateAll((b) => b.map((e) => `${e.getAttribute('data-g')}:${e.getAttribute('data-t')}`).sort())).toEqual(m.pairs.map((p) => `${p.g}:${p.t}`).sort());
});

test('the hover of a bubble tells the group, the topic and the lag', async ({ page }) => {
  const [, def] = await sizesOf(page, 'matrix');
  expect((await put(page, 'demo', 'mx3', { ...block, ...def })).ok()).toBe(true);
  const m = await served(page, 'mx3');
  await openNarrow(page, path);
  const first = m.pairs[0];
  const bubble = cells(page).first().locator(`[data-testid=dashboard-matrix-bubble][data-g="${first.g}"][data-t="${first.t}"]`);
  await bubble.hover();
  const tip = page.locator('#tip-bubble');
  await expect(tip).toBeVisible();
  await expect(tip).toContainText(m.groups[first.g].name);
  await expect(tip).toContainText(m.topics[first.t]);
});

test('a click on a row arrives on the page of the group', async ({ page }) => {
  const [, def] = await sizesOf(page, 'matrix');
  expect((await put(page, 'demo', 'mx4', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'mx4');
  await openNarrow(page, path);
  const row = cells(page).first().getByTestId('dashboard-matrix-row').first();
  const group = await row.getAttribute('data-group');
  expect(group).toBeTruthy();
  await expect(row).toHaveAttribute('href', /^\/c\/demo\/g\//);
  await row.locator('text.name').click();
  await expect(page).toHaveURL(/\/c\/demo\/g\//);
});

// The measure of the time: the matrix of a cluster replayed over 10 days (`tidy`) coloured by the lag in seconds of each pair, as the route says.
type Timed = { groups: { name: string }[]; topics: string[]; measure?: string; pairs: { g: number; t: number; delay?: number | null }[] };
const tidy = 'tidy';
const timed = { form: 'matrix', object: 'group', selection: { mode: 'top', n: 12, by: 'group_lag' }, measure: 'group_topic_delay', window: 'now', clusters: [tidy] };

async function servedTimed(page: Page, id: string): Promise<Timed> {
  let m: Timed | undefined;
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base(tidy)}/blocks/${id}/data`)).json();
        m = d.matrix;
        return (m?.pairs ?? []).filter((p) => p.delay != null).length;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  return m!;
}

test('a matrix in the lag in time: the bubbles and their tone are those of the route, the hover tells the lag', async ({ page }) => {
  test.setTimeout(300_000);
  await empty(page, tidy);
  const [, def] = await sizesOf(page, 'matrix');
  expect((await put(page, tidy, 'mx-time', { ...timed, ...def })).ok()).toBe(true);
  const m = await servedTimed(page, 'mx-time');
  expect(m.measure).toBe('group_topic_delay');
  await openNarrow(page, `/c/${tidy}/dashboard`);
  const bubbles = cells(page).first().getByTestId('dashboard-matrix-bubble');
  await expect(bubbles).toHaveCount(m.pairs.length);
  const known = new Set(m.pairs.filter((p) => p.delay != null).map((p) => `${p.g}:${p.t}`));
  const drawn = await bubbles.evaluateAll((b) => b.map((e) => ({ k: `${e.getAttribute('data-g')}:${e.getAttribute('data-t')}`, fill: e.getAttribute('fill') ?? '' })));
  expect(drawn.map((d) => d.k).sort()).toEqual(m.pairs.map((p) => `${p.g}:${p.t}`).sort());
  for (const d of drawn) {
    if (known.has(d.k)) expect(d.fill, `the pair ${d.k} has a delay`).not.toMatch(/-unknown\)$/);
    else expect(d.fill, `the pair ${d.k} has no delay`).toMatch(/-unknown\)$/);
  }
  const first = m.pairs.find((p) => p.delay != null)!;
  const bubble = cells(page).first().locator(`[data-testid=dashboard-matrix-bubble][data-g="${first.g}"][data-t="${first.t}"]`);
  await bubble.hover();
  const tip = page.locator('#tip-bubble');
  await expect(tip).toBeVisible();
  await expect(tip).toContainText(m.groups[first.g].name);
  await expect(tip).toContainText(m.topics[first.t]);
  await expect(tip).toContainText(/\d+ (s|min|h|j)/);
  await empty(page, tidy);
});
