import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, sweep } from './dashboard-fit';

// The form multiples (one small curve per object): the brokers of the simulated cluster `demo` drawn at the three sizes without overflow,
// one frame per rack, the scale said in the legend and a tile that leads to the page of its object. The numbers are read from the API, not written here.
const block = { form: 'multiples', object: 'broker', selection: { mode: 'all' }, measure: 'broker_in', window: '24h', clusters: ['demo'] };
type Obj = { name: string; group?: string; points?: unknown[] };
type Answer = { objects: Obj[]; more: number };

const answer = async (page: Page, id: string): Promise<Answer> => (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
// A series has to have drawn a few points before the tiles have a curve to show.
const ready = (id: string) => async () => {
  await expect
    .poll(async () => (await answer(page0(), id)).objects.some((o) => (o.points?.length ?? 0) > 1), { timeout: 90_000, intervals: [2000] })
    .toBe(true);
};
let current: Page;
const page0 = () => current;

test.beforeEach(async ({ page }) => {
  current = page;
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

test('fits: the small curves of the brokers at their three sizes, nothing overflows', async ({ page }) => {
  test.setTimeout(300_000);
  expect((await put(page, 'demo', 'm1', block)).ok()).toBe(true);
  await ready('m1')();
  await sweep(page, 'multiples', 'demo', 'm1', block, '/c/demo/dashboard');
});

test('6 x 3: one frame per rack and one tile per broker', async ({ page }) => {
  expect((await put(page, 'demo', 'm2', { ...block, w: 6, h: 3 })).ok()).toBe(true);
  await ready('m2')();
  const a = await answer(page, 'm2');
  const racks = a.objects.reduce<string[]>((out, o) => (out[out.length - 1] === (o.group ?? '') ? out : [...out, o.group ?? '']), []);
  expect(racks.length, 'the brokers of the cluster demo stand in several racks').toBeGreaterThan(1);
  await page.goto('/c/demo/dashboard');
  const cell = cells(page).first();
  await expect(cell.getByTestId('multiples-frame')).toHaveCount(racks.length);
  await expect(cell.getByTestId('multiples-tile')).toHaveCount(a.objects.length);
  await expect(cell.getByTestId('multiples-more')).toHaveCount(a.more > 0 ? 1 : 0);
});

test('the legend says the common scale, or the own scale of each tile', async ({ page }) => {
  expect((await put(page, 'demo', 'm3', block)).ok()).toBe(true);
  await ready('m3')();
  await page.goto('/c/demo/dashboard');
  const legend = cells(page).first().getByTestId('multiples-legend');
  await expect(legend).toContainText('même échelle');
  expect((await put(page, 'demo', 'm3', { ...block, scale: 'own' })).ok()).toBe(true);
  await page.goto('/c/demo/dashboard');
  await expect(legend).toContainText('échelle propre à chaque vignette');
});

test('a tile leads to the page of its broker', async ({ page }) => {
  expect((await put(page, 'demo', 'm4', { ...block, w: 6, h: 3 })).ok()).toBe(true);
  await ready('m4')();
  await page.goto('/c/demo/dashboard');
  const tile = cells(page).first().getByTestId('multiples-tile').first();
  const name = await tile.getAttribute('data-object');
  expect(name).toBeTruthy();
  await tile.click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/${encodeURIComponent(name as string)}$`));
});

test('a tile with a curve names its measure and the time of the point in the bubble', async ({ page }) => {
  expect((await put(page, 'demo', 'm5', { ...block, w: 6, h: 3 })).ok()).toBe(true);
  await ready('m5')();
  await page.goto('/c/demo/dashboard');
  const tile = cells(page).first().getByTestId('multiples-tile').first();
  const box = (await tile.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  // With a point read, the bubble says its date, then the broker, the measure and the value.
  await expect(page.getByTestId('readout')).toContainText(/\d{1,2}:\d{2}.* · entrée\s*[\d,. ]+/);
  await expect(tile.locator('.rd')).toHaveCount(1);
});
