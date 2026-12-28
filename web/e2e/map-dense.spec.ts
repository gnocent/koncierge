import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';

// The board of a big cluster: above 14 brokers the screen is a crowd (a field to find a broker), and where the room is
// short a tile is small (its number and its drawing), its figures in the column of the one chosen. `dense` is the
// simulated cluster of 96 brokers (3 racks of 8 machines of 4); the threshold itself is checked on a map of the demo,
// cut to size.
const CROWD_ABOVE = 14;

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

const plan = (page: Page) => page.getByTestId('board-plan');
const tile = (page: Page, id: number) => page.getByTestId(`board-broker-${id}`);
const cells = (page: Page) => page.locator('[data-testid^="board-broker-"]');
const fullCells = (page: Page) => cells(page).filter({ hasText: /broker \d/ });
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

test('a cluster of 96 brokers has small tiles: by rack and machine, the figures in the column of the one chosen', async ({ page }) => {
  test.setTimeout(90_000); // 30 s, and the end of the scenario that is replayed at the start of the server
  const racks = await whole(page);
  const machines = racks.flatMap((r) => r.machines);
  const brokers = machines.flatMap((m) => m.brokers);
  expect(brokers).toHaveLength(96);
  expect(machines).toHaveLength(24);

  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/dense');
  await expect(plan(page)).toBeVisible();

  // A tile each, four to a machine, and no other drawing.
  await expect(cells(page)).toHaveCount(96);
  await expect(fullCells(page)).toHaveCount(0);
  await expect(page.locator('[data-testid^="board-machine-"]')).toHaveCount(24);
  await expect(page.locator('[data-testid^="board-rack-"]:not([data-testid^="board-rack-pick-"])')).toHaveCount(3);
  for (const m of machines) await expect(page.locator(`[data-testid^="board-broker-"][data-machine="${m.name}"]`)).toHaveCount(4);
  await expect(page.getByTestId('board-find')).toBeVisible();

  // A small tile is its number and its drawing, without the words and figures of a full one.
  await expect(tile(page, brokers[0].id)).toContainText(String(brokers[0].id));
  await expect(tile(page, brokers[0].id)).not.toContainText(/leaders|\/s/);

  // The whole board holds in the width.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: 'test-results/map/dense-1280.png' });

  // The figures are in the column, and it leads to the broker.
  const last = brokers[brokers.length - 1];
  await tile(page, last.id).click();
  await expect(page.getByTestId('board-chosen')).toContainText(`broker ${last.id}`);
  await expect(page.getByTestId('board-open')).toBeVisible();
  await expect(page.getByTestId('side-panel')).toContainText(/Leaders \/ réplicas\s*\d[\d\s]*\/\s*\d/);
  await page.getByTestId('board-open').click();
  await expect(page).toHaveURL(new RegExp(`/c/dense/b/${last.id}$`));
});

test('a rack or a machine asked for by name draws its own brokers, a machine in full, whatever the size of the cluster', async ({ page }) => {
  test.setTimeout(90_000); // 30 s, and the end of the scenario that is replayed at the start of the server
  const [rack] = await whole(page);
  const [machine] = rack.machines;
  await page.goto(`/c/dense/rack/${rack.name}`);
  await expect(plan(page)).toBeVisible();
  await expect(cells(page)).toHaveCount(rack.machines.length * 4);
  await expect(tile(page, machine.brokers[0].id)).toContainText(String(machine.brokers[0].id));

  await page.goto(`/c/dense/m/${machine.name}`);
  await expect(cells(page)).toHaveCount(4);
  await expect(fullCells(page)).toHaveCount(4);
  // The stop of a broker is played from the column of the one chosen.
  await tile(page, machine.brokers[0].id).click();
  await expect(page.getByTestId('board-simulate')).toHaveCount(1);
});

test(`the board is a crowd above ${CROWD_ABOVE} brokers, not at ${CROWD_ABOVE}`, async ({ page }) => {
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
  await page.route('**/api/v1/clusters/demo/map*', sized(CROWD_ABOVE));
  await page.goto('/c/demo');
  await expect(cells(page)).toHaveCount(CROWD_ABOVE);
  await expect(page.getByTestId('board-find')).toHaveCount(0);

  await page.unroute('**/api/v1/clusters/demo/map*');
  await page.route('**/api/v1/clusters/demo/map*', sized(CROWD_ABOVE + 1));
  await page.goto('/c/demo');
  await expect(cells(page)).toHaveCount(CROWD_ABOVE + 1);
  await expect(page.getByTestId('board-find')).toBeVisible();
});
