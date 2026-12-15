import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { expectSpark } from './communs-lag';
import { topicTab } from './donnees-helpers';

// The page of a topic of v28 (lot 4): the order of the tabs, the shortcut to the flow, and the partitions with their rate.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The axis of time that the page of the partitions reads, as the server answered it. */
const readTimeline = (page: Page) => page.waitForResponse((r) => r.url().includes('/timeline?') && r.status() === 200);

test('the panes of a topic are the seven of the mock-up, and the views that were tabs are read in their pane', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream');
  const panes = page.getByRole('navigation', { name: /Volets/ }).locator('[data-testid^="topic-tab-"]');
  await expect(panes).toHaveText(['Activité', 'Description', 'Messages', 'Partitions', 'Consommateurs', 'Configuration', 'Historique']);
  await expect(page.getByTestId('topic-tab-summary')).toHaveAttribute('aria-current', 'page');
  // « Évolution du placement » and « Historique » are views of Activity; Placement is the grid of Partitions.
  await topicTab(page, 'curves');
  await expect(page).toHaveURL(/tab=activity&view=curves/);
  // The views of Activity are icons (D3 c23): their title is the label of the button.
  await expect(page.getByTestId('topic-tab-history')).toHaveAttribute('aria-label', 'Par partition');
  await expect(page.getByTestId('topic-tab-curves')).toHaveAttribute('aria-label', 'Courbes');
  await topicTab(page, 'history');
  await expect(page).toHaveURL(/tab=activity&view=history/);
  await topicTab(page, 'placement');
  await expect(page).toHaveURL(/tab=partitions/);
  // `atelier` declares a Schema Registry: its settings carry the Schemas block.
  await page.goto('/c/demo/t/clickstream?tab=config');
  await expect(page.getByTestId('topic-tab-schemas')).toHaveCount(0);
  await page.goto('/c/atelier/t/orders');
  await topicTab(page, 'schemas');
  await expect(page).toHaveURL(/tab=config&view=schemas/);
});

test('« Voir dans le flux » has the picto of the flow and an arrow, and leads to the flow of the topic', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream');
  const link = page.getByTestId('topic-flow');
  await expect(link).toContainText('Dans le flux ↗');
  await expect(link.getByTestId('topic-flow-picto')).toHaveAttribute('data-icon', 'flow');
  await link.click();
  await expect(page).toHaveURL(/\/c\/demo\/flow\?.*topic=clickstream/);
});

test('each partition draws its produced rate on the period, from one reading of the axis of time', async ({ page }) => {
  const read = readTimeline(page);
  await page.goto('/c/demo/t/clickstream?tab=partitions&win=24h&view=table');
  const answer = await (await read).json();
  expect(new URL((await read).url()).searchParams.get('steps')).toBe('96');
  expect(answer.items.length).toBeGreaterThan(1);
  const rows = page.locator('[data-testid^="partition-row-"]');
  await expect(rows).toHaveCount(answer.items.length);
  for (const it of answer.items as { partition: number; produced: number[] }[]) {
    await expectSpark(page.getByTestId(`partition-spark-${it.partition}`), it.produced.filter((v) => v >= 0).length);
    await expect(page.getByTestId(`partition-rate-${it.partition}`)).toContainText('msg/s');
  }
  // Before the figure of the size, with a note in the bubble of the head.
  const heads = (await page.getByTestId('topic-partitions').locator('th').allInnerTexts()).map((h) => h.trim());
  expect(heads.findIndex((h) => h.startsWith('Débit produit'))).toBe(heads.findIndex((h) => h.startsWith('Taille')) - 1);
  await expect(page.getByTestId('partitions-rate-head').getByRole('note')).toHaveAttribute('aria-label', /même échelle pour toutes les lignes/);
  // The note of the producers is in their bubble, not under the table.
  await expect(page.getByTestId('partitions-producers-note')).toHaveCount(0);
});

test('on 7 days the axis is read in 84 columns, and the bubble says that the series by partition are kept 72 h', async ({ page }) => {
  const read = readTimeline(page);
  await page.goto('/c/demo/t/clickstream?tab=partitions&win=7d&view=table');
  const response = await read;
  expect(new URL(response.url()).searchParams.get('range')).toBe('7d');
  expect(new URL(response.url()).searchParams.get('steps')).toBe('84');
  await expect(page.getByTestId('partitions-rate-head').getByRole('note')).toHaveAttribute('aria-label', /gardées que 72 h/);
});

