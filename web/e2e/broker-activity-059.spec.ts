import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';

// The Activity tab of a broker (`?tab=summary`): what goes through it on one scale of time. `demo` has no agent, `agents` has, `dense` has
// 96 brokers, `fenced` has lost one, `saturation` has a disk that fills, `jbod` two log directories per broker.
test.beforeEach(async ({ page }) => {
  await login(page);
});

interface MapBroker { id: number; lost?: boolean; leaders: number; disk_total: number; disk_usable: number }
type MapJson = { racks: { name: string; machines: { name: string; brokers: MapBroker[] }[] }[] };
const mapOf = async (page: Page, cluster: string): Promise<MapJson> => (await page.request.get(`/api/v1/clusters/${cluster}/map`)).json();
async function brokerOf(page: Page, cluster: string, pick: (b: MapBroker, machine: string) => boolean): Promise<MapBroker> {
  let found: MapBroker | undefined;
  await expect.poll(async () => {
    found = (await mapOf(page, cluster)).racks?.flatMap((r) => r.machines).flatMap((m) => m.brokers.filter((b) => pick(b, m.name)))[0];
    return !!found;
  }, { timeout: 60_000, intervals: [1000] }).toBe(true);
  return found!;
}
const overflows = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
const open = (page: Page, cluster: string, id: number, more = '') => page.goto(`/c/${cluster}/b/${id}?tab=summary${more}`);
const band = (page: Page, id: string) => page.getByTestId(`frieze-${id}`);
const boom = (route: Route) => route.fulfill({ status: 500, json: { error: 'boom' } });

test('the Activity is at ?tab=summary, without agent its figures are estimates; 1280 px does not overflow', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await open(page, 'demo', 1);
  await expect(page.getByTestId('broker-tab-summary')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('through-written')).toContainText(/(≈|≥) .*(o|Kio|Mio|Gio)\/s/);
  for (const id of ['flow', 'requests', 'disk']) await expect(band(page, id)).toBeVisible();
  // The head stays short: the drawing starts high.
  expect((await page.getByTestId('frieze').boundingBox())!.y).toBeLessThan(460);
  expect(await overflows(page)).toBe(false);
  await page.goto('/c/demo/b/1');
  await expect(page.getByTestId('broker-tab-description')).toHaveAttribute('aria-current', /.+/);
  await expect(page.getByTestId('frieze')).toHaveCount(0);
});

test('with agents what is written and read is measured; a silent agent leaves an estimate', async ({ page }) => {
  await open(page, 'agents', 1);
  for (const id of ['through-written', 'through-read']) {
    await expect(page.getByTestId(id)).toContainText(/\/s/);
    await expect(page.getByTestId(id)).not.toContainText(/≈/);
  }
  const mute = await brokerOf(page, 'agents', (_, machine) => machine === 'kafka-c');
  await open(page, 'agents', mute.id);
  await expect(page.getByTestId('through-written')).toContainText(/\d/);
  for (const id of ['flow', 'disk']) await expect(band(page, id)).toBeVisible();
});

test('a topic of the broker is one of its own; picked, its column leads to its partitions', async ({ page }) => {
  const b = await brokerOf(page, 'demo', (x) => x.leaders > 0);
  await open(page, 'demo', b.id);
  const lane = page.locator('[data-testid^="frieze-topic:"]').first();
  await expect(lane).toBeVisible();
  const topic = (await lane.getAttribute('data-testid'))!.slice('frieze-topic:'.length);
  await lane.click();
  await expect.poll(() => new URL(page.url()).searchParams.get('lu')).toBe(`topic:${topic}`);
  await expect(page.getByTestId('through-detail').locator(`a[href*="tab=replicas"][href*="topic=${topic}"]`)).toBeVisible();
});

