import { test, expect, type Page, type Route } from '@playwright/test';
import { during, login, scenario } from './helpers';
import { domain, showColumns } from './frame-helpers';

// The overview of the physical domain (0.59): the drawing of the racks and brokers, its table, its column, its band of figures.
test.use({ viewport: { width: 1500, height: 950 } });

test.beforeEach(async ({ page }) => {
  await login(page);
});

const T = 1_000_000_000_000;

/** What the cards read of the bytes (`grid`, `broker_est`, a counter that needs two readings): the page waits for it before judging a figure. */
async function volumeRead(page: Page, cluster: string) {
  await expect
    .poll(
      async () => {
        const to = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${cluster}/grid?kind=broker_est&key=1|bytes_in&from=${to - 900_000}&to=${to}&cols=1`);
        return r.ok() ? ((await r.json()).rows?.[0]?.cells?.[0] ?? null) : null;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .not.toBeNull();
}

/** A map rewritten by the test: `edit` gets the brokers, in the order of the machines. */
async function rewriteMap(page: Page, cluster: string, edit: (brokers: Record<string, any>[], map: any) => void) {
  await page.route(`**/api/v1/clusters/${cluster}/map*`, async (route: Route) => {
    const res = await route.fetch();
    const map = await res.json();
    edit(map.racks.flatMap((d: any) => d.machines).flatMap((m: any) => m.brokers), map);
    await route.fulfill({ response: res, json: map });
  });
}

/** A broker on the drawing (big or small tile), its frame, its line in the table and one cell of it. */
const tile = (page: Page, id: number) => page.getByTestId(`board-broker-${id}`);
const frame = (page: Page, id: number) => tile(page, id).locator('rect.frame');
const tiles = (page: Page) => page.locator('[data-testid^="board-broker-"]');
const cell = (page: Page, id: number, col: string) => page.getByTestId(`board-row-${id}`).locator(`td[data-col="${col}"]`);
/** What the column on the right says of the object chosen. */
const column = (page: Page) => page.getByRole('complementary');
const READ_ESTIMATED = 'Lu estimé d’après la hausse des positions des consumer groups';

/** The lot of the brokers rewritten by the test: the values and what stands out are judged by the server. */
async function rewriteLot(page: Page, cluster: string, edit: (brokers: Record<string, any>[]) => void) {
  await page.route(`**/api/v1/clusters/${cluster}/brokers/lot*`, async (route: Route) => {
    const res = await route.fetch();
    const lot = await res.json();
    if (new URL(route.request().url()).searchParams.get('by') === 'broker') edit([...lot.brokers].sort((a: any, b: any) => a.id - b.id));
    await route.fulfill({ response: res, json: lot });
  });
}

test('without agents: the disk, the leaders and the replicas, no CPU, the produced and the read said estimated', async ({ page }) => {
  // `streams` has no agent and a history of estimates (a counter needs a slice of 5 minutes before it says anything).
  await volumeRead(page, 'streams');
  await page.goto('/c/streams');
  await expect(tile(page, 1)).toContainText(/\d+\/\d+/);
  await expect(tile(page, 1)).toContainText('%');
  // The cards are the ones of the brokers: all of them.
  await expect(tiles(page)).toHaveCount(12);
  await page.goto('/c/streams?as=table');
  await showColumns(page, 'board-table', 'leaders', 'replicas', 'cpu', 'out', 'disk');
  await expect(cell(page, 1, 'disk')).toContainText('%');
  await expect(cell(page, 1, 'leaders')).toHaveText(/\d+/);
  await expect(cell(page, 1, 'replicas')).toHaveText(/\d+/);
  // No CPU without an agent.
  await expect(cell(page, 1, 'cpu')).toHaveText('–');
  await expect(cell(page, 1, 'in')).toHaveAttribute('aria-description', 'estimé');
  await expect(cell(page, 1, 'out')).toHaveAttribute('aria-description', READ_ESTIMATED);
});

test('the disk takes its colour from the thresholds of the alert', async ({ page }) => {
  let ids: number[] = [];
  await rewriteLot(page, 'banc', (brokers) => {
    ids = brokers.slice(0, 4).map((b) => b.id);
    [0.5, 0.9, 0.97].forEach((v, i) => (brokers[i].cells.disk = { value: v, estimated: false, uneven: false }));
    delete brokers[3].cells.disk;
  });
  await rewriteMap(page, 'banc', (brokers) => {
    for (const b of brokers) if (b.id === 4) Object.assign(b, { disk_total: -1, disk_usable: -1 });
  });
  await page.goto('/c/banc?by=disk&as=table');
  await showColumns(page, 'board-table', 'disk');
  await expect(cell(page, 1, 'disk')).toBeVisible();
  const [a, b, c, d] = ids;
  expect(d).toBe(4);
  await expect(cell(page, a, 'disk')).toContainText('50 %');
  await expect(cell(page, b, 'disk').locator('span.warn')).toContainText('90 %');
  await expect(cell(page, c, 'disk').locator('span.bad')).toContainText('97 %');
  await expect(cell(page, d, 'disk')).toContainText('–');
  const colour = (id: number) => cell(page, id, 'disk').locator('.meter > span').evaluate((e) => getComputedStyle(e).color);
  expect(new Set(await Promise.all([colour(a), colour(b), colour(c)])).size).toBe(3);
  // A disk of 90 % stands out on the drawing, a disk of 50 % does not.
  await page.goto('/c/banc?by=disk');
  await expect(frame(page, b)).toHaveClass(/\bhot\b/);
  await expect(frame(page, c)).toHaveClass(/\bred\b/);
  await expect(frame(page, a)).not.toHaveClass(/\b(hot|red)\b/);
});

test('with agents: the produced is exact, the broker whose agent is silent says it and falls back to an estimate', async ({ page }) => {
  await volumeRead(page, 'agents');
  await page.goto('/c/agents?as=table');
  await showColumns(page, 'board-table', 'out');
  await expect(cell(page, 3, 'in')).toHaveAttribute('aria-description', 'estimé');
  await expect(cell(page, 3, 'out')).toHaveAttribute('aria-description', READ_ESTIMATED);
  for (const col of ['in', 'out']) {
    await expect(cell(page, 1, col)).toContainText(/\d/);
    await expect(cell(page, 1, col)).not.toHaveAttribute('aria-description', /estimé/);
  }
  // Broker 3: the agent is silent; the column says it and since when.
  await page.goto('/c/agents?lu=broker:3');
  await expect(column(page)).toContainText(/agent muet depuis \d\d:\d\d/);
  await page.goto('/c/agents?lu=broker:1');
  await expect(column(page)).toContainText('broker 1');
  await expect(column(page)).not.toContainText('agent muet');
});

test('a broker that is offline is marked, says since when, and its figures are "–"', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  for (const id of [5, 6, 7, 8]) {
    await expect(frame(page, id)).toHaveClass(/\blost\b/);
    await expect(tile(page, id)).toContainText('absent');
    await expect(tile(page, id)).toContainText(/depuis \d\d:\d\d/);
    await expect(tile(page, id)).not.toContainText('perdu');
  }
  await expect(frame(page, 1)).not.toHaveClass(/\blost\b/);
  await expect(tile(page, 1)).not.toContainText('absent');
  await page.goto(`/c/demo?at=${during(s)}&as=table`);
  await showColumns(page, 'board-table', 'out', 'disk');
  for (const id of [5, 6, 7, 8]) {
    await expect(cell(page, id, 'state').locator('[data-state]')).toHaveAttribute('data-state', 'lost');
    for (const col of ['in', 'out', 'disk']) await expect(cell(page, id, col)).toHaveText('–');
  }
  // At a date in the past the estimate of the partitions of a broker is read at that date: estimated, for a cluster without agents.
  await expect(cell(page, 1, 'in')).toHaveAttribute('aria-description', 'estimé', { timeout: 30_000 });
  // `demo` reads from the replica of the rack (RackAwareReplicaSelector): no read is given to a leader.
  await expect(cell(page, 1, 'out')).toHaveText('–');
});

test('a hot point has its words and its amber edge; it is off on a broker that does not stand out', async ({ page }) => {
  let ids: number[] = [];
  await rewriteLot(page, 'banc', (brokers) => {
    ids = brokers.map((b) => b.id);
    for (const b of brokers) for (const m of ['leaders', 'replicas']) if (b.cells[m]) b.cells[m].uneven = false;
    brokers[0].cells.leaders = { value: brokers[0].cells.leaders.value * 3, estimated: false, uneven: true, out: 'over', times: 3 };
  });
  await page.goto('/c/banc?by=leaders');
  await expect(tile(page, 1)).toBeVisible();
  const [id, other] = [ids[0], ids[5]];
  await expect(tile(page, id)).toContainText('3 × les leaders');
  await expect(frame(page, id)).toHaveClass(/\bhot\b/);
  await expect(frame(page, other)).not.toHaveClass(/\bhot\b/);
  const edge = (n: number) => frame(page, n).evaluate((e) => getComputedStyle(e).stroke);
  expect(await edge(id)).not.toBe(await edge(other));
});

test('a figure that stands out on a cluster at rest is no hot point: the screen judges nothing the server has not', async ({ page }) => {
  // The floor of the server (a median of 1 at least) is the one that says `uneven`: see TestBrokerLots.
  await rewriteLot(page, 'banc', (brokers) => {
    for (const b of brokers) for (const m of ['leaders', 'replicas']) b.cells[m] = { value: b.id === 1 ? 5 : 0, estimated: false, uneven: false, ...(b.id === 1 ? { out: 'over' } : {}) };
  });
  await page.goto('/c/banc?by=leaders');
  await expect(tile(page, 1)).toBeVisible();
  await expect(page.locator('[data-testid^="board-broker-"] rect.frame.hot')).toHaveCount(0);
});

test('a small tile (36 brokers): the number and its measure, the values in the column, no words', async ({ page }) => {
  test.setTimeout(90_000);
  // `large` has 36 brokers.
  await page.goto('/c/large');
  await expect(tiles(page)).toHaveCount(36, { timeout: 40_000 });
  await expect(tile(page, 1).locator('text').first()).toHaveText('1');
  await expect(tile(page, 1)).not.toContainText('du débit');
  expect((await frame(page, 1).boundingBox())!.width).toBeLessThan(190);
  // The legend stands under the drawing, in its card.
  await expect(page.getByTestId('board-card')).toContainText(/écrit par s|écrit, sur/);
  await tile(page, 2).click();
  await expect(column(page)).toContainText('broker 2');
  await expect(column(page)).toContainText('Écrit, lu / s');
  await expect(column(page)).toContainText('Leaders / réplicas');
  await expect(column(page)).toContainText('Disque');
});

test('at 1920 px the full tile says its share, its stop is said in words, and the legend is that of the mock-up', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto('/c/banc');
  await expect(tile(page, 1)).toContainText('broker 1');
  const plan = page.getByTestId('board-card');
  for (const word of ['écrit, sur 24 h', 'lu, sur 24 h', '≥ 2 × ses voisins', 'leaders / réplicas', 'processeur', 'contrôleur']) await expect(plan).toContainText(word);
  await page.goto('/c/banc?as=table');
  for (const id of [1, 5, 12]) await expect(cell(page, id, 'loss')).toHaveText(/\S{3,}/);
  await page.goto('/c/banc?lu=broker:1');
  await expect(column(page)).toContainText('S’il s’arrête');
  // With agents the figures are exact.
  await page.goto('/c/agents?as=table');
  await expect(cell(page, 1, 'in')).toContainText(/\d/);
  await expect(cell(page, 1, 'in')).not.toHaveAttribute('aria-description', 'estimé');
});

test('the legend tells the drawing, and the axis of the load says when there is no agent', async ({ page }) => {
  await page.goto('/c/banc');
  const plan = page.getByTestId('board-card');
  await expect(plan).toContainText('≥ 2 × ses voisins');
  await expect(plan).toContainText('contrôleur');
  await expect(page.getByRole('button', { name: /Charge.*Aucun agent ne le mesure/ })).toBeDisabled();
  await expect(plan).not.toContainText('occupé à moins de');
  await page.goto('/c/agents');
  await expect(page.getByRole('button', { name: /^Charge/ })).toBeEnabled();
  await expect(page.getByRole('button', { name: /Aucun agent ne le mesure/ })).toHaveCount(0);
});

test('the racks and the hosts are named by their kind and their picture; the selector of what the map shows is gone', async ({ page }) => {
  await page.goto('/c/banc');
  const rack = page.getByTestId('board-rack-dc-a');
  await expect(rack).toContainText('rack dc-a');
  await expect(rack).toContainText('kafka-a');
  const picto = (nth: number) => rack.locator('svg.picto').nth(nth).innerHTML();
  // The picture of the rack, then that of the host, then that of the broker: three different drawings.
  expect(new Set([await picto(0), await picto(1), await tile(page, 1).locator('svg.picto').first().innerHTML()]).size).toBe(3);
  await expect(page.getByTestId('map-show')).toHaveCount(0);
  await expect(page.getByTestId('brokers-volume')).toHaveCount(0);
  // The controller leader, on one tile only (the voters are faded).
  await expect(page.locator('[data-testid^="board-broker-"] g:not(.voter)[aria-description="contrôleur"]')).toHaveCount(1);
});

test('the views choose the drawing, the time or the table in the address, and nothing is on two lines at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/banc');
  await expect(page.getByTestId('board-view-drawing')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('board-plan')).toBeVisible();
  // The line of the choices holds on one line.
  const middles = await page.getByTestId('board-line').evaluate((e) =>
    [...e.children].filter((c) => (c as HTMLElement).offsetParent !== null).map((c) => c.getBoundingClientRect()).map((r) => r.top + r.height / 2),
  );
  expect(middles.length).toBeGreaterThan(1);
  expect(Math.max(...middles) - Math.min(...middles)).toBeLessThan(10);
  await page.getByTestId('board-view-time').click();
  await expect(page).toHaveURL(/[?&]as=time/);
  await expect(page.getByTestId('board-plan')).toHaveCount(0);
  await page.getByTestId('board-view-table').click();
  await expect(page).toHaveURL(/[?&]as=table/);
  await expect(page.getByTestId('board-table')).toBeVisible();
  await page.getByTestId('board-view-drawing').click();
  await expect(page).not.toHaveURL(/[?&]as=/);
  await expect(page.getByTestId('board-plan')).toBeVisible();
  // On a rack, the drawing keeps its tiles, those of the rack alone.
  await page.goto('/c/banc/rack/dc-a');
  await expect(page.getByTestId('board-plan')).toBeVisible();
  await expect(tiles(page)).toHaveCount(4);
  await expect(page.getByTestId('board-view-time')).toHaveCount(0);
});

test('the band: the verdict and five figures in order, on one line at 1280 px, and neither the band nor the drawing overflows', async ({ page }) => {
  await volumeRead(page, 'streams');
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/streams');
  const band = page.getByTestId('summary-band');
  await expect(page.getByTestId('summary-band-verdict')).toContainText('12 brokers en ligne');
  const ids = await band.locator(':scope > [data-testid^="summary-"]:not([data-testid="summary-band-verdict"])').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
  expect(ids).toEqual(['summary-topics', 'summary-groups', 'summary-produced', 'summary-read', 'summary-storage']);
  await expect(page.getByTestId('summary-topics')).toContainText('partitions');
  await expect(page.getByTestId('summary-topics')).toContainText('topics');
  await expect(page.getByTestId('summary-groups')).toContainText('consumer groups');
  await expect(page.getByTestId('summary-produced')).toContainText('msg/s');
  await expect(page.getByTestId('summary-read')).not.toContainText('≈');
  await expect(page.getByTestId('summary-storage')).toContainText('sur');
  const boxes = await band.locator(':scope > *').evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((r) => ({ top: r.top, left: r.left, right: r.right })));
  expect(boxes).toHaveLength(6);
  for (const [i, b] of boxes.entries()) {
    expect(Math.abs(b.top - boxes[0].top), `block ${i} on the line`).toBeLessThan(10);
    if (i) expect(b.left, `block ${i} on the right of the previous one`).toBeGreaterThanOrEqual(boxes[i - 1].right - 1);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const plan = (await page.getByTestId('board-plan').boundingBox())!;
  const card = (await page.getByTestId('board-card').boundingBox())!;
  expect(plan.x + plan.width).toBeLessThanOrEqual(card.x + card.width + 1);
  for (const r of await tiles(page).locator('rect.frame').all()) {
    const b = (await r.boundingBox())!;
    expect(b.x + b.width).toBeLessThanOrEqual(plan.x + plan.width + 1);
  }
});

test('the verdict names the brokers that are offline, and the version of Kafka comes with the features', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  await expect(page.getByTestId('summary-band-verdict')).toContainText('Brokers 5, 6, 7 et 8 absents');
  await expect(tiles(page)).toHaveCount(12);
  await expect(page.locator('[data-testid^="board-broker-"] rect.frame.lost')).toHaveCount(4);
  // The features stand behind the lock of the gate of the versions.
  const levels = page.getByTestId('versions-levels');
  const open = async (address: string) => {
    await page.goto(address);
    await page.getByTestId('versions-features').click();
  };
  await open('/c/kafka4/versions');
  // The panel of the features: the order of the mock-up, and the quorum said whether the broker gives it or not.
  await expect(levels.locator('dt').first()).toContainText('metadata.version');
  await expect(levels.locator('dt').nth(1)).toContainText('kraft.version');
  const names = await levels.locator('dt').allTextContents();
  const place = (name: string) => names.findIndex((n) => n.startsWith(name));
  expect(place('group.version')).toBeGreaterThan(-1);
  expect(place('group.version')).toBeLessThan(place('share.version'));
  await expect(levels.locator('dd').nth(1)).toHaveText('0');
  await expect(levels.locator('dt').nth(1)).toContainText('quorum statique');
  // A date in the past does not read them, and says why.
  await open(`/c/demo/versions?at=${during(s)}`);
  await expect(levels).toContainText('Les features ne sont pas conservées dans l’historique : elles se lisent en direct seulement.');
  await open('/c/banc/versions');
  await expect(levels).toContainText('Aucun broker n’a répondu à la demande de features.');
});

// The same count on the v34 frame: on the domain Exploitation, then on the entry Alertes once the domain is open.
test.describe('the alerts under way', () => {

  test('the domain Exploitation and the entry Alertes count the alerts under way', async ({ page }) => {
    await page.goto('/c/atelier');
    await expect
      .poll(async () => (((await (await page.request.get('/api/v1/alerts?cluster=atelier')).json()).items ?? []) as { gone?: number }[]).filter((a) => !a.gone).length, { timeout: 60_000 })
      .toBeGreaterThan(0);
    await page.reload();
    const n = ((await (await page.request.get('/api/v1/alerts?cluster=atelier')).json()).items as { gone?: number }[]).filter((a) => !a.gone).length;
    await expect(page.getByTestId('dom-alerts-count')).toHaveText(String(n));
    await domain(page, 'exploitation');
    await expect(page.getByTestId('tab-alerts-count')).toHaveText(String(n));
    // The count is the cluster's own, and a cluster with none shows nothing.
    await page.goto('/c/agents');
    const own = (((await (await page.request.get('/api/v1/alerts?cluster=agents')).json()).items ?? []) as { gone?: number }[]).filter((a) => !a.gone).length;
    await domain(page, 'exploitation');
    // Since the human pass of the v34 frame the panes of the alerts stand on line 3: the entries of the domain stay in view on line 2.
    await expect(page.getByTestId('tab-alerts')).toBeVisible();
    if (own === 0) {
      await expect(page.getByTestId('dom-alerts-count')).toHaveCount(0);
      await expect(page.getByTestId('tab-alerts-count')).toHaveCount(0);
    } else {
      await expect(page.getByTestId('dom-alerts-count')).toHaveText(String(own));
      await expect(page.getByTestId('tab-alerts-count')).toHaveText(String(own));
    }
  });
});

test('with agents: the CPU of the broker, that of its machine where its agent says none, and the memory of its machine', async ({ page }) => {
  await volumeRead(page, 'agents');
  const to = Date.now();
  await expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/agents/grid?kind=broker_metric&key=1|process_cpu&from=${to - 900_000}&to=${to}&cols=1`);
        return r.ok() ? ((await r.json()).rows?.[0]?.cells?.[0] ?? null) : null;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .not.toBeNull();
  await page.goto('/c/agents?by=load');
  await expect(tile(page, 1)).toContainText(/\d %/);
  await expect(tile(page, 1)).toContainText(/mémoire \d+ %/);
  // The peak of the period.
  await expect(tile(page, 1)).toContainText(/pic \d+ % en 24 h/);
  await page.goto('/c/agents?by=load&as=table');
  await showColumns(page, 'board-table', 'cpu');
  await expect(cell(page, 1, 'cpu')).toContainText('%');
  // Broker 2 exports no CPU and the agent of broker 3 is silent: both show that of their machine, kafka-a, the same figure.
  // The node_exporter of kafka-c is silent: its memory is not known.
  await expect(cell(page, 2, 'cpu')).toContainText('%');
  await expect(cell(page, 3, 'cpu')).toHaveText(((await cell(page, 2, 'cpu').textContent()) ?? '').trim());
  await page.goto('/c/agents?lu=machine:kafka-c');
  await expect(column(page)).toContainText(/Mémoire\s*–/);
  await page.goto('/c/agents?lu=machine:kafka-a');
  await expect(column(page)).toContainText(/Mémoire\s*\d+\s%/);
  // No CPU without agents.
  await page.goto('/c/banc?as=table');
  await showColumns(page, 'board-table', 'cpu');
  await expect(cell(page, 1, 'cpu')).toHaveText('–');
});