test('beyond 48 partitions the list stops at 48 and says how many others there are, which a click shows', async ({ page }) => {
  await page.goto('/c/timeline/t/wide.events?tab=partitions&view=table');
  const rows = page.locator('[data-testid^="partition-row-"]');
  await expect(rows).toHaveCount(48);
  await expect(page.getByTestId('partitions-others')).toContainText(/1.152 autres partitions · Les afficher/);
  await expect(page.getByTestId('partition-spark-0')).toBeVisible();
  await page.getByTestId('partitions-show-all').click();
  await expect(rows).toHaveCount(1200);
  await expect(page.getByTestId('partitions-others')).toHaveCount(0);
});

test('the list of the partitions is exported: one line each, with the rate and the size', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream?tab=partitions&view=table');
  const rows = await page.locator('[data-testid^="partition-row-"]').count();
  expect(rows).toBeGreaterThan(1);
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-csv').click();
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  expect(file.suggestedFilename()).toMatch(/topic-partitions.*\.csv$/);
  const lines = readFileSync(await file.path(), 'utf8').trim().split('\r\n');
  // Two comment lines, the header, then a line a partition.
  expect(lines.slice(3)).toHaveLength(rows);
  expect(lines[2]).toMatch(/^partition,leader,replicas,isr,start,end,produced_per_second,size/);
});

test('the messages have no choice of range and no strip of offsets: the axis follows the period of the band', async ({ page }) => {
  const span = async () => {
    const strip = page.getByTestId('time-strip');
    await expect(strip).toBeVisible();
    return Number(await strip.getAttribute('data-to')) - Number(await strip.getAttribute('data-from'));
  };
  await page.goto('/c/demo/t/clickstream?tab=messages');
  expect(await span()).toBe(24 * 3_600_000);
  await expect(page.locator('[data-testid^="time-range-"]')).toHaveCount(0);
  await expect(page.getByTestId('log-strip')).toHaveCount(0);
  await expect(page.getByTestId('log-before')).toHaveCount(0);
  for (const [win, hours] of [['1h', 1], ['6h', 6], ['7d', 168], ['15d', 360]] as const) {
    await page.goto(`/c/demo/t/clickstream?tab=messages&win=${win}`);
    expect(await span()).toBe(hours * 3_600_000);
  }
  // A range in the address is not a choice any more.
  await page.goto('/c/demo/t/clickstream?tab=messages&win=1h&range=72h');
  expect(await span()).toBe(3_600_000);
});

test('the partitions have the band of their rates: lowest, median and highest', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream?tab=partitions&win=24h&view=table');
  const band = page.getByTestId('partitions-band');
  await expect(band).toBeVisible();
  await expect(band.locator('path.area').first()).toBeAttached();
  await expect(band.locator('path.mid').first()).toBeAttached();
  await expect(page.getByTestId('partitions-band-figures')).toHaveText(/^maintenant : min .+ msg\/s · médiane .+ msg\/s · max .+ msg\/s$/);
});

const REPLAY = 'kafka4-replay'; // 72 hours of history (serve.sh)

