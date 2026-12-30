import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Description of a rack and of a machine: what its stop would cost ("S'il s'arrête"), and the drawing of its machines (rack) or of
// its disks (machine). `demo` has no agent, `agents` has, `dense` has racks of 8 machines, `racine` loses a rack after the start.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; lost: boolean; machines: { name: string; brokers: { id: number }[] }[] }[] };
type Exposure = { leaders_moved: number; under_min_isr: number; offline: number; topics: unknown[] | null; topics_total: number };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
// The exposure of one place (the column, a stop played); `scope=all` is the reading of the map.
const isExposure = (url: string) => new URL(url).pathname.endsWith('/exposure') && new URL(url).searchParams.has('name');
const digits = async (page: Page, id: string) => Number((await page.getByTestId(id).innerText()).replace(/[^\d]/g, ''));
const machineBoxes = (page: Page) => page.locator('[data-testid^="board-machine-"]:not([data-testid="board-machine-panel"]):not([data-testid^="board-machine-stop-"])');
const diskRows = (page: Page) => page.locator('[data-testid^="board-disks-"] a');
const countExposure = (page: Page) => {
  const seen = { n: 0 };
  page.on('request', (r) => { if (isExposure(r.url())) seen.n++; });
  return seen;
};
const MAX_ROWS = 5;

test('a rack of demo: what its stop would cost is there without a click, as the answer says it', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const answer = page.waitForResponse((r) => isExposure(r.url()) && r.ok());
  await page.goto(`/c/demo/rack/${rack}`);
  const e = (await (await answer).json()) as Exposure & { offline_added: number; under_min_isr_added: number };
  await expect(page.getByTestId('board-loss-leaders')).toContainText(/\d/);
  expect(await digits(page, 'board-loss-leaders')).toBe(e.leaders_moved);
  // What the stop adds: what is lost already is not counted again, and nothing added is said in words.
  for (const [id, added] of [['board-loss-read', e.offline_added], ['board-loss-write', e.under_min_isr_added]] as const) {
    await expect(page.getByTestId(id)).toBeVisible();
    if (added) expect(await digits(page, id)).toBe(added);
    else await expect(page.getByTestId(id)).not.toHaveClass(/bad/);
  }
  await expect(page.getByTestId('board-groups')).toContainText(/\d/);
});

test('the topics touched: the first five of the answer, then all of them on a click; none touched draws no list', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const answer = page.waitForResponse((r) => isExposure(r.url()) && r.ok());
  await page.goto(`/c/demo/rack/${rack}`);
  const e = (await (await answer).json()) as Exposure & { offline_added: number; under_min_isr_added: number; topics: { offline_added: number; under_min_isr_added: number; under_replicated: number }[] | null };
  await expect(page.getByTestId('board-loss')).toBeVisible();
  const hurt = e.offline_added > 0 || e.under_min_isr_added > 0;
  const hit = (e.topics ?? []).filter((x) => (hurt ? x.offline_added + x.under_min_isr_added : x.under_replicated) > 0).length;
  const rows = page.getByTestId('board-touched').locator('li');
  if (!hit) {
    await expect(page.getByTestId('board-touched')).toHaveCount(0);
    return;
  }
  await expect(rows).toHaveCount(Math.min(MAX_ROWS, hit));
  if (hit <= MAX_ROWS) return;
  await page.getByTestId('board-touched-more').click();
  await expect(rows).toHaveCount(hit);
});

test('Simulate puts the simulation in the address and in the column, and asks the exposure once more, not twice', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const seen = countExposure(page);
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('board-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(1);
  const sim = page.waitForResponse((r) => isExposure(r.url()) && r.ok());
  await page.getByTestId('sim-this').click();
  await expect(page).toHaveURL(/sim=/);
  await expect(page.getByTestId('sim-panel')).toBeVisible();
  await sim;
  await expect(page.getByTestId('sim-verdict')).toBeVisible();
  expect(seen.n).toBe(2);
});

