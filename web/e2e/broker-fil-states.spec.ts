import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The awkward states of the thread of a broker (0.40, step 2k, first half): a broker lost, a machine without agent, a silent agent,
// a disk over its threshold, two log directories, ninety-six brokers. Brokers and dates are found by the API, never fixed.
test.beforeEach(async ({ page }) => {
  await login(page);
});

interface MapBroker { id: number; lost?: boolean; leaders: number; replicas: number; out_of_isr: number; disk_total: number; disk_usable: number }
interface Found extends MapBroker { machine: string }

/** The brokers of the map of a cluster, with the name of their machine. */
async function brokersOf(page: Page, cluster: string): Promise<Found[]> {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/map`, { timeout: 5_000 });
  if (!r.ok()) return [];
  const map = await r.json();
  const out: Found[] = [];
  for (const rack of map.racks ?? []) for (const m of rack.machines ?? []) for (const b of m.brokers ?? []) out.push({ ...b, machine: m.name ?? m.id ?? '' });
  return out;
}

async function waitBroker(page: Page, cluster: string, pick: (b: Found) => boolean): Promise<Found> {
  let found: Found | undefined;
  await expect.poll(async () => {
    found = (await brokersOf(page, cluster)).find(pick);
    return found?.id ?? 0;
  }, { timeout: 60_000, intervals: [1000] }).toBeGreaterThan(0);
  return found!;
}

const overflows = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);

test('a stopped broker: the thread stays drawn, the lag tile says its replicas, no lane says zero for an absent figure', async ({ page }) => {
  // `fenced`: the broker 9 is lost at the date read (the live one).
  const lost = await waitBroker(page, 'fenced', (b) => !!b.lost);
  await page.goto(`/c/fenced/b/${lost.id}?tab=summary`);
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  await expect(page.getByTestId('broker-fil-identity')).toBeVisible();
  for (const k of ['load', 'flow', 'lag', 'size', 'balance']) await expect(page.getByTestId(`broker-band-${k}`)).toBeVisible();
  const lag = page.getByTestId('broker-band-lag');
  await expect(lag).toContainText(/hors ISR|out of ISR/i);
  await expect(lag).toContainText(new RegExp(`(sur|of) ${lost.replicas} (réplicas|replicas)`));
  await expect(page.getByTestId('broker-fil-resources')).toBeAttached();
  await expect(page.getByTestId('broker-fil-disk')).toBeAttached();
  // An absent figure is a dash or a sentence, never a zero: the resources, and the figures of the flow.
  for (const id of ['cpu', 'ram', 'net_in', 'net_out', 'requests', 'queue']) {
    const now = page.getByTestId(`broker-fil-resources-now-${id}`);
    for (const text of await now.allTextContents()) expect(text.trim(), `resources ${id}`).not.toMatch(/^0(?![\d.,])/);
  }
  for (const sel of ['.w', '.r']) {
    const el = page.getByTestId('broker-fil-flux-now').locator(sel);
    for (const text of await el.allTextContents()) expect(text.trim(), `flux ${sel}`).not.toMatch(/^0(?![\d.,])/);
  }
});

// A lost broker says so on its identity line and hatches its Flux from the stop to the right edge; a running broker has neither.
test('a stopped broker: the identity line says it is stopped and the Flux is hatched', async ({ page }) => {
  const lost = await waitBroker(page, 'fenced', (b) => !!b.lost);
  await page.goto(`/c/fenced/b/${lost.id}?tab=summary`);
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  await expect(page.getByTestId('broker-fil-identity-stopped')).toBeVisible();
  await expect(page.getByTestId('broker-fil-identity-stopped')).toContainText(/arrêté|stopped/i);
  const zone = page.getByTestId('broker-fil-flux-stopped');
  await expect(zone).toBeVisible();
  await expect(zone).toContainText(/arrêté|stopped/i);
  await expect(page.getByTestId('broker-fil-flux').locator('pattern')).not.toHaveCount(0);
  await expect(zone.locator('rect')).toHaveAttribute('fill', /url\(#.+-st\)/);
});

test('a running broker has no stopped mark on its identity line nor on its Flux', async ({ page }) => {
  const b = await waitBroker(page, 'demo', (x) => !x.lost && x.leaders > 0);
  await page.goto(`/c/demo/b/${b.id}?tab=summary`);
  await expect(page.getByTestId('broker-fil-identity')).toBeVisible();
  await expect(page.getByTestId('broker-fil-identity-stopped')).toHaveCount(0);
  await expect(page.getByTestId('broker-fil-flux-stopped')).toHaveCount(0);
});

test('a machine without agent (demo): the Resources lane is hatched with its sentence, the load tile says leaders, replicas and no agent', async ({ page }) => {
  const b = await waitBroker(page, 'demo', (x) => !x.lost && x.leaders > 0);
  await page.goto(`/c/demo/b/${b.id}?tab=summary`);
  await expect(page.getByTestId('broker-fil-resources-noagent')).toContainText(/pas d'agent|No agent/i);
  await expect(page.getByTestId('broker-fil-resources').locator('pattern')).toHaveCount(1);
  await expect(page.getByTestId('broker-fil-resources-row-cpu')).toHaveCount(0);
  const load = page.getByTestId('broker-band-load');
  await expect(load).toContainText(/leaders/);
  await expect(load).toContainText(/réplicas|replicas/);
  await expect(load).toContainText(/pas d’agent|no agent/i);
  await expect(page.getByTestId('broker-load-cpu')).toHaveCount(0);
});

test('a silent agent (agents, machine kafka-c): the Resources lane says its state, the other lanes stay', async ({ page }) => {
  const b = await waitBroker(page, 'agents', (x) => x.machine === 'kafka-c' && !x.lost);
  await page.goto(`/c/agents/b/${b.id}?tab=summary`);
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  // `brokerResources` gives `empty` or `no_agent` (one sentence) or, when the requests of the broker are read, a drawn lane whose host lines (CPU, RAM) say "—".
  const sentence = page.getByTestId('broker-fil-resources-empty').or(page.getByTestId('broker-fil-resources-noagent'));
  await expect(sentence.or(page.getByTestId('broker-fil-resources-now-cpu'))).toBeVisible();
  if (await sentence.count()) await expect(sentence).toContainText(/Pas de donnée|Pas d'agent|No data|No agent/i);
  else for (const id of ['cpu', 'ram']) await expect(page.getByTestId(`broker-fil-resources-now-${id}`)).toHaveText('—');
  for (const lane of ['broker-fil-flux', 'broker-fil-rack', 'broker-fil-disk']) await expect(page.getByTestId(lane)).toBeAttached();
  await expect(page.getByTestId('broker-fil-flux-written').first()).toBeVisible();
  await expect(page.getByTestId('broker-band-load')).toBeVisible();
});

test('a disk over its threshold and its projection: the Réservoir shows both, the Size tile says the days and takes the alert tone', async ({ page }) => {
  // `saturation`: a broker whose disk is over the threshold (85 %), found by the map.
  const full = await waitBroker(page, 'saturation', (x) => x.disk_total > 0 && 1 - x.disk_usable / x.disk_total > 0.85);
  // The disk series of the window holds readings (the seeded history ends before the current column, the captures of the server fill it).
  await expect.poll(async () => {
    const end = Math.floor(Date.now() / 1000 / 900) * 900;
    const g = await page.request.get(`/api/v1/clusters/saturation/grid?kind=broker_disk&key=${full.id}&from=${(end - 96 * 900) * 1000}&to=${end * 1000}&cols=96`, { timeout: 5_000 });
    const rows = g.ok() ? (((await g.json()).rows ?? []) as { cells: (number | null)[] }[]) : [];
    return rows.some((x) => x.cells.some((v) => v !== null));
  }, { timeout: 45_000, intervals: [1000] }).toBe(true);
  // The projection of the server for it; absent, forced from the real answer (the days left of the broker).
  const days = 12;
  await page.route('**/clusters/saturation/saturation*', async (route) => {
    const res = await route.fetch();
    const json = await res.json();
    const items = (json.items ?? []) as { scope: string; name: string; status: string; days_left?: number }[];
    const own = items.find((i) => i.scope === 'broker' && i.name === String(full.id));
    if (own?.status === 'full_in' && own.days_left != null) { await route.fulfill({ response: res, json }); return; }
    const forced = { scope: 'broker', name: String(full.id), status: 'full_in', days_left: days, per_day: 0.01 };
    json.items = [...items.filter((i) => i !== own), { ...own, ...forced }];
    await route.fulfill({ response: res, json });
  });
  await page.goto(`/c/saturation/b/${full.id}?tab=summary`);
  const disk = page.getByTestId('broker-fil-disk');
  await expect(disk).toBeVisible();
  await expect(page.getByTestId('broker-fil-disk-threshold')).toBeVisible();
  await expect(page.getByTestId('broker-fil-disk-projection')).toBeVisible();
  await expect(page.getByTestId('broker-fil-disk-projection')).toContainText(/\d+ (j|d)\b/);
  const size = page.getByTestId('broker-band-size');
  await expect(size).toContainText(/plein dans \d+ j|full in \d+ d/i);
  await expect(size).toHaveClass(/\b(warn|bad)\b/);
});

test('two log directories (jbod): one Réservoir, level and capacity as the API sums them, no error', async ({ page }) => {
  const b = await waitBroker(page, 'jbod', (x) => x.disk_total > 0 && !x.lost);
  const used = 1 - b.disk_usable / b.disk_total;
  await page.goto(`/c/jbod/b/${b.id}?tab=summary`);
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  await expect(page.getByTestId('broker-fil-disk')).toHaveCount(1);
  await expect(page.getByTestId('broker-fil-disk')).toBeVisible();
  await expect(page.getByTestId('broker-fil-disk-loading')).toHaveCount(0);
  await expect(page.getByTestId('broker-fil')).not.toContainText(/n'a pas pu être lue|could not be read|Série indisponible|Series unavailable/);
  // The tile gives the share of the capacity read by the map (the sum of the directories): the same whole percent.
  const size = page.getByTestId('broker-band-size');
  await expect(size).toContainText(used < 0.01 ? /< ?1 ?%/ : new RegExp(`(${Math.floor(used * 100)}|${Math.round(used * 100)})(,\\d)? ?%`));
  await expect(size).not.toContainText(/capacité inconnue|unknown capacity/);
  // The right column of the Réservoir says the fill of each directory (two here), the whole path in the bubble.
  const lines = page.getByTestId('broker-fil-disk-line');
  await expect(lines).toHaveCount(2);
  await expect(lines.first()).toContainText(/\d+(,\d+)? ?%/);
  await expect(lines.first()).toHaveAttribute('title', /\//);
});

for (const width of [1440, 1280]) {
  test(`ninety-six brokers (dense) at ${width} px: the thread is drawn, the rack folds the others, the mean names the brokers, no overflow`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const b = await waitBroker(page, 'dense', (x) => !x.lost);
    const n = (await brokersOf(page, 'dense')).length;
    expect(n).toBe(96);
    await page.goto(`/c/dense/b/${b.id}?tab=summary`);
    await expect(page.getByTestId('broker-fil')).toBeVisible();
    for (const lane of ['broker-fil-flux', 'broker-fil-rack', 'broker-fil-resources', 'broker-fil-disk']) await expect(page.getByTestId(lane)).toBeAttached();
    await expect(page.getByTestId('broker-fil-rack-more')).toContainText(/\d+ (autres brokers|more brokers)/);
    await expect(page.getByTestId('broker-fil').getByText(/96 brokers/).first()).toBeVisible();
    expect(await overflows(page)).toBe(false);
  });
}

// While the flow of the broker is not read (held here), the band keeps its five tiles, empty: a dash, no curve, no number.
test('a broker whose flow is not read yet: the band keeps its five tiles, empty', async ({ page }) => {
  const any = (await brokersOf(page, 'demo'))[0] ?? (await waitBroker(page, 'demo', () => true));
  let release: () => void = () => {};
  const gate = new Promise<void>((r) => { release = r; });
  await page.route(/\/grid\?.*kind=broker_(metric|est)/, async (route) => { await gate; await route.continue().catch(() => {}); });
  await page.goto(`/c/demo/b/${any.id}?tab=summary`);
  const band = page.getByTestId('broker-indicators');
  await expect(band).toBeVisible();
  for (const k of ['load', 'flow', 'lag', 'size', 'balance']) {
    const tile = page.getByTestId(`broker-band-${k}`);
    await expect(tile).toBeVisible();
    await expect(tile.locator('.fig')).toHaveText('—');
    await expect(tile.locator('svg:not([aria-hidden])')).toHaveCount(0);
  }
  await expect(band.locator('[data-testid^="broker-band-"]')).toHaveCount(5);
  release();
});