test('the history of a topic draws a row a partition, on the columns of the period, and a row opens its partition', async ({ page }) => {
  test.setTimeout(300_000);
  // The replay of the cluster writes its three days in the first seconds of the server.
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${REPLAY}/curve?kind=topic_end&key=prod.commandes&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points ?? []).length : 0;
      },
      { timeout: 200_000, intervals: [2000] },
    )
    .toBeGreaterThan(0);
  const parts = ((await (await page.request.get(`/api/v1/clusters/${REPLAY}/topics/prod.commandes`)).json()).partitions ?? []).length;
  // (The plan counted 12 partitions: the replay gives six.)
  expect(parts).toBe(6);
  const asked = page.waitForRequest((r) => r.url().includes('/grid?'));
  await page.goto(`/c/${REPLAY}/t/prod.commandes?tab=curves&win=24h`);
  const q = new URL((await asked).url()).searchParams;
  expect([q.get('kind'), q.get('topic'), q.get('cols')]).toEqual(['end', 'prod.commandes', '96']);
  const heat = page.getByTestId('partition-heat');
  await expect(heat).toHaveAttribute('data-rows', String(parts), { timeout: 30_000 });
  await expect(heat).toHaveAttribute('data-others', '0');
  const rows = heat.getByTestId('heat-row');
  await expect(rows).toHaveCount(parts);
  // The columns of a period: no more than 96 cells in a row, and one scale a row (a row of its own median in its legend).
  expect(await rows.first().getByTestId('heat-cell').count()).toBeLessThanOrEqual(96);
  await expect(heat.getByTestId('heat-legend')).toContainText('médiane de la ligne');
  await expect(heat.getByTestId('heat-value').first()).toContainText('msg/s');
  // The bubble of a cell: the partition, the hour, the value and the gap to the median of the row.
  const cell = rows.nth(3).getByTestId('heat-cell').last();
  await cell.hover();
  await expect(heat.getByTestId('heat-tip')).toContainText(/partition 3.*msg\/s/s);
  // A click on the name of a row opens its partition.
  await rows.nth(5).getByTestId('heat-link').click();
  await expect(page).toHaveURL(/tab=activity.*view=curves.*partition=5/);
  await expect(page.getByTestId('curve-end')).toBeVisible();
});

test('beyond 48 partitions the heatmap draws the 48 busiest and folds the 1 152 others in a row', async ({ page }) => {
  await page.goto('/c/timeline/t/wide.events?tab=curves&win=24h');
  const heat = page.getByTestId('partition-heat');
  await expect(heat).toHaveAttribute('data-rows', '48', { timeout: 60_000 });
  await expect(heat).toHaveAttribute('data-others', '1152');
  await expect(heat.getByTestId('heat-row')).toHaveCount(49);
  const fold = heat.getByTestId('heat-row').last();
  await expect(fold).toContainText(/1.152 autres partitions/);
  await expect(page.getByTestId('partition-heat-said')).toContainText(/48 partitions tracées sur 1.200/);
  await expect(page.getByTestId('partition-heat-said')).toContainText('La dernière ligne est le maximum par pas des 1 152 autres');
  await expect(fold.getByRole('link')).toHaveCount(0);
});

test('on 15 days the heatmap says that the series by partition are kept 72 h', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream?tab=curves&win=15d');
  const heat = page.getByTestId('partition-heat');
  await expect(heat).toBeVisible();
  await expect(heat.getByTestId('heat-nohistory')).toContainText('les séries par partition ne sont gardées que 72 h', { timeout: 30_000 });
  // The words stand on one line over the hatching, not one word a line (lot 7: they took the style of the dot of a state).
  const words = await heat.getByTestId('heat-nohistory').locator('span').boundingBox();
  expect(words!.height).toBeLessThan(24);
  expect(words!.width).toBeGreaterThan(150);
});

test('the micro-curves say why they are not there: the message of the failure, not a dash alone', async ({ page }) => {
  await page.route('**/topics/clickstream/timeline?*', (route) => route.fulfill({ status: 500, json: { error: 'the readings are gone' } }));
  await page.goto('/c/demo/t/clickstream?tab=partitions&view=table');
  await expect(page.getByTestId('partitions-rate-error')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('partitions-rate-error')).toContainText('Erreur');
  await expect(page.getByTestId('partition-rate-0')).toContainText('—');
});

