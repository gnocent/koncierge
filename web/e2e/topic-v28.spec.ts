import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { topicTab } from './donnees-helpers';
import { piece } from './messages-say';

// The page of a topic of v28 (lot 4): the order of the tabs, the shortcut to the flow, and the partitions with their rate.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the panes of a topic are the seven of the mock-up, and the views that were tabs are read in their pane', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream');
  const panes = page.getByRole('navigation', { name: /Volets/ }).locator('[data-testid^="topic-tab-"]');
  await expect(panes).toHaveText(['Activité', 'Description', 'Messages', 'Partitions', 'Consommateurs', 'Configuration', 'Historique']);
  await expect(page.getByTestId('topic-tab-summary')).toHaveAttribute('aria-current', 'page');
  // « Évolution du placement » and « Historique » are views of Activity; Placement is the grid of Partitions.
  await topicTab(page, 'curves');
  await expect(page).toHaveURL(/tab=activity&view=curves/);
  // The curves stand in place of the drawing, with the way back; the lines by partition unfold in the drawing itself.
  await expect(page.getByTestId('topic-past-curves-back')).toHaveText('← Revenir au dessin');
  await topicTab(page, 'history');
  await expect(page.getByTestId('topic-past-parts')).toHaveAttribute('aria-pressed', 'true');
  await expect(page).toHaveURL(/tab=activity(?!.*view=curves).*parts=1/);
  await expect(page.getByTestId('topic-tab-curves')).toContainText('Courbes');
  await page.getByTestId('topic-tab-partitions').click();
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
  // In the box of links of the topic (0.59), with the picto of the flow.
  const link = page.getByTestId('topic-flow-physical');
  await expect(link).toContainText('Flux');
  await expect(link.locator('[data-icon]')).toHaveAttribute('data-icon', 'flow');
  await link.click();
  await expect(page).toHaveURL(/\/c\/demo\/flow\?.*topic=clickstream/);
});

test('a large topic lists sixty partitions and says how many others there are, which a click shows', async ({ page }) => {
  await page.goto('/c/timeline/t/wide.events?tab=partitions&form=table');
  const rows = page.locator('[data-testid^="partition-row-"]');
  await expect(rows).toHaveCount(60);
  await expect(page.getByTestId('partitions-show-all')).toContainText(/Afficher les 1.140 autres/);
  await page.getByTestId('partitions-show-all').click();
  await expect(rows).toHaveCount(1200);
  await expect(page.getByTestId('partitions-show-all')).toHaveCount(0);
});

test('the list of the partitions is exported: one line each, with the rate and the size', async ({ page }) => {
  await page.goto('/c/demo/t/clickstream?tab=partitions&form=table');
  await expect(page.getByTestId('partition-row-0')).toBeVisible();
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

test('the messages have no choice of range and no strip of offsets: the curve of the day keeps its 24 h', async ({ page }) => {
  const span = async () => {
    await piece(page, 'what').click();
    const strip = page.getByTestId('messages-day-curve');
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
    // The period of the band does not read the messages: the curve stays on the last day.
    expect(await span(), `${hours} h`).toBe(24 * 3_600_000);
  }
  // A range in the address is not a choice any more.
  await page.goto('/c/demo/t/clickstream?tab=messages&win=1h&range=72h');
  expect(await span()).toBe(24 * 3_600_000);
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

test('the lag in time of a consumer is the age of its oldest unread message, as served, in one column; unknown is a dash', async ({ page }) => {
  const readers = [
    { group: 'dated', state: 'Stable', health: 'warn', members: 1, rate: 10, lag: 6000, behind: { lo: 540_000, hi: 660_000, age: 600_000 } },
    { group: 'open', state: 'Stable', health: 'warn', members: 1, rate: 10, lag: 6000, behind: { lo: 540_000, age: 600_000, open: true } },
    // Not dated: its age is not known, whatever it reads.
    { group: 'undated', state: 'Stable', health: 'warn', members: 1, rate: 10, lag: 100 },
    { group: 'up-to-date', state: 'Stable', health: 'ok', members: 1, rate: 3, lag: 0 },
  ];
  await page.route('**/clusters/demo/topics/clickstream/groups*', (route) => route.fulfill({ json: { items: readers } }));
  await page.goto('/c/demo/t/clickstream?tab=consumers&form=table');
  const delay = (g: string) => page.getByTestId(`consumer-${g}`).getByTestId('consumer-delay');
  await expect(delay('dated')).toHaveText('10 min');
  await expect(delay('open')).toHaveText('plus de 10 min');
  await expect(delay('undated')).toHaveText('–');
  await expect(delay('up-to-date')).toHaveText('à jour');
  await delay('dated').hover();
  await expect(page.locator('#tip-bubble')).toContainText('plus ancien message non lu');
  const heads = page.getByTestId('topic-consumers').locator('th');
  await expect(heads.filter({ hasText: 'Plus ancien' })).toHaveCount(1);
  await expect(heads.filter({ hasText: 'Âge du plus ancien non lu' })).toHaveCount(0);
});

test('the groups of the messages open with the pictogram of the consumers and an arrow', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=messages');
  // Who reads a message is known from a reading: the piece « lus par » then holds the groups and their links.
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(piece(page, 'readers')).not.toContainText('positions lues avec les messages');
  await piece(page, 'readers').click();
  const link = page.getByTestId('messages-readers-panel').getByRole('link', { name: /analytics/ });
  await expect(link).toBeVisible();
  await expect(link).toContainText('↗');
  await expect(link.getByTestId('curve-icon')).toHaveAttribute('data-icon', 'people');
  await expect(link).toHaveAttribute('href', /\/g\/analytics/);
});

test('the active consumers of a partition are read in the columns of the period, for this topic only', async ({ page }) => {
  const topic = 'commandes.v1.validees';
  const asked = page.waitForRequest((r) => r.url().includes('kind=part_readers') && r.url().includes(`topic=${topic}`));
  await page.goto(`/c/${REPLAY}/t/${topic}?tab=partitions&win=7d`);
  expect(new URL((await asked).url()).searchParams.get('cols')).toBe('84');
});

test('the series of the partitions say why they are not there when the grid fails', async ({ page }) => {
  await page.route('**/clusters/demo/grid?*', (route) => route.fulfill({ status: 500, json: { error: 'the series are gone' } }));
  await page.goto('/c/demo/t/clickstream?tab=partitions&view=table');
  await expect(page.getByTestId('partitions-series-error')).toContainText('Erreur', { timeout: 30_000 });
  // The table is there all the same, with its own size in text.
  await expect(page.getByTestId('partition-row-0')).toBeVisible();
});