test('a family is chosen by a first click, opened by a second one, and Escape gives it back', async ({ page }) => {
  test.setTimeout(420_000);
  // Past a few dozen topics the lines are families.
  const b = await brokerOf(page, 'wide', (x) => x.leaders > 100);
  // `wide` plays no past: a line is named by its rate, and the first one comes with the first mark of the series, five minutes after the
  // start of the server at most. The page reads once a minute only: it is opened when the lines are there.
  await expect.poll(async () => {
    const r = await page.request.get(`/api/v1/clusters/wide/through?scope=broker&name=${b.id}`);
    return r.ok() ? ((await r.json()).topics?.rows ?? []).filter((x: { kind: string }) => x.kind === 'family').length : 0;
  }, { timeout: 360_000, intervals: [1000] }).toBeGreaterThan(1);
  await open(page, 'wide', b.id);
  // The first one is what the column shows by default: another one, so that the first click has to choose.
  const lane = page.locator('[data-testid^="frieze-family:"]').nth(1);
  await expect(lane).toBeVisible();
  const family = (await lane.getAttribute('data-testid'))!.slice('frieze-family:'.length);
  await lane.click();
  await expect.poll(() => new URL(page.url()).searchParams.get('lu')).toBe(`family:${family}`);
  expect(new URL(page.url()).searchParams.get('family')).toBeNull();
  await expect(lane.getByTestId('zoom-loupe')).toBeVisible();
  await lane.click();
  await expect.poll(() => new URL(page.url()).searchParams.get('family')).toBe(family);
  // Off the drawing: a bubble under the pointer would take the first Escape.
  await page.mouse.move(1, 1);
  await page.keyboard.press('Escape');
  await expect.poll(() => new URL(page.url()).searchParams.get('family')).toBeNull();
  await expect(page).toHaveURL(/tab=summary/);
});

test('a stopped broker: said lost, hatched, nothing written and never a zero; a running one is neither', async ({ page }) => {
  const lost = await brokerOf(page, 'fenced', (b) => !!b.lost);
  await open(page, 'fenced', lost.id);
  await expect(page.getByTestId('through-top-verdict')).toHaveAttribute('data-niveau', 'bad');
  await expect(page.getByTestId('through-top-verdict')).toContainText(/perdu|isolé|lost|isolated/i);
  await expect(band(page, 'flow').locator('rect[fill="url(#gd-stuck)"]')).not.toHaveCount(0);
  for (const id of ['through-written', 'through-read']) await expect(page.getByTestId(id)).not.toContainText(/(^|\s)0([\s,.]|$)/);
  await open(page, 'demo', 1);
  await expect(page.getByTestId('through-top-verdict')).not.toHaveAttribute('data-niveau', 'bad');
  await expect(band(page, 'flow').locator('rect[fill="url(#gd-stuck)"]')).toHaveCount(0);
});

test('a disk that fills says its date, with its threshold in the column; at a past date it says none', async ({ page }) => {
  let id = '';
  await expect.poll(async () => {
    const r = await page.request.get('/api/v1/clusters/saturation/saturation', { timeout: 5_000 });
    const items = r.ok() ? (((await r.json()).items ?? []) as { scope: string; name: string; status: string }[]) : [];
    id = items.find((i) => i.scope === 'broker' && i.status === 'full_in')?.name ?? '';
    return id;
  }, { timeout: 45_000, intervals: [1000] }).not.toBe('');
  await open(page, 'saturation', Number(id), '&lu=disk');
  await expect(band(page, 'disk')).toContainText(/plein dès le|full from/);
  await expect(page.getByTestId('through-detail').locator('svg[viewBox="0 0 251 116"]')).toBeVisible();
  const list = (await (await page.request.get('/api/v1/clusters')).json()).items as { id: string; history_from: number }[];
  await open(page, 'saturation', Number(id), `&at=${list.find((c) => c.id === 'saturation')!.history_from + 20_000}`);
  await expect(band(page, 'disk')).toBeVisible();
  await expect(band(page, 'disk')).not.toContainText(/plein dès le|full from/);
});

test('two log directories: one disk line, the capacity of both', async ({ page }) => {
  const b = await brokerOf(page, 'jbod', (x) => x.disk_total > 0 && !x.lost);
  await open(page, 'jbod', b.id);
  await expect(band(page, 'disk')).toHaveCount(1);
  const used = 1 - b.disk_usable / b.disk_total;
  await expect(band(page, 'disk')).toContainText(used < 0.01 ? /< ?1 ?%/ : new RegExp(`(${Math.floor(used * 100)}|${Math.round(used * 100)})(,\\d)? ?%`));
  await expect(page.getByTestId('through-part-failed')).toHaveCount(0);
});