test('the lag in time of a consumer is its lag over its usual read rate, else over what it read on average over the period; the measured age is apart', async ({ page }) => {
  const readers = [
    // With a usual: 6,000 messages over 5 msg/s (the whole of what the group reads goes to this topic) = 20 min.
    { group: 'with-usual', state: 'Stable', health: 'warn', members: 1, rate: 10, lag: 6000, behind: { lo: 540_000, hi: 600_000 } },
    // Without: 6,000 messages over the mean of what it read of the topic over the period, 20 msg/s = 5 min.
    { group: 'without-usual', state: 'Stable', health: 'warn', members: 1, rate: 10, lag: 6000 },
    // Nothing read of it over the period and no usual: no rate, no time.
    { group: 'no-rate', state: 'Stable', health: 'warn', members: 1, rate: 0, lag: 100 },
    { group: 'up-to-date', state: 'Stable', health: 'ok', members: 1, rate: 3, lag: 0 },
  ];
  await page.route('**/clusters/demo/topics/clickstream/groups*', (route) => route.fulfill({ json: { items: readers } }));
  await page.route('**/clusters/demo/groups?*', (route) =>
    route.fulfill({
      json: { at: Date.now(), live: true, total: 1, items: [{ name: 'with-usual', rate: 10, usual: { read: { value: 5, days: 7 } } }] },
    }),
  );
  await page.route('**/clusters/demo/grid?*', (route) => {
    const keys = new URL(route.request().url()).searchParams.getAll('key');
    const rows = keys.filter((k) => k.startsWith('without-usual|')).map((key) => ({ key, cells: [20, null, 20, 20] }));
    return route.fulfill({ json: { kind: 'group_commit', from: 0, step: 900, cols: 4, speed: true, rows } });
  });
  await page.goto('/c/demo/t/clickstream?tab=consumers&view=table');
  const row = (g: string) => page.getByTestId(`consumer-${g}`);
  await expect(row('with-usual').getByTestId('consumer-delay')).toHaveText('≈ 20 min');
  await expect(row('without-usual').getByTestId('consumer-delay')).toHaveText('≈ 5 min');
  await expect(row('no-rate').getByTestId('consumer-delay')).toHaveText('—');
  await expect(row('up-to-date').getByTestId('consumer-delay')).toHaveText('à jour');
  // The tip says which rate it rests on.
  await row('with-usual').getByTestId('consumer-delay').hover();
  await expect(page.locator('#tip-bubble')).toContainText('habituel');
  await row('without-usual').getByTestId('consumer-delay').hover();
  await expect(page.locator('#tip-bubble')).toContainText('moyen');
  // The age measured is a quantity of its own, with its own head, and the other rows have none.
  await expect(page.getByTestId('topic-consumers').locator('th', { hasText: 'Âge du plus ancien non lu' })).toBeVisible();
  await expect(row('with-usual').getByTestId('consumer-behind')).toContainText('entre');
  await expect(row('without-usual').getByTestId('consumer-behind')).toHaveText('—');
});

test('the groups of the messages open with the pictogram of the consumers and an arrow', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=messages');
  const link = page.getByTestId('log-open-analytics');
  await expect(link).toBeVisible();
  await expect(link).toContainText('↗');
  await expect(link.getByTestId('curve-icon')).toHaveAttribute('data-icon', 'people');
  await expect(link).toHaveAttribute('href', /\/g\/analytics/);
});

// --- step 8: the size and the active consumers of each partition, over the period ------------------------------------

test('on three days of history each partition has the curve of its size and of its active consumers, as the grid says them', async ({ page }) => {
  test.setTimeout(300_000);
  const topic = 'commandes.v1.validees'; // six partitions, read by commandes-facturation (two members) and a manual group
  const q = (kind: string, from: number, to: number, cols: number) => `/api/v1/clusters/${REPLAY}/grid?kind=${kind}&topic=${topic}&from=${from}&to=${to}&cols=${cols}`;
  // The replay of the cluster writes its three days in the first seconds of the server: it is over when a size is held up to now.
  await expect
    .poll(async () => ((await (await page.request.get(q('part_bytes', Date.now() - 30 * 60_000, Date.now(), 1))).json()) as { rows: { cells: (number | null)[] }[] }).rows[0]?.cells[0] ?? null, {
      timeout: 200_000,
      intervals: [2000],
    })
    .not.toBeNull();
  await page.goto(`/c/${REPLAY}/t/${topic}?tab=partitions&win=24h&view=table`);
  const heads = (await page.getByTestId('topic-partitions').locator('th').allInnerTexts()).map((h) => h.trim());
  const col = (label: string) => heads.findIndex((h) => h.startsWith(label));
  expect(col('Consommateurs actifs')).toBe(col('Taille') + 1);
  expect(col('Producteurs')).toBe(col('Taille') + 2);
  for (let p = 0; p < 6; p++) {
    await expectSpark(page.getByTestId(`partition-size-spark-${p}`), await points(page, `partition-size-spark-${p}`));
    await expect(page.getByTestId(`partition-size-${p}`).locator('.now')).toHaveText(/[KMG]io|\d o|B/);
  }
  // The count of a partition is that of the groups that have it: two at most.
  for (let p = 0; p < 6; p++) {
    await expect(page.getByTestId(`partition-readers-spark-${p}`)).toBeVisible();
    const now = Number(((await page.getByTestId(`partition-readers-${p}`).locator('.now').textContent()) ?? '').replace(/\D/g, ''));
    expect(now).toBeGreaterThanOrEqual(1);
    expect(now).toBeLessThanOrEqual(2);
  }
  // Both are read in the columns of the period with `topic=`, once each.
  const asked = page.waitForRequest((r) => r.url().includes('kind=part_readers') && r.url().includes(`topic=${topic}`));
  await page.goto(`/c/${REPLAY}/t/${topic}?tab=partitions&win=7d`);
  const sent = new URL((await asked).url()).searchParams;
  expect(sent.get('cols')).toBe('84');
});

