import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The edges of the Activity pane (the thread) and of the column of a rack and of a machine (0.41, lot 2). `demo` has no agent, `agents` has,
// `dense` has racks of 8 machines, `racine` loses a rack after the start.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; lost: boolean; machines: { name: string; brokers: { id: number }[] }[] }[] };
type Issues = { items: { id: string }[] };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const KINDS = ['broker_est', 'broker_metric', 'broker_out_of_isr', 'broker_disk', 'host_metric'];
const isGrid = (url: string, kinds = KINDS) => {
  const u = new URL(url);
  return u.pathname.endsWith('/grid') && kinds.includes(u.searchParams.get('kind') ?? '');
};
const ERRORS = '[data-testid^="place-fil"][data-testid$="-error"]';
const MAX_ROWS = 8;

test('a machine of demo: the thread is drawn, no lane in error', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
  await expect(page.locator(ERRORS)).toHaveCount(0);
});

test.describe('racine', () => {
  test('a lost rack: the thread says that it carries nothing any more, and its pill says lost', async ({ page }) => {
    test.setTimeout(240_000);
    await expect.poll(async () => (await mapOf(page, 'racine')).racks.some((r) => r.lost), { timeout: 180_000 }).toBe(true);
    const lost = (await mapOf(page, 'racine')).racks.find((r) => r.lost)!.name;
    await page.goto(`/c/racine/rack/${lost}?pane=activity`);
    await expect(page.getByTestId('place-fil')).toBeVisible();
    await expect(page.getByTestId('place-fil-flux').or(page.getByTestId('place-fil-flux-empty')).or(page.getByTestId('place-fil-flux-error'))).toBeVisible();
    await expect(page.getByTestId('place-fil-flux-stopped')).toBeVisible();
    await expect(page.getByTestId('place-fil-flux-stopped')).toContainText(/\S/);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('state-pill')).toHaveText(/perdu|lost/i);
  });
});

test('a rack of dense: one line per machine in the lane of the brokers, and a bounded number of grids at the opening', async ({ page }) => {
  const rack = (await mapOf(page, 'dense')).racks[0];
  const brokers = rack.machines.reduce((n, m) => n + m.brokers.length, 0);
  const seen = { n: 0 };
  page.on('request', (r) => { if (isGrid(r.url())) seen.n++; });
  await page.goto(`/c/dense/rack/${rack.name}?pane=activity`);
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-fil-brokers')).toBeVisible();
  // Beyond eight brokers the lane goes machine by machine (at most eight lines); otherwise one line per broker.
  const expected = brokers > MAX_ROWS ? Math.min(rack.machines.length, MAX_ROWS) : brokers;
  await expect(page.getByTestId('place-fil-brokers-row')).toHaveCount(expected);
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
  console.log(`grids at the opening of the thread of a rack of dense: ${seen.n}`);
  // The bound is the measure rounded up to the ten (measured: see the report).
  expect(seen.n).toBeLessThanOrEqual(Math.ceil(MEASURED_GRIDS / 10) * 10);
});
const MEASURED_GRIDS = 11;

test('a series in error: its lane says so with a retry, the others stay drawn, the retry draws it again', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const handler = async (route: import('@playwright/test').Route) => {
    if (isGrid(route.request().url(), ['broker_out_of_isr'])) await route.fulfill({ status: 500, body: 'boom' });
    else await route.continue();
  };
  await page.route('**/grid*', handler);
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  const error = page.locator(ERRORS).first();
  await expect(error).toBeVisible();
  await expect(error.getByRole('button')).toBeVisible();
  await expect(page.getByTestId('place-fil-brokers')).toBeVisible();
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
  await page.unroute('**/grid*', handler);
  await error.getByRole('button').click();
  await expect(page.locator(ERRORS)).toHaveCount(0);
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
});

test('a machine without agent: the thread says that the flow is estimated', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-fil')).toHaveAttribute('data-how', 'estimated');
  await expect(page.getByTestId('place-fil').getByText(/· (estimé|estimated)$/).first()).toBeVisible();
  // With agents the flow is measured, but for the brokers whose agent is mute.
  const withAgent = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/agents/m/${withAgent}?pane=activity`);
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-fil')).toHaveAttribute('data-how', /^(measured|mixed)$/);
});

test('a long name: no horizontal overflow at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  let found: { cluster: string; kind: 'rack' | 'm'; name: string } | undefined;
  for (const cluster of ['demo', 'agents', 'dense', 'nom-long']) {
    const map = await mapOf(page, cluster);
    const rack = map.racks.find((r) => r.name.length > 30);
    const machine = map.racks.flatMap((r) => r.machines).find((m) => m.name.length > 30);
    if (rack) found = { cluster, kind: 'rack', name: rack.name };
    else if (machine) found = { cluster, kind: 'm', name: machine.name };
    if (found) break;
  }
  test.skip(!found, 'no rack or machine of more than 30 characters in the e2e clusters');
  for (const pane of ['', '?pane=activity']) {
    await page.goto(`/c/${found!.cluster}/${found!.kind}/${encodeURIComponent(found!.name)}${pane}`);
    await expect(page.getByTestId('place-identity')).toBeVisible();
    expect(await noOverflow(page)).toBe(true);
  }
});

test('the column of a rack is its own, and leads to the others; the home has no such link', async ({ page }) => {
  const [map, issues] = await Promise.all([mapOf(page, 'demo'), page.request.get('/api/v1/clusters/demo/issues').then((r) => r.json() as Promise<Issues>)]);
  const rack = map.racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toBeVisible();
  const own = await panel.locator('button.issue').count();
  const label = (await panel.getAttribute('aria-label')) ?? '';
  expect(label).toContain(String(own));
  if (issues.items.length > own) {
    await expect(page.getByTestId('issues-others')).toBeVisible();
    await expect(page.getByTestId('issues-others')).toHaveAttribute('href', /\/c\/demo(\?.*)?$/);
  } else {
    await expect(page.getByTestId('issues-others')).toHaveCount(0);
  }
  await page.goto('/c/demo');
  await expect(page.getByTestId('issues-panel')).toBeVisible();
  await expect(page.getByTestId('issues-others')).toHaveCount(0);
});

test('1280 x 800: the column of a rack of demo on Description and on Activity, no horizontal overflow', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('issues-panel')).toBeVisible();
  await expect(page.getByTestId('place-machine-row').first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('issues-panel')).toBeVisible();
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});

test('from a rack of one machine to that machine: the same brokers, read again, nothing stays loading', async ({ page }) => {
  const map = await mapOf(page, 'demo');
  const rack = map.racks.find((r) => r.machines.length === 1);
  test.skip(!rack, 'no rack of a single machine in demo');
  await page.goto(`/c/demo/rack/${rack!.name}`);
  await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
  // An internal navigation: the page stays mounted, the object changes, its brokers do not.
  await page.getByTestId('place-machine-row').first().getByRole('link').click();
  await expect(page).toHaveURL(new RegExp(`/m/${rack!.machines[0].name}`));
  await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
  await expect(page.getByTestId('place-disk')).toHaveText(/\d/);
  await page.getByTestId('machine-pane-activity').click();
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
});
