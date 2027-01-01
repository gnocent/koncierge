import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, sizesOf, sweep } from './dashboard-fit';

// The form topology of the personal dashboard: the brokers by rack, a frame per rack and a tile per broker. The blocks are written by the real
// route; the counts expected are read in the answer of the API, not written here. No clock, no wait of a fixed length, no order.
const cluster = 'demo';
const path = `/c/${cluster}/dashboard`;
const topology = (measure: string) => ({ form: 'topology', object: 'broker', selection: { mode: 'all' }, measure, window: '24h', clusters: [cluster] });

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

// The block at its default size, put, opened, and the data its route answers.
async function open(page: Page, id: string, measure: string) {
  const [, size] = await sizesOf(page, 'topology');
  expect((await put(page, cluster, id, { ...topology(measure), ...size })).ok()).toBe(true);
  const data = await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json();
  await page.goto(path);
  await expect(cells(page)).toHaveCount(1);
  await expect(cells(page).first().getByTestId('dashboard-topology')).toBeVisible();
  return data as { racks: { name: string }[]; objects: { name: string; group?: string }[] };
}

test('topology: the disk of the brokers draws without overflow at its three sizes', async ({ page }) => {
  test.setTimeout(240_000);
  await sweep(page, 'topology', cluster, 't1', topology('broker_disk'), path);
});

test('topology: a frame per rack and a tile per broker, as the API counts them', async ({ page }) => {
  const data = await open(page, 't2', 'broker_disk');
  expect(data.racks.length).toBeGreaterThan(0);
  const cell = cells(page).first();
  await expect(cell.getByTestId('topology-rack')).toHaveCount(data.racks.length);
  await expect(cell.getByTestId('topology-broker')).toHaveCount(data.objects.length);
});

test('topology: the leaders are drawn too, and the rack says its total', async ({ page }) => {
  const data = await open(page, 't3', 'broker_leaders');
  const cell = cells(page).first();
  await expect(cell.getByTestId('topology-broker')).toHaveCount(data.objects.length);
  await expect(cell.getByTestId('topology-rack').first()).toContainText(/au total|in total/);
});

test('topology: a tile leads to the page of its broker', async ({ page }) => {
  const data = await open(page, 't4', 'broker_disk');
  const id = data.objects[0].name;
  const tile = cells(page).first().locator(`[data-testid="topology-broker"][data-broker="${id}"]`);
  await expect(tile).toHaveAttribute('href', `/c/${cluster}/b/${encodeURIComponent(id)}`);
  await expect(tile).toHaveAttribute('aria-label', new RegExp(`^broker ${id} · `));
  await tile.click();
  await expect(page).toHaveURL(new RegExp(`/c/${cluster}/b/${encodeURIComponent(id)}$`));
});

test('topology: a selection other than all is refused by the route', async ({ page }) => {
  const [, size] = await sizesOf(page, 'topology');
  const res = await put(page, cluster, 't5', { ...topology('broker_disk'), ...size, selection: { mode: 'names', names: ['1'] } });
  expect(res.status()).toBe(400);
});

test('topology: a tile says its measure in the bubble of the application', async ({ page }) => {
  const data = await open(page, 't6', 'broker_leaders');
  const tile = cells(page).first().locator(`[data-testid="topology-broker"][data-broker="${data.objects[0].name}"]`);
  await tile.hover();
  await expect(page.locator('#tip-bubble')).toContainText(/^broker .+ · rack .+ · .+\s: /);
});

test('topology: the value of a tank is centred in its tile, under the id', async ({ page }) => {
  // The size of the block decides the detail of its tiles: the first of the three sizes of the catalogue that draws tanks is the one checked.
  const tanks = cells(page).first().locator('[data-testid="topology-broker"][data-detail="tank"]');
  let found = false;
  for (const size of await sizesOf(page, 'topology')) {
    expect((await put(page, cluster, 't7', { ...topology('broker_leaders'), ...size })).ok()).toBe(true);
    await page.goto(path);
    await expect(cells(page).first().getByTestId('topology-broker').first()).toBeVisible();
    found = (await tanks.count()) > 0;
    if (found) break;
  }
  expect(found, 'one of the sizes of the catalogue draws its tiles as tanks').toBe(true);
  const tank = tanks.first();
  const tile = (await tank.locator('rect.box').boundingBox())!;
  const value = (await tank.getByTestId('topology-tank-value').boundingBox())!;
  expect(Math.abs(value.x + value.width / 2 - (tile.x + tile.width / 2))).toBeLessThan(3);
  expect(Math.abs(value.y + value.height / 2 - (tile.y + tile.height / 2))).toBeLessThan(tile.height / 4 + 10);
});
