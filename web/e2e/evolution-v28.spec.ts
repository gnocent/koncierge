import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { expectMapView } from './physique-helpers';

// The tab « Évolution » of the overview (lot 2): the brokers over the period of the band, one measure at a time.
test.use({ viewport: { width: 1500, height: 950 } });

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** Waits until the agents of `cluster` have a point of the CPU of broker 1 within the last day. */
async function agentsRead(page: Page, cluster: string) {
  await expect
    .poll(
      async () => {
        const to = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${cluster}/grid?kind=broker_metric&key=1|process_cpu&from=${to - 86_400_000}&to=${to}&cols=96`);
        return r.ok() ? ((await r.json()).rows?.[0]?.cells ?? []).filter((v: number | null) => v !== null).length : 0;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBeGreaterThan(0);
}

const cols = (page: Page) => page.getByTestId('evo-heat').getByTestId('heat-row').first().locator('svg').evaluate((e) => Number(e.getAttribute('viewBox')!.split(' ')[2]));

test('a block a machine, a row a broker that leads to its page, the measure and the unit in the address', async ({ page }) => {
  await page.goto('/c/banc?map=evolution');
  const heat = page.getByTestId('evolution');
  await expect(heat).toBeVisible();
  await expectMapView(page, 'evolution');
  await expect(page.getByTestId('evo-heat')).toBeVisible();
  const blocks = page.getByTestId('heat-block');
  await expect(blocks).toHaveCount(3);
  await expect(blocks.first()).toContainText(/Rack dc-a · Host kafka-a/);
  await expect(page.getByTestId('heat-row')).toHaveCount(12);
  await expect(page.getByTestId('heat-link').first()).toHaveAttribute('href', /\/c\/banc\/b\/1/);
  // The tab opens on the produced, with agents or without: a broker without agent has its estimate (≈).
  await expect(page.getByTestId('evo-measure-produced')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('heat-link').first()).toContainText('Broker 1');
  await expect(page.getByTestId('evo-note')).toContainText('maximum de son pas');
  await expect(page.getByTestId('evolution').getByRole('heading')).toHaveCount(0);
  await page.getByTestId('evo-measure-produced').click();
  await page.getByTestId('evo-unit-bytes').click();
  await expect(page).toHaveURL(/unit=bytes/);
  await page.getByTestId('evo-measure-leaders').click();
  await expect(page).toHaveURL(/measure=leaders/);
  await expect(page).not.toHaveURL(/unit=/);
  await expect(page.getByTestId('evo-units')).toHaveCount(0);
  await expect(page.getByTestId('evo-heat')).toHaveAttribute('data-scale', 'cruise');
  // The counts are on the scale B, the shares on the absolute scale A.
  await page.getByTestId('evo-measure-disk').click();
  await expect(page.getByTestId('evo-heat')).toHaveAttribute('data-scale', 'excess');
  await page.goto('/c/banc?map=evolution&measure=replicas');
  await expect(page.getByTestId('evo-heat')).toHaveAttribute('data-scale', 'cruise');
  await expect(page.getByTestId('evo-heat').getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });
  // A row leads to the broker.
  await page.getByTestId('heat-link').first().click();
  await expect(page).toHaveURL(/\/c\/banc\/b\/1/);
});

test('the period of the band sets the number of columns', async ({ page }) => {
  for (const [win, n] of [['1h', 12], ['6h', 72], ['24h', 96], ['7d', 84], ['15d', 90]] as const) {
    await page.goto(`/c/banc?map=evolution&measure=replicas&win=${win}`);
    await expect(page.getByTestId('evo-heat')).toBeVisible();
    expect(await cols(page), win).toBe(n);
  }
});

test('a disk over 7 days: 84 columns of 2 h, with its history', async ({ page }) => {
  await page.goto('/c/saturation?map=evolution&measure=disk&win=7d');
  await expect(page.getByTestId('evo-heat')).toBeVisible();
  expect(await cols(page)).toBe(84);
  await expect(page.getByTestId('evo-heat').getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('evo-heat')).toHaveAttribute('data-scale', 'excess');
  // A share, in percent: the value at the right of a row and the legend.
  await expect(page.getByTestId('evo-heat').getByTestId('heat-value').first()).toContainText('%');
  await expect(page.getByTestId('heat-legend')).toContainText('85 %');
  // The pointer says the broker, the hour and the value.
  const row = page.getByTestId('evo-heat').getByTestId('heat-row').nth(4);
  const box = await row.locator('svg').boundingBox();
  const i = await row.getByTestId('heat-cell').last().getAttribute('data-i');
  await page.mouse.move(box!.x + (box!.width * (Number(i) + 0.5)) / 84, box!.y + box!.height / 2);
  await expect(page.getByTestId('heat-tip')).toContainText('Disque');
});

test('with agents the CPU of each broker, and the one without an agent is hatched', async ({ page }) => {
  test.setTimeout(150_000);
  await agentsRead(page, 'agents');
  await page.goto('/c/agents?map=evolution&measure=cpu');
  const heat = page.getByTestId('evo-heat');
  await expect(heat.locator('[data-key="b1"]').getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });
  await expect(heat.locator('[data-key="b1"]').getByTestId('heat-value')).toContainText('%');
  await expect(heat.locator('[data-key="b3"]')).toHaveAttribute('data-empty', 'true');
  // Its agent exists and says nothing: "aucune donnée"; "sans agent" is for a broker that has none.
  await expect(heat.locator('[data-key="b3"]').getByTestId('heat-na')).toHaveText('aucune donnée');
  await expect(page.getByTestId('evo-measure-cpu')).toHaveAttribute('aria-pressed', 'true');
  // The memory is the one of the machine: the three brokers of kafka-c, whose agent is silent, have none.
  await page.getByTestId('evo-measure-ram').click();
  await expect(heat.locator('[data-key="b1"]').getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });
  await expect(heat.locator('[data-key="b9"]')).toHaveAttribute('data-empty', 'true');
});

test('a cluster without agents: the CPU and the RAM are greyed, with the reason; the throughput is estimated (≈)', async ({ page }) => {
  await page.goto('/c/banc?map=evolution');
  for (const m of ['cpu', 'ram']) {
    await expect(page.getByTestId(`evo-measure-${m}`)).toHaveAttribute('aria-disabled', 'true');
    await page.getByTestId(`evo-measure-${m}`).hover();
    await expect(page.locator('#tip-bubble')).toContainText('pas d’agents');
  }
  await page.getByTestId('evo-measure-cpu').click({ force: true });
  await expect(page).not.toHaveURL(/measure=cpu/);
  // By an address, the grid gives way to the reason.
  await page.goto('/c/banc?map=evolution&measure=cpu');
  await expect(page.getByTestId('evo-off')).toContainText('pas d’agents');
  await expect(page.getByTestId('evo-heat')).toHaveCount(0);
  // The produced and the read are estimates (≈) of the partitions each broker leads: every row has its cells and says ≈. (`streams` has no
  // agent and a history of estimates.)
  for (const measure of ['produced', 'read']) {
    await page.goto(`/c/streams?map=evolution&measure=${measure}`);
    await expect(page.getByTestId('evo-heat').getByTestId('heat-cell').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('evo-note-estimated')).toContainText('estimé sans agent');
    await expect(page.getByTestId('heat-na')).toHaveCount(0);
    const values = await page.getByTestId('heat-value').allTextContents();
    expect(values.length, measure).toBeGreaterThan(3);
    for (const v of values) expect(v, measure).toMatch(/^≈ /);
  }
  await expect(page.getByTestId('evo-note-read')).toContainText('RackAwareReplicaSelector');
  // Where the consumers read from a replica of their rack (`demo`), no read is given to a leader: the rows are empty, the produced is not.
  await page.goto('/c/demo?map=evolution&measure=read');
  await expect(page.getByTestId('heat-na').first()).toHaveText('aucune donnée', { timeout: 30_000 });
  await page.goto('/c/demo?map=evolution&measure=produced');
  await expect(page.getByTestId('evo-heat').getByTestId('heat-cell').first()).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('heat-value').first()).toHaveText(/^≈ /);
});

test('with agents the produced is the agent’s, and the broker whose agent is silent has its estimate', async ({ page }) => {
  test.setTimeout(150_000);
  await agentsRead(page, 'agents');
  await page.goto('/c/agents?map=evolution&measure=produced&unit=bytes');
  const heat = page.getByTestId('evo-heat');
  await expect(heat.locator('[data-key="b1"]').getByTestId('heat-cell').first()).toBeVisible({ timeout: 30_000 });
  await expect(heat.locator('[data-key="b1"]').getByTestId('heat-value')).not.toContainText('≈');
  await expect(heat.locator('[data-key="b3"]').getByTestId('heat-value')).toContainText('≈ ', { timeout: 30_000 });
  await expect(heat.locator('[data-key="b3"]')).toHaveAttribute('data-empty', 'false');
});

test('a big cluster has thin rows', async ({ page }) => {
  test.setTimeout(90_000);
  await page.goto('/c/dense?map=evolution&measure=replicas');
  await expect(page.getByTestId('evo-heat')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('heat-row')).toHaveCount(96);
  expect(await page.getByTestId('heat-row').first().evaluate((e) => Math.round(e.getBoundingClientRect().height))).toBeLessThanOrEqual(12);
  // Nothing sticks out at 1280 px.
  await page.setViewportSize({ width: 1280, height: 900 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
