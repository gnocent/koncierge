import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { problems } from './physique-helpers';

// The edges of the Activity pane (the drawing) and of the column of a rack and of a machine (0.41, lot 2). `demo` has no agent, `agents` has,
// `dense` has racks of 8 machines, `racine` loses a rack after the start.
test.beforeEach(async ({ page }) => {
  await login(page);
});

type Map = { racks: { name: string; lost: boolean; machines: { name: string; brokers: { id: number }[] }[] }[] };
type Issues = { items: { id: string; focus?: { rack?: string } }[] };
const mapOf = async (page: Page, cluster: string): Promise<Map> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
const isGrid = (url: string, kind?: string) => {
  const u = new URL(url);
  return u.pathname.endsWith('/grid') && (!kind || u.searchParams.get('kind') === kind);
};
const ERRORS = '[data-testid="through-part-failed"], [data-testid="through-stale"]';

test('a machine of demo: the drawing is there, nothing in error', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  await expect(page.getByTestId('frieze-disks')).toBeVisible();
  await expect(page.locator(ERRORS)).toHaveCount(0);
});

test.describe('racine', () => {
  test('a lost rack: its drawing says that it carries nothing any more, and its pill says lost', async ({ page }) => {
    test.setTimeout(240_000);
    await expect.poll(async () => (await mapOf(page, 'racine')).racks.some((r) => r.lost), { timeout: 180_000 }).toBe(true);
    const lost = (await mapOf(page, 'racine')).racks.find((r) => r.lost)!.name;
    await page.goto(`/c/racine/rack/${lost}?pane=activity`);
    await expect(page.getByTestId('frieze-flow')).toBeVisible();
    await expect(page.getByTestId('frieze-flow').locator('rect[fill="url(#gd-stuck)"]')).not.toHaveCount(0);
    await expect(page.getByTestId('through-top-verdict')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('through-top-verdict')).toContainText(/rack perdu|rack lost|perdu depuis|lost since/i);
    await expect(page.getByTestId('through-written')).toContainText(/rien|nothing/i);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('state-pill')).toHaveText(/à traiter|to treat/i);
    // The pill judges; that the rack is off is said by the verdict of its Description.
    await page.getByTestId('rack-pane-map').click();
    await expect(page.getByTestId('summary-band')).toContainText(/éteint|rack off/i);
  });
});

test('a rack of dense: one line per machine, and a bounded number of grids at the opening', async ({ page }) => {
  const rack = (await mapOf(page, 'dense')).racks[0];
  const seen = { n: 0 };
  page.on('request', (r) => { if (isGrid(r.url())) seen.n++; });
  await page.goto(`/c/dense/rack/${rack.name}?pane=activity`);
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  await expect(page.locator('[data-testid^="frieze-machine:"]')).toHaveCount(rack.machines.length);
  await expect(page.getByTestId('frieze-disk')).toBeVisible();
  console.log(`grids at the opening of the Activity of a rack of dense: ${seen.n}`);
  // The bound is the measure rounded up to the ten (measured: see the report).
  expect(seen.n).toBeLessThanOrEqual(Math.ceil(MEASURED_GRIDS / 10) * 10);
});
const MEASURED_GRIDS = 12;

test('the disks in error: said with a retry, the rest stays drawn, the retry draws them', async ({ page }) => {
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  const handler = async (route: import('@playwright/test').Route) => {
    if (isGrid(route.request().url(), 'broker_disk')) await route.fulfill({ status: 500, body: 'boom' });
    else await route.continue();
  };
  await page.route('**/grid*', handler);
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  const error = page.getByTestId('through-part-failed');
  await expect(error).toBeVisible();
  await expect(error.getByRole('button')).toBeVisible();
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  await expect(page.locator('[data-testid^="frieze-broker:"], [data-testid^="frieze-machine:"]').first()).toBeVisible();
  await expect(page.getByTestId('frieze-disk')).toHaveCount(0);
  await page.unroute('**/grid*', handler);
  await error.getByRole('button').click();
  await expect(page.locator(ERRORS)).toHaveCount(0);
  await expect(page.getByTestId('frieze-disk')).toBeVisible();
});