for (const [kind, name] of [['broker_disk', 'the disk'], ['broker_metric', 'the requests']] as const) {
  test(`${name} in error: said with a retry, the rest stays drawn, the retry reads it again`, async ({ page }) => {
    const url = '**/api/v1/clusters/agents/grid*';
    await page.route(url, (route) => (new URL(route.request().url()).searchParams.get('kind') === kind ? boom(route) : route.continue()));
    await open(page, 'agents', 1);
    const error = page.getByTestId('through-part-failed');
    await expect(error).toBeVisible();
    await expect(band(page, 'flow')).toBeVisible();
    if (kind === 'broker_disk') await expect(band(page, 'disk')).toHaveCount(0);
    await page.unroute(url);
    await error.getByRole('button').click();
    await expect(error).toHaveCount(0);
    await expect(band(page, 'disk')).toBeVisible();
    await expect(band(page, 'requests')).toBeVisible();
  });
}

test('the flow in error or not read yet: no figure at all, never a zero; the retry draws it', async ({ page }) => {
  const url = '**/api/v1/clusters/demo/through*';
  await page.route(url, boom);
  await open(page, 'demo', 1);
  const error = page.getByTestId('through').getByRole('alert');
  await expect(error).toBeVisible();
  await expect(page.getByTestId('through-top')).toHaveCount(0);
  await expect(page.getByTestId('frieze')).toHaveCount(0);
  await page.unroute(url);
  await error.getByRole('button').click();
  await expect(band(page, 'flow')).toBeVisible();
});

test('ninety-six brokers: the drawing holds at 1440 and 1280 px, the column leads to its rack, which names the others', async ({ page }) => {
  const racks = (await mapOf(page, 'dense')).racks;
  const mine = racks[0].machines.flatMap((m) => m.brokers);
  for (const width of [1440, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await open(page, 'dense', mine[0].id);
    await expect(band(page, 'flow')).toBeVisible();
    await expect(page.getByTestId('side-panel').locator(`a[href*="/c/dense/rack/${encodeURIComponent(racks[0].name)}"]`)).toHaveCount(1);
    expect(await overflows(page)).toBe(false);
  }
  await page.getByTestId('side-panel').locator(`a[href*="/c/dense/rack/${encodeURIComponent(racks[0].name)}"]`).click();
  for (const b of mine) await expect(page.getByTestId(`board-broker-${b.id}`)).toHaveCount(1);
});

test('the quorum is said beside the title: its leader, a voter', async ({ page }) => {
  await page.route(/\/api\/v1\/clusters\/demo\/brokers\/[12](\?.*)?$/, async (route) => {
    const json = await (await route.fetch()).json();
    json.quorum_leader = new URL(route.request().url()).pathname.endsWith('/1');
    json.voter = true;
    await route.fulfill({ json });
  });
  await open(page, 'demo', 1);
  await expect(page.locator('h1 + .badge')).toHaveText(/leader du quorum|quorum leader/i);
  await open(page, 'demo', 2);
  await expect(page.locator('h1 + .badge')).toHaveText(/votant du quorum|quorum voter/i);
});

test('dark theme at 1280 px, long rack and machine names: nothing overflows, the titles of the drawing read', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.route('**/api/v1/clusters/demo/map*', async (route) => {
    const json = (await (await route.fetch()).json()) as MapJson;
    for (const r of json.racks) {
      r.name = `rack-${'r'.repeat(55)}`;
      for (const m of r.machines) m.name = `mach-${m.name}-${'m'.repeat(60)}`;
    }
    await route.fulfill({ json });
  });
  await open(page, 'demo', 1);
  await expect(band(page, 'flow')).toBeVisible();
  expect(await overflows(page)).toBe(false);
  // Light text on the dark page.
  const light = await page.getByTestId('frieze').locator('text.b').first().evaluate((e) => {
    const [r, g, b] = (getComputedStyle(e).fill.match(/[\d.]+/g) ?? []).map(Number);
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  });
  expect(light).toBeGreaterThan(150);
});
