import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Activity pane of a rack and of a machine: what goes through it on one scale of time. `demo` has no agent,
// `agents` has.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; machines: { name: string }[] }[] };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const LANES = ['flow', 'share', 'disk'];
const ERRORS = '[data-testid="through-part-failed"], [data-testid="through-stale"]';

test('a rack of demo: its flow, its part, its machines or brokers, its disks, no error', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('through')).toBeVisible();
  for (const l of LANES) await expect(page.getByTestId(`frieze-${l}`)).toBeVisible();
  await expect(page.locator('[data-testid^="frieze-broker:"], [data-testid^="frieze-machine:"]').first()).toBeVisible();
  await expect(page.locator(ERRORS)).toHaveCount(0);
});

test('the tabs: Activity is the current one, Description brings the map back, a tile of the Description leads to the flow', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('rack-pane-activity')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('rack-pane-map')).not.toHaveAttribute('aria-current', /.+/);
  await page.getByTestId('rack-pane-map').click();
  await expect(page).not.toHaveURL(/pane=/);
  await expect(page.getByTestId('frieze')).toHaveCount(0);
  await expect(page.getByTestId('rack-pane-map')).toHaveAttribute('aria-current', /.+/);
  await page.getByTestId('summary-produced').click();
  await expect(page).toHaveURL(/\/c\/demo\/flow/);
});

test('a mark of the map wins over the pane; an unknown pane is the description', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}?pane=activity&sim=rack:${rack}`);
  await expect(page.getByTestId('rack-pane-map')).toHaveAttribute('aria-current', /.+/);
  await page.goto(`/c/demo/rack/${rack}?pane=nothing`);
  await expect(page.getByTestId('rack-pane-map')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('frieze')).toHaveCount(0);
});

test('a machine with agents: its disks here, its CPU and its memory in Health, one link away', async ({ page }) => {
  const machine = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/agents/m/${machine}?pane=activity`);
  await expect(page.getByTestId('machine-pane-activity')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('frieze-disks')).toBeVisible();
  await expect(page.locator(ERRORS)).toHaveCount(0);
  await expect(page.getByTestId('through-health')).toHaveAttribute('href', /pane=health/);
  await page.getByTestId('through-health').click();
  await expect(page.getByTestId('machine-health-load')).toContainText(/\d ?%/);
  await expect(page.getByTestId('machine-health-load')).toContainText(/proc\. et mémoire|CPU/);
  await expect(page.getByTestId('machine-health-none')).toHaveCount(0);
});

test('a machine of demo says in Health that it has no agent, and keeps its disks in Activity', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('frieze-disks')).toBeVisible();
  await page.getByTestId('machine-pane-health').click();
  await expect(page.getByTestId('machine-health-none')).toBeVisible();
});

test('changing pane: coming back to the Activity reads only its disks and its replicas out of the ISR as grids', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  // The map has its own readings, which come with it when it is shown again: only what is asked while the Activity is shown counts.
  const seen = { onThread: false, kinds: [] as string[] };
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (seen.onThread && u.pathname.endsWith('/grid')) seen.kinds.push(u.searchParams.get('kind') ?? '');
  });
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('through-written')).toContainText(/\d/);
  await expect(page.getByTestId('frieze-disk')).toBeVisible();
  await page.getByTestId('rack-pane-map').click();
  await expect(page.getByTestId('frieze')).toHaveCount(0);
  seen.onThread = true;
  await page.getByTestId('rack-pane-activity').click();
  await expect(page.getByTestId('frieze-disk')).toBeVisible();
  expect(seen.kinds.filter((k) => k !== 'broker_disk' && k !== 'broker_out_of_isr')).toEqual([]);
  expect(seen.kinds.length).toBeLessThanOrEqual(2);
});

test('no horizontal overflow at 1280 px, on both panes', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('summary-band')).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