const points = async (page: import('@playwright/test').Page, id: string) => Number(await page.getByTestId(id).getAttribute('data-points'));

test('the size has its own scale in each row, the count of consumers one for all, and a cell with no measure is a gap, not a zero', async ({ page }) => {
  const cols = 12;
  const grid = (kind: string, rows: Record<string, (number | null)[]>) => ({ kind, from: Math.floor(Date.now() / 1000) - 24 * 3600, step: 7200, cols, speed: false, rows: Object.entries(rows).map(([key, cells]) => ({ key, cells })) });
  const growing = (k: number) => Array.from({ length: cols }, (_, i) => k * (i + 1));
  await page.route('**/clusters/demo/grid?*', async (route) => {
    const kind = new URL(route.request().url()).searchParams.get('kind');
    if (kind === 'part_bytes') return route.fulfill({ json: grid(kind, { 'clickstream/0': growing(1_000), 'clickstream/1': growing(1_000_000_000), 'clickstream/2': Array(cols).fill(null) }) });
    if (kind === 'part_readers') {
      const dip = Array.from({ length: cols }, (_, i) => (i === 5 ? 1 : 2));
      const unknown = Array.from({ length: cols }, (_, i) => (i < 4 ? null : 2));
      return route.fulfill({ json: grid(kind, { 'clickstream/0': dip, 'clickstream/1': unknown, 'clickstream/2': Array(cols).fill(null) }) });
    }
    return route.continue();
  });
  await page.goto('/c/demo/t/clickstream?tab=partitions&win=24h&view=table');
  const path = (id: string) => page.getByTestId(id).locator('path.ln').getAttribute('d');
  await expect(page.getByTestId('partition-size-spark-0')).toBeVisible({ timeout: 30_000 });
  // A thousand bytes and a thousand million: the same curve, each on its own scale.
  expect(await path('partition-size-spark-0')).toBe(await path('partition-size-spark-1'));
  // The count of consumers has one scale: a row that is all 2 stands higher than a dip to 1.
  await expect(page.getByTestId('partition-readers-spark-0')).toHaveAttribute('data-points', String(cols));
  await expect(page.getByTestId('partition-readers-spark-1')).toHaveAttribute('data-points', String(cols - 4));
  await expect(page.getByTestId('partition-readers-1').locator('.now')).toHaveText('2');
  // Nothing known: no curve with points, and a dash.
  await expect(page.getByTestId('partition-readers-spark-2')).toHaveAttribute('data-points', '0');
  await expect(page.getByTestId('partition-readers-2').locator('.now')).toHaveText('—');
  // The size a partition has now stays the one of the list, in text.
  await expect(page.getByTestId('partition-size-0').locator('.now')).not.toHaveText('');
});

test('the series of the partitions say why they are not there when the grid fails', async ({ page }) => {
  await page.route('**/clusters/demo/grid?*', (route) => route.fulfill({ status: 500, json: { error: 'the series are gone' } }));
  await page.goto('/c/demo/t/clickstream?tab=partitions&view=table');
  await expect(page.getByTestId('partitions-series-error')).toContainText('Erreur', { timeout: 30_000 });
  // The table is there all the same, with its own size in text.
  await expect(page.getByTestId('partition-row-0')).toBeVisible();
});
