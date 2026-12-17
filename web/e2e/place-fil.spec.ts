import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Activity pane of a rack and of a machine (0.41, lot 2): the thread, drawn from what the page already reads. `demo` has no agent,
// `agents` has.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; machines: { name: string }[] }[] };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const LANES = ['flux', 'brokers', 'racks', 'disk'];

test('a rack of demo: the thread, its four lanes, no error', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('place-fil')).toBeVisible();
  for (const l of LANES) await expect(page.getByTestId(`place-fil-${l}`)).toBeVisible();
  await expect(page.locator('[data-testid^="place-fil"][data-testid$="-error"]')).toHaveCount(0);
  await expect(page.getByTestId('place-fil-resources')).toHaveCount(0);
});

test('the tabs: Activity is the current one, Description brings the map back, a tile leads to Activity', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('rack-pane-activity')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('rack-pane-map')).not.toHaveAttribute('aria-current', /.+/);
  await page.getByTestId('rack-pane-map').click();
  await expect(page).not.toHaveURL(/pane=/);
  await expect(page.getByTestId('place-fil')).toHaveCount(0);
  await expect(page.getByTestId('rack-pane-map')).toHaveAttribute('aria-current', /.+/);
  await page.getByTestId('place-band-flow').getByRole('link').click();
  await expect(page).toHaveURL(/pane=activity/);
  await expect(page.getByTestId('place-fil')).toBeVisible();
});

test('a mark of the map wins over the pane; an unknown pane is the description', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity&layer=leaders`);
  await expect(page.getByTestId('rack-pane-map')).toHaveAttribute('aria-current', /.+/);
  await page.goto(`/c/demo/rack/${rack}?pane=nothing`);
  await expect(page.getByTestId('rack-pane-map')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('place-fil')).toHaveCount(0);
});

test('a machine with agents: the resources and the disk', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/agents/m/${machine}?pane=activity`);
  await expect(page.getByTestId('machine-pane-activity')).toHaveAttribute('aria-current', /.+/);
  const res = page.getByTestId('place-fil-resources').first();
  await expect(res).toBeVisible();
  await expect(page.getByTestId('place-fil')).toContainText(/CPU/);
  await expect(page.getByTestId('place-fil-resources-no-agent')).toHaveCount(0);
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
  await expect(page.locator('[data-testid^="place-fil"][data-testid$="-error"]')).toHaveCount(0);
  await expect(page.getByTestId('place-fil-resources-health')).toHaveAttribute('href', /pane=health/);
});

test('a machine of demo says that it has no agent', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('place-fil-resources-no-agent')).toBeVisible();
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
});

test('changing pane reads again none of the grids of the thread', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const KINDS = ['broker_est', 'broker_metric', 'broker_out_of_isr', 'broker_disk', 'host_metric'];
  // The map has its own readings (the curves of its tiles), which come with it when it is shown again: only what is asked while the thread is shown counts.
  const seen = { onThread: false, n: 0 };
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (seen.onThread && u.pathname.endsWith('/grid') && KINDS.includes(u.searchParams.get('kind') ?? '')) seen.n++;
  });
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('place-indicators')).toBeVisible();
  await expect(page.getByTestId('place-produced')).toHaveText(/\d/);
  seen.onThread = true;
  await page.getByTestId('rack-pane-activity').click();
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  await expect(page.getByTestId('place-fil-disk')).toBeVisible();
  seen.onThread = false;
  await page.getByTestId('rack-pane-map').click();
  await expect(page.getByTestId('place-fil')).toHaveCount(0);
  seen.onThread = true;
  await page.getByTestId('rack-pane-activity').click();
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  expect(seen.n).toBe(0);
});

test('no horizontal overflow at 1280 px, on both panes', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('place-indicators')).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('place-fil-flux')).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
