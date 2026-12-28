import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The head of a rack and of a machine: its title, the verdict and the figures of each pane, the state of the object in the pill, and what
// is read at the opening. `demo` has no agent, `agents` has, `dense` has 96 brokers.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; machines: { name: string; brokers: { id: number }[] }[] }[] };
type Issues = { items: { focus: { rack?: string; machine?: string; brokers?: number[] } }[] };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const FIGURES = ['part', 'written', 'copies', 'broker'];

test('a rack of demo: the title, the verdict, four figures, a number for what is written and for what its disks hold', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.locator('h1')).toContainText(rack);
  await expect(page.getByTestId('through-top-verdict')).toBeVisible();
  for (const k of FIGURES) await expect(page.getByTestId(`through-${k}`)).toBeVisible();
  await expect(page.getByTestId('through-written')).toContainText(/\d.*\/s/);
  await expect(page.getByTestId('frieze-disk')).toContainText(/\d ?(o|Kio|Mio|Gio|Tio|B|KiB|MiB|GiB|TiB)\b/);
});

test('the pill of a rack is its own: a rack that no problem touches is ok, whatever the cluster says', async ({ page }) => {
  const [map, issues] = await Promise.all([mapOf(page, 'demo'), page.request.get('/api/v1/clusters/demo/issues').then((r) => r.json() as Promise<Issues>)]);
  const named = new Set<string>();
  const brokers = new Set<number>();
  for (const i of issues.items) {
    if (i.focus.rack) named.add(i.focus.rack);
    if (i.focus.machine) named.add(i.focus.machine);
    for (const b of i.focus.brokers ?? []) brokers.add(b);
  }
  const quiet = map.racks.find((r) => !named.has(r.name) && !r.machines.some((m) => named.has(m.name) || m.brokers.some((b) => brokers.has(b.id))));
  test.skip(!quiet, 'every rack of demo is touched by a problem');
  await page.goto('/c/demo');
  const home = page.getByTestId('state-pill');
  await expect(home).toBeVisible();
  await page.goto(`/c/demo/rack/${quiet!.name}`);
  await expect(page.getByTestId('board-plan')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  // The pill of the home of a cluster with problems is not the one of this rack.
  if (issues.items.length) await expect(page.getByTestId('state-pill')).not.toHaveText(/point/);
});

test('a machine with agents: the CPU and the memory in the figures of Health', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/agents/m/${machine}?pane=health`);
  await expect(page.getByTestId('machine-health-load')).toContainText(/\d ?%.*\d ?%/);
  await expect(page.getByTestId('machine-health-load')).toContainText(/proc\. et mémoire|CPU/);
});

test('a machine of demo says that it has no agent in Health, and the column of its Activity gives the leaders', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('through-detail')).toContainText(/leaders/i);
  await page.getByTestId('machine-pane-health').click();
  await expect(page.getByTestId('machine-health-none')).toContainText(/agent|pas collectés|not collected/i);
});

test('an unknown rack has neither identity nor band', async ({ page }) => {
  await page.goto('/c/demo/rack/rack-qui-nexiste-pas');
  await expect(page.getByText(/rack-qui-nexiste-pas/).first()).toBeVisible();
  await expect(page.getByTestId('through-top')).toHaveCount(0);
  await expect(page.getByTestId('summary-band')).toHaveCount(0);
});

test('1280 px: no horizontal overflow, and the map starts high on a rack of demo and of dense', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  for (const cluster of ['demo', 'dense']) {
    const rack = (await mapOf(page, cluster)).racks[0].name;
    await page.goto(`/c/${cluster}/rack/${rack}`);
    await expect(page.getByTestId('summary-band')).toBeVisible();
    await expect(page.getByTestId('summary-produced')).toContainText(/\d/);
    expect(await noOverflow(page)).toBe(true);
    const top = (await page.getByTestId('board-plan').boundingBox())!.y;
    console.log(`map top ${cluster}: ${Math.round(top)} px`);
    expect(top).toBeLessThan(420);
  }
});

const countGrids = (page: Page) => {
  const seen = { n: 0 };
  page.on('request', (r) => { if (new URL(r.url()).pathname.endsWith('/grid')) seen.n++; });
  return seen;
};

test('the opening reads a bounded number of grids, and changing the pane of a machine reads no more', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  const seen = countGrids(page);
  await page.goto(`/c/agents/m/${machine}?pane=activity`);
  await expect(page.getByTestId('through-written')).toContainText(/\d/);
  await expect(page.getByTestId('frieze-disks')).toBeVisible();
  console.log(`grids at the opening of a machine of agents: ${seen.n}`);
  // The panes of the machine are reached by their tabs (no reload of the page).
  const before = seen.n;
  expect(before).toBeGreaterThan(0);
  await page.getByTestId('machine-pane-health').click();
  await expect(page.getByTestId('machine-health-load')).toBeVisible();
  const health = seen.n;
  await page.getByTestId('machine-pane-activity').click();
  await expect(page.getByTestId('frieze-disks')).toBeVisible();
  // The health pane reads its own curves; coming back, the Activity asks no more than at the opening.
  expect(seen.n - health).toBeLessThanOrEqual(before);
});

test('the number of grids at the opening of a rack of demo and of agents', async ({ page }) => {
  for (const cluster of ['demo', 'agents']) {
    const rack = (await mapOf(page, cluster)).racks[0].name;
    const seen = countGrids(page);
    await page.goto(`/c/${cluster}/rack/${rack}?pane=activity`);
    await expect(page.getByTestId('through-written')).toContainText(/\d/);
    await expect(page.getByTestId('frieze-disk')).toBeVisible();
    console.log(`grids at the opening of a rack of ${cluster}: ${seen.n}`);
  }
});