test('the machines of a rack of demo: one box per machine of the map', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0];
  await page.goto(`/c/demo/rack/${rack.name}`);
  await expect(page.getByTestId('board-plan')).toBeVisible();
  await expect(machineBoxes(page)).toHaveCount(rack.machines.length);
  for (const m of rack.machines) await expect(page.getByTestId(`board-machine-${m.name}`)).toBeVisible();
});

test('a machine with agents: a disk per file system, the fullest one marked', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0];
  await page.goto(`/c/agents/m/${machine.name}`);
  for (const b of machine.brokers) await expect(page.getByTestId(`board-disks-${b.id}`)).toBeVisible();
  await expect(page.locator('[data-testid^="board-disks-"] a[aria-label*="le plus plein"], [data-testid^="board-disks-"] a[aria-label*="fullest"]')).toHaveCount(1);
  await expect(page.getByTestId('board-machine-panel')).not.toContainText(/sans agent|no agent/);
  // The mount points that no broker draws: `/`, `/var` and `/var/log` of the simulator.
  await expect(page.getByTestId('board-machine-mount')).toHaveCount(3);
});

test('a machine of demo: a disk per broker, and the word that there is no agent', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0];
  await page.goto(`/c/demo/m/${machine.name}`);
  await expect(page.getByTestId('board-machine-panel')).toContainText(/sans agent|no agent/);
  await expect(diskRows(page)).toHaveCount(machine.brokers.length);
  // Without an agent, no mount point of the machine is drawn: only the log directories Kafka gives.
  await expect(page.getByTestId('board-machine-mount')).toHaveCount(0);
});

test.describe('racine', () => {
  test('a lost rack says so and asks no exposure', async ({ page }) => {
    test.setTimeout(240_000);
    // `racine` loses its rack 60 s after the start.
    await expect.poll(async () => (await mapOf(page, 'racine')).racks.some((r) => r.lost), { timeout: 180_000 }).toBe(true);
    const lost = (await mapOf(page, 'racine')).racks.find((r) => r.lost)!.name;
    const seen = countExposure(page);
    await page.goto(`/c/racine/rack/${lost}`);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('summary-band')).toContainText(/éteint|\boff\b|down/i);
    await expect(page.getByTestId('board-aside')).toBeVisible();
    await expect(page.getByTestId('board-loss')).toHaveCount(0);
    expect(seen.n).toBe(0);
  });
});

test('a rack of dense: every machine is drawn, none left to a mention of the others', async ({ page }) => {
  const rack = (await mapOf(page, 'dense')).racks[0];
  await page.goto(`/c/dense/rack/${rack.name}`);
  await expect(page.getByTestId('board-plan')).toBeVisible();
  expect(rack.machines.length).toBeGreaterThanOrEqual(8);
  await expect(machineBoxes(page)).toHaveCount(rack.machines.length);
});

test('one exposure at the opening, none when going Description, Activity, Description', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const seen = countExposure(page);
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('board-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(1);
  await page.getByTestId('rack-pane-activity').click();
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  await expect(page.getByTestId('board-card')).toHaveCount(0);
  await page.getByTestId('rack-pane-map').click();
  await expect(page.getByTestId('board-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(1);
});

test('1280 x 800: what the stop of a rack of demo would cost is in the first screen', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('board-loss-leaders')).toBeVisible();
  for (const id of ['board-loss', 'board-groups']) {
    await expect(page.getByTestId(id)).toBeVisible();
    const box = (await page.getByTestId(id).boundingBox())!;
    expect(box.y + box.height).toBeLessThanOrEqual(800);
  }
});

test('no horizontal overflow at 1280 px, on a rack and on a machine', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const map = await mapOf(page, 'demo');
  await page.goto(`/c/demo/rack/${map.racks[0].name}`);
  await expect(machineBoxes(page).first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.goto(`/c/demo/m/${map.racks.flatMap((r) => r.machines)[0].name}`);
  await expect(diskRows(page).first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
