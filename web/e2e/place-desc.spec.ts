import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Description of a rack and of a machine (0.41, lot 3): what the loss would cost ("S'il tombe"), then its machines (rack) or its disks
// (machine). `demo` has no agent, `agents` has, `dense` has racks of 8 machines, `racine` loses a rack after the start.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; lost: boolean; machines: { name: string; brokers: { id: number }[] }[] }[] };
type Exposure = { leaders_moved: number; under_min_isr: number; offline: number; topics: unknown[] | null; topics_total: number };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const isExposure = (url: string) => new URL(url).pathname.endsWith('/exposure');
const countExposure = (page: Page) => {
  const seen = { n: 0 };
  page.on('request', (r) => { if (isExposure(r.url())) seen.n++; });
  return seen;
};
const MAX_ROWS = 8;

test('a rack of demo: the four figures are there without a click, the first three are those of the answer', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const answer = page.waitForResponse((r) => isExposure(r.url()) && r.ok());
  await page.goto(`/c/demo/rack/${rack}`);
  const e = (await (await answer).json()) as Exposure;
  const digits = (id: string) => page.getByTestId(id).locator('b');
  await expect(digits('place-loss-leaders')).toHaveText(String(e.leaders_moved), { useInnerText: true });
  await expect(page.getByTestId('place-loss-leaders')).toContainText(/\d/);
  await expect(page.getByTestId('place-loss-min-isr')).toBeVisible();
  await expect(page.getByTestId('place-loss-offline')).toBeVisible();
  await expect(page.getByTestId('place-loss-groups')).toBeVisible();
  const read = async (id: string) => Number(((await digits(id).innerText()) || '').replace(/[^\d]/g, ''));
  expect(await read('place-loss-leaders')).toBe(e.leaders_moved);
  expect(await read('place-loss-min-isr')).toBe(e.under_min_isr);
  expect(await read('place-loss-offline')).toBe(e.offline);
});

test('the treemap of the topics has one block per topic of the answer, plus the others; none touched says so', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const answer = page.waitForResponse((r) => isExposure(r.url()) && r.ok());
  await page.goto(`/c/demo/rack/${rack}`);
  const e = (await (await answer).json()) as Exposure;
  const topics = e.topics ?? [];
  if (!topics.length) {
    await expect(page.getByTestId('place-loss-topics-empty')).toBeVisible();
    await expect(page.getByTestId('place-loss-topics')).toHaveCount(0);
    return;
  }
  const others = e.topics_total > topics.length ? 1 : 0;
  await expect(page.getByTestId('place-loss-topics')).toBeVisible();
  await expect(page.getByTestId('place-loss-map').locator('a.tile')).toHaveCount(topics.length + others);
});

test('Simulate puts the simulation in the address and in the column, and asks the exposure once more, not twice', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const seen = countExposure(page);
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('place-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(1);
  const sim = page.waitForResponse((r) => isExposure(r.url()) && r.ok());
  await page.getByTestId('place-loss-sim').click();
  await expect(page).toHaveURL(/sim=/);
  await expect(page.getByTestId('sim-panel')).toBeVisible();
  await sim;
  await expect(page.getByTestId('place-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(2);
});

test('the machines of a rack of demo: one row per machine of the map', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0];
  await page.goto(`/c/demo/rack/${rack.name}`);
  await expect(page.getByTestId('place-machines')).toBeVisible();
  await expect(page.getByTestId('place-machine-row')).toHaveCount(Math.min(MAX_ROWS, rack.machines.length));
  if (rack.machines.length > MAX_ROWS) await expect(page.getByTestId('place-machines-rest')).toBeVisible();
  else await expect(page.getByTestId('place-machines-rest')).toHaveCount(0);
});

test('a machine with agents: a row per file system, the fullest one marked', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/agents/m/${machine}`);
  await expect(page.getByTestId('place-disks')).toBeVisible();
  await expect(page.getByTestId('place-disk-row').first()).toBeVisible();
  expect(await page.getByTestId('place-disk-row').count()).toBeGreaterThanOrEqual(1);
  await expect(page.getByTestId('place-disks-fullest')).toHaveCount(1);
  await expect(page.getByTestId('place-disks-no-agent')).toHaveCount(0);
});

test('a machine of demo: a row per broker, and the sentence that there is no agent', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0];
  await page.goto(`/c/demo/m/${machine.name}`);
  await expect(page.getByTestId('place-disks')).toBeVisible();
  await expect(page.getByTestId('place-disks-no-agent')).toBeVisible();
  await expect(page.getByTestId('place-disk-row')).toHaveCount(machine.brokers.length);
  await expect(page.getByTestId('place-disks-fullest')).toHaveCount(0);
});

test.describe('racine', () => {
  test('a lost rack says so and asks no exposure', async ({ page }) => {
    test.setTimeout(240_000);
    // `racine` loses its rack 60 s after the start.
    await expect.poll(async () => (await mapOf(page, 'racine')).racks.some((r) => r.lost), { timeout: 180_000 }).toBe(true);
    const lost = (await mapOf(page, 'racine')).racks.find((r) => r.lost)!.name;
    const seen = countExposure(page);
    await page.goto(`/c/racine/rack/${lost}`);
    await expect(page.getByTestId('place-loss-lost')).toBeVisible();
    await expect(page.getByTestId('place-loss-leaders')).toHaveCount(0);
    expect(seen.n).toBe(0);
  });
});

test('a rack of dense: eight machines, and a mention of the others when it has more', async ({ page }) => {
  const rack = (await mapOf(page, 'dense')).racks[0];
  await page.goto(`/c/dense/rack/${rack.name}`);
  await expect(page.getByTestId('place-machines')).toBeVisible();
  await expect(page.getByTestId('place-machine-row')).toHaveCount(MAX_ROWS);
  if (rack.machines.length > MAX_ROWS) await expect(page.getByTestId('place-machines-rest')).toBeVisible();
});

test('one exposure at the opening, none when going Description, Activity, Description', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const seen = countExposure(page);
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('place-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(1);
  await page.getByTestId('rack-pane-activity').click();
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-loss')).toHaveCount(0);
  await page.getByTestId('rack-pane-map').click();
  await expect(page.getByTestId('place-loss-leaders')).toBeVisible();
  expect(seen.n).toBe(1);
});

test('1280 x 800: the four figures of a rack of demo are in the first screen', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('place-loss-leaders')).toBeVisible();
  const box = (await page.getByTestId('place-loss-leaders').boundingBox())!;
  console.log(`bottom of the four figures: ${Math.round(box.y + box.height)} px`);
  expect(box.y + box.height).toBeLessThanOrEqual(800);
});

test('no horizontal overflow at 1280 px, on a rack and on a machine', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const map = await mapOf(page, 'demo');
  await page.goto(`/c/demo/rack/${map.racks[0].name}`);
  await expect(page.getByTestId('place-machine-row').first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.goto(`/c/demo/m/${map.racks.flatMap((r) => r.machines)[0].name}`);
  await expect(page.getByTestId('place-disk-row').first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