test('a machine without agent: its flow is said estimated; with agents it is measured', async ({ page }) => {
  const machine = (await mapOf(page, 'demo')).racks.flatMap((r) => r.machines)[0].name;
  await page.goto(`/c/demo/m/${machine}?pane=activity`);
  await expect(page.getByTestId('through-written')).toContainText(/≈|≥/);
  const withAgent = (await mapOf(page, 'agents')).racks.flatMap((r) => r.machines)[0].name;
  const answer = page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/agents/through') && r.ok());
  await page.goto(`/c/agents/m/${withAgent}?pane=activity`);
  // Measured, or mixed: a broker at least is not estimated, and the figure says « ≈ » as soon as one is.
  const a = (await (await answer).json()) as { flow: { estimated: boolean }; brokers: { estimated: boolean }[] };
  expect(a.brokers.some((b) => !b.estimated)).toBe(true);
  await expect(page.getByTestId('through-written')).toContainText(/\/s/);
  if (!a.flow.estimated) await expect(page.getByTestId('through-written')).not.toContainText('≈');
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
    await expect(page.locator('h1')).toBeVisible();
    if (pane) await expect(page.getByTestId('frieze-flow')).toBeVisible();
    expect(await noOverflow(page)).toBe(true);
  }
});

test('the column of a rack is its own, and leads to the others; the home has no such link', async ({ page }) => {
  const [map, issues] = await Promise.all([mapOf(page, 'demo'), page.request.get('/api/v1/clusters/demo/issues').then((r) => r.json() as Promise<Issues>)]);
  const rack = map.racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('board-aside')).toBeVisible();
  await expect(page.getByTestId('issues-panel')).toHaveCount(0);
  // Its points are problems the server lists, those it places on this rack among them; each one leads to the map.
  const links = page.getByTestId('board-points').getByRole('link');
  const placed = issues.items.filter((i) => i.focus?.rack === rack).map((i) => i.id);
  if (placed.length) await expect(links.first()).toBeVisible();
  const shown = await links.evaluateAll((as) => as.map((a) => new URL((a as HTMLAnchorElement).href).searchParams.get('focus')));
  expect(new Set(shown).size).toBe(shown.length);
  const ids = issues.items.map((i) => i.id);
  for (const id of shown) expect(ids).toContain(id);
  for (const id of placed) expect(shown).toContain(id);
  await expect(page.getByTestId('board-to-map')).toHaveAttribute('href', /\/c\/demo(\?.*)?$/);
  await page.goto('/c/demo');
  await problems(page);
  await expect(page.getByTestId('board-to-map')).toHaveCount(0);
});

test('1280 x 800: the column of a rack of demo on Description and on Activity, no horizontal overflow', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const rack = (await mapOf(page, 'demo')).racks[0].name;
  await page.goto(`/c/demo/rack/${rack}`);
  await expect(page.getByTestId('board-aside')).toBeVisible();
  await expect(page.locator('[data-testid^="board-machine-"]').first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.goto(`/c/demo/rack/${rack}?pane=activity`);
  await expect(page.getByTestId('through-detail')).toBeVisible();
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});

test('from a rack of one machine to that machine: the same brokers, read again, nothing stays loading', async ({ page }) => {
  const map = await mapOf(page, 'demo');
  const rack = map.racks.find((r) => r.machines.length === 1);
  test.skip(!rack, 'no rack of a single machine in demo');
  await page.goto(`/c/demo/rack/${rack!.name}`);
  await expect(page.getByTestId('summary-produced')).toHaveText(/\d/);
  // An internal navigation: the page stays mounted, the object changes, its brokers do not.
  await page.getByTestId(`board-machine-${rack!.machines[0].name}`).click();
  await page.getByTestId('board-open').click();
  await expect(page).toHaveURL(new RegExp(`/m/${rack!.machines[0].name}`));
  await expect(page.getByTestId('summary-produced')).toHaveText(/\d/);
  await expect(page.getByTestId('summary-storage')).toHaveText(/\d/);
  await page.getByTestId('machine-pane-activity').click();
  await expect(page.getByTestId('frieze-flow')).toBeVisible();
  await expect(page.getByTestId('frieze-disks')).toBeVisible();
});