test('a CPU of 85 % is a hot point', async ({ page }) => {
  // The reading of the server comes before the grid: both say the same CPU.
  await rewriteLot(page, 'agents', (brokers) => brokers.forEach((b, i) => (b.cells.cpu = { value: i === 0 ? 0.91 : 0.2, estimated: false, uneven: false })));
  await page.route('**/api/v1/clusters/agents/grid*', async (route: Route) => {
    const url = new URL(route.request().url());
    const res = await route.fetch();
    const g = await res.json();
    const metric = url.searchParams.get('kind') === 'broker_metric';
    for (const r of g.rows ?? []) {
      delete r.now;
      r.cells = [metric ? (r.key.startsWith('1|') ? 0.91 : 0.2) : r.key.startsWith('kafka-a|') ? 0.5 : 0.3];
    }
    await route.fulfill({ response: res, json: g });
  });
  await page.goto('/c/agents?by=load');
  await expect(frame(page, 1)).toHaveClass(/\bhot\b/);
  await expect(tile(page, 1)).toContainText('91 %');
  await expect(tile(page, 1).locator('text.bad', { hasText: 'à bout de souffle' })).toBeVisible();
  await expect(frame(page, 4)).not.toHaveClass(/\b(hot|red)\b/);
});

test('the page of a broker with agents: the throughput, exact or estimated, each with a bubble', async ({ page }) => {
  await volumeRead(page, 'agents');
  await page.goto('/c/agents/b/1');
  const head = page.getByTestId('broker-description-top');
  const traffic = page.getByTestId('broker-description-traffic');
  await expect(head).toContainText(/leaders|dirigées|menées/);
  await expect(traffic.locator('b')).toContainText('/s');
  await expect(traffic.locator('b')).not.toContainText('≈');
  await expect(traffic).toContainText(/lus/);
  await traffic.hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur exacte, mesurée par un agent');
  // The broker whose agent is silent says why, and falls back to an estimate for what it takes in.
  await page.goto('/c/agents/b/3');
  await expect(traffic.locator('b')).toContainText('≈');
  await expect(traffic).toContainText(/≈[^≈]*lus/);
  await traffic.hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur estimée : la hausse des positions');
  // The CPU of the process and the memory of its machine, in the Health pane.
  await page.goto('/c/agents/b/1?tab=health&lu=cpu');
  await expect(page.getByTestId('broker-health-side')).toContainText(/Processeur du broker\s*\d+\s%/, { timeout: 30_000 });
  await expect(page.getByTestId('broker-health-side')).toContainText(/Mémoire de la machine\s*\d+\s%/);
});

test('the page of a broker without agents: the produced is an estimate, and Health has no CPU and no RAM', async ({ page }) => {
  await volumeRead(page, 'streams');
  await page.goto('/c/streams/b/1');
  const traffic = page.getByTestId('broker-description-traffic');
  await expect(traffic.locator('b')).toContainText('≈', { timeout: 30_000 });
  await expect(traffic).toContainText(/≈[^≈]*lus/);
  await traffic.hover();
  await expect(page.locator('#tip-bubble')).toContainText('Valeur estimée : messages/s');
  await expect(page.locator('#tip-bubble')).toContainText('Valeur estimée : la hausse des positions');
  // Without an agent the processor and the memory are unknown, never a figure.
  await page.goto('/c/streams/b/1?tab=health&lu=cpu');
  await expect(page.getByTestId('broker-health-side')).toContainText(/Processeur du broker\s*inconnu/);
  await expect(page.getByTestId('broker-health-side')).toContainText(/Mémoire de la machine\s*inconnu/);
});
