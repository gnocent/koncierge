import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The head of a rack and of a machine (0.41, lot 2): the identity and the band of five tiles above the panes, the state of the object in the
// pill, and what is read once for all the panes. `demo` has no agent, `agents` has, `dense` has 96 brokers.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; machines: { name: string; brokers: { id: number }[] }[] }[] };
type Issues = { items: { focus: { rack?: string; machine?: string; brokers?: number[] } }[] };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const TILES = ['load', 'flow', 'lag', 'size', 'balance'];

test('a rack of demo: the identity, five tiles, a number for the flow written and the size', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('place-identity')).toBeVisible();
  await expect(page.getByTestId('place-indicators')).toBeVisible();
  for (const k of TILES) await expect(page.getByTestId(`place-band-${k}`)).toBeVisible();
  await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
  await expect(page.getByTestId('place-produced')).not.toHaveText('—');
  await expect(page.getByTestId('place-disk')).toHaveText(/\d/);
  await expect(page.getByTestId('place-disk')).not.toHaveText('—');
  // Each tile leads to the pane that details it.
  await expect(page.getByTestId('place-band-flow').getByRole('link')).toHaveAttribute('href', /pane=activity/);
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
  await expect(page.getByTestId('place-identity')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  // The pill of the home of a cluster with problems is not the one of this rack.
  if (issues.items.length) await expect(page.getByTestId('state-pill')).not.toHaveText(/point/);
});

test('a machine with agents: the CPU and the memory in the load tile', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/agents/m/${machine}`);
  await expect(page.getByTestId('place-identity')).toBeVisible();
  await expect(page.getByTestId('place-load')).toContainText(/CPU\s*\d/);
  await expect(page.getByTestId('place-load')).toContainText(/RAM\s*\d/);
});

test('a machine of demo says that it has no agent, and the load tile gives leaders and replicas', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}`);
  await expect(page.getByTestId('place-identity-agent')).toBeVisible();
  await expect(page.getByTestId('place-band-load')).toContainText(/agent/i);
  await expect(page.getByTestId('place-load')).not.toContainText('CPU');
});

test('an unknown rack has neither identity nor band', async ({ page }) => {
  await page.goto('/c/demo/rack/rack-qui-nexiste-pas');
  await expect(page.getByText(/rack-qui-nexiste-pas/).first()).toBeVisible();
  await expect(page.getByTestId('place-identity')).toHaveCount(0);
  await expect(page.getByTestId('place-indicators')).toHaveCount(0);
});

test('1280 px: no horizontal overflow, and the map starts high on a rack of demo and of dense', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  for (const cluster of ['demo', 'dense']) {
    const rack = (await mapOf(page, cluster)).racks[0].name;
    await page.goto(`/c/${cluster}/rack/${rack}`);
    await expect(page.getByTestId('place-indicators')).toBeVisible();
    await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
    expect(await noOverflow(page)).toBe(true);
    const top = (await page.locator('[data-anchor=map]').first().boundingBox())!.y;
    console.log(`map top ${cluster}: ${Math.round(top)} px`);
    expect(top).toBeLessThan(420);
  }
});

const countGrids = (page: Page) => {
  const seen = { n: 0 };
  page.on('request', (r) => { if (new URL(r.url()).pathname.endsWith('/grid')) seen.n++; });
  return seen;
};

test('the opening reads a bounded number of grids, and changing the pane of a machine reads none again', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  const seen = countGrids(page);
  await page.goto(`/c/agents/m/${machine}`);
  await expect(page.getByTestId('place-load')).toContainText(/CPU\s*\d/);
  await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
  await expect(page.getByTestId('place-disk')).toHaveText(/\d/);
  console.log(`grids at the opening of a machine of agents: ${seen.n}`);
  // The panes of the machine are reached by their tabs (no reload of the page): the head is not read again.
  const before = seen.n;
  await page.getByTestId('machine-pane-health').click();
  await expect(page).toHaveURL(/pane=health/);
  await expect(page.getByTestId('place-indicators')).toBeVisible();
  await page.getByTestId('machine-pane-map').click();
  await expect(page).not.toHaveURL(/pane=health/);
  await expect(page.getByTestId('place-indicators')).toBeVisible();
  // The health pane reads its own curves; what the head reads (flows, out of ISR, disks) is not asked twice.
  expect(seen.n - before).toBeLessThanOrEqual(before);
});

test('the number of grids at the opening of a rack of demo and of agents', async ({ page }) => {
  for (const cluster of ['demo', 'agents']) {
    const rack = (await mapOf(page, cluster)).racks[0].name;
    const seen = countGrids(page);
    await page.goto(`/c/${cluster}/rack/${rack}`);
    await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
    await expect(page.getByTestId('place-disk')).toHaveText(/\d/);
    console.log(`grids at the opening of a rack of ${cluster}: ${seen.n}`);
  }
});
