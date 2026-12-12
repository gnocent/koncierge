import { test, expect, type Page, type Route } from '@playwright/test';
import { login, tile } from './helpers';
import { openBroker } from './physique-helpers';

// The dense map: above 64 brokers a line a machine, a cell a broker, its figures in
// the tooltip. `dense` is the simulated cluster of 96 brokers (3 racks of 8
// machines of 4); the threshold itself is checked on a map of the demo, cut to size.
const DENSE_ABOVE = 64;

interface Broker {
  id: number;
  lost?: boolean;
}
interface Machine {
  name: string;
  lost?: boolean;
  brokers: Broker[];
}
interface Rack {
  name: string;
  machines: Machine[];
}

const map = (page: Page) => page.getByTestId('cluster-map');
const cells = (page: Page) => page.locator('[data-testid^="map-broker-"]');
const denseCells = (page: Page) => page.locator('[data-testid^="map-broker-"].dense');
const racksOf = async (page: Page, cluster: string): Promise<Rack[]> => (await (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json()).racks ?? [];

test.beforeEach(async ({ page }) => {
  await login(page);
});

/**
 * The racks of `dense` once its scenario is over: it is replayed at the start of the
 * server, a machine is lost, then back, and the map is read when the three racks are whole.
 */
async function whole(page: Page): Promise<Rack[]> {
  const state = async () => {
    const racks = await racksOf(page, 'dense');
    return `${racks.length} racks, ${racks.flatMap((r) => r.machines).filter((m) => m.lost).length} machines lost`;
  };
  await expect.poll(state, { timeout: 60_000, intervals: [1000] }).toBe('3 racks, 0 machines lost');
  return racksOf(page, 'dense');
}

test('a cluster of 96 brokers has the dense map: a line a machine, a cell a broker, the figures in the tooltip', async ({ page }) => {
  test.setTimeout(90_000); // 30 s, and the end of the scenario that is replayed at the start of the server
  const racks = await whole(page);
  const machines = racks.flatMap((r) => r.machines);
  const brokers = machines.flatMap((m) => m.brokers);
  expect(brokers).toHaveLength(96);
  expect(machines).toHaveLength(24);

  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/dense');
  await expect(map(page)).toBeVisible();

  // A cell each, in a line a machine, and no other drawing.
  await expect(cells(page)).toHaveCount(96);
  await expect(denseCells(page)).toHaveCount(96);
  await expect(page.locator('[data-testid^="map-machine-"]')).toHaveCount(24);
  await expect(page.locator('[data-testid^="map-rack-"]')).toHaveCount(3);
  for (const m of machines) await expect(page.getByTestId(`map-machine-${m.name}`).locator('[data-testid^="map-broker-"]')).toHaveCount(4);
  await expect(page.locator('[data-testid^="sim-broker-"]')).toHaveCount(0);

  // A cell holds no number and no figure (the diamond of the quorum leader is a mark), and stays a cell.
  const texts = await cells(page).evaluateAll((els) => els.map((e) => (e.textContent ?? '').trim()));
  expect(texts.filter((s) => s !== '' && s !== '◆')).toEqual([]);
  const box = (await tile(page, brokers[0].id).boundingBox())!;
  expect(box.height).toBeLessThan(26);
  expect(box.width).toBeGreaterThan(30);
  expect(box.width).toBeLessThanOrEqual(100);

  // The whole map holds in the width, the machines one under the other.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await expect(map(page).getByRole('note')).toHaveAttribute('aria-label', /Carte dense \(plus de 64 brokers\)/);
  await page.screenshot({ path: 'test-results/map/dense-1280.png' });

  // The numbers are in the tooltip, and the cell leads to the broker.
  const last = brokers[brokers.length - 1];
  await tile(page, last.id).locator('a.body').hover();
  await expect(page.locator('#tip-bubble')).toContainText(`Broker ${last.id} sur`);
  await expect(page.locator('#tip-bubble')).toContainText('leaders');
  // Since the v34 a click on a blade opens its sheet in the column; « Ouvrir » of the sheet leads to the broker.
  await openBroker(page, last.id);
  await expect(page).toHaveURL(new RegExp(`/c/dense/b/${last.id}$`));
});

test('a rack or a machine asked for by name keeps the detailed tiles, whatever the size of the cluster', async ({ page }) => {
  test.setTimeout(90_000); // 30 s, and the end of the scenario that is replayed at the start of the server
  const [rack] = await whole(page);
  const [machine] = rack.machines;
  await page.goto(`/c/dense/rack/${rack.name}`);
  await expect(map(page)).toBeVisible();
  await expect(cells(page)).toHaveCount(rack.machines.length * 4);
  await expect(denseCells(page)).toHaveCount(0);
  await expect(tile(page, machine.brokers[0].id)).toContainText(String(machine.brokers[0].id));
  await expect(page.locator(`[data-testid="sim-broker-${machine.brokers[0].id}"]`)).toHaveCount(1);

  await page.goto(`/c/dense/m/${machine.name}`);
  await expect(cells(page)).toHaveCount(4);
  await expect(denseCells(page)).toHaveCount(0);
});

test(`the map turns dense above ${DENSE_ABOVE} brokers, not at ${DENSE_ABOVE}`, async ({ page }) => {
  // The map of the demo, cut or grown to the number of brokers asked for.
  const sized = (n: number) => async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    const machines: Machine[] = body.racks.flatMap((d: Rack) => d.machines);
    const template = machines[0].brokers[0];
    for (const m of machines) m.brokers = [];
    for (let i = 0; i < n; i++) machines[i % machines.length].brokers.push({ ...template, id: i + 1, lost: false });
    for (const m of machines) m.lost = false;
    for (const d of body.racks) d.lost = false;
    await route.fulfill({ response: res, json: body });
  };
  await page.route('**/api/v1/clusters/demo/map*', sized(DENSE_ABOVE));
  await page.goto('/c/demo');
  await expect(cells(page)).toHaveCount(DENSE_ABOVE);
  await expect(denseCells(page)).toHaveCount(0);

  await page.unroute('**/api/v1/clusters/demo/map*');
  await page.route('**/api/v1/clusters/demo/map*', sized(DENSE_ABOVE + 1));
  await page.goto('/c/demo');
  await expect(cells(page)).toHaveCount(DENSE_ABOVE + 1);
  await expect(denseCells(page)).toHaveCount(DENSE_ABOVE + 1);
});
