import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { screen } from './frame-helpers';
import { problems } from './physique-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The tile of a consumer group in the view by size. */
const tile = (page: Page, name: string) => page.locator(`[data-testid="groups-tile"][aria-label="${name}"]`);

const area = (page: Page, name: string) => tile(page, name).locator('rect.edge').evaluate((e) => e.getBoundingClientRect().width * e.getBoundingClientRect().height);

/** What the last reading of the rate of a group said, for the failure to say it (T16.20: a test that waited the whole minute for it and gave no value). */
let lastRead = 'not read';
test.afterEach(async ({}, info) => {
  if (info.status !== info.expectedStatus) info.annotations.push({ type: 'rate-seen', description: lastRead });
  lastRead = 'not read';
});

/** The rate of a group is known after two readings of its commits: not at the first ones of a server that has just started. */
const rated = (page: Page, cluster: string, group: string) =>
  expect
    .poll(
      async () => {
        const g = ((await (await page.request.get(`/api/v1/clusters/${cluster}/groups?q=${group}`)).json()).items ?? []).find((x: { name: string }) => x.name === group);
        lastRead = `${new Date().toISOString()} ${group}: ${g ? `rate ${JSON.stringify(g.rate)}, lag ${JSON.stringify(g.lag)}` : 'absent from the list'}`;
        return g?.rate ?? 0;
      },
      { timeout: 60_000, intervals: [1000] },
    )
    .toBeGreaterThan(0);

test('the title of the panel says how serious it is, and the configurations say their date', async ({ page }) => {
  const s = await scenario(page);
  await page.goto('/c/banc');
  await problems(page);
  await expect(page.getByTestId('issues-panel').getByRole('heading')).toContainText(/^0 à traiter, \d+ à surveiller/);
  // The reading of the configurations, its date and its gesture are on « Écarts ».
  await page.goto('/c/banc/spread');
  await page.getByTestId('config-state').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Configurations lues le');
  await page.getByTestId('config-refresh').click();
  await expect(page.getByTestId('config-refresh')).toBeEnabled();
  await page.goto(`/c/demo?at=${s.lost + 60_000}`);
  await problems(page);
  await expect(page.getByTestId('issues-panel').getByRole('heading')).toContainText(/^[1-9]\d* à traiter/);
  await expect(page.getByTestId('config-state')).toHaveCount(0);
});

test('consumers by size are tiles: the area follows the partitions, a click chooses, the sheet opens', async ({ page }) => {
  test.setTimeout(60_000); // 30 s, and the wait for the rate of the group
  await rated(page, 'banc', 'clickstream-agg');
  await page.goto('/c/banc/org?tab=groups&by=size');
  await expect(page.getByTestId('groups-by-size')).toHaveAttribute('aria-pressed', 'true');
  const list: { items: { name: string; partitions: number }[] } = await (await page.request.get('/api/v1/clusters/banc/groups?limit=100')).json();
  const [big, small] = ['clickstream-agg', 'analytics'].map((n) => list.items.find((g) => g.name === n)!).sort((a, b) => b.partitions - a.partitions);
  expect(await area(page, big.name)).toBeGreaterThanOrEqual(await area(page, small.name));

  await tile(page, 'clickstream-agg').click();
  await expect(page).toHaveURL(/lu=group/);
  await expect(page.getByTestId('groups-detail-read')).toContainText('msg/s');
  await page.getByTestId('groups-detail-sheet').click();
  await expect(page).toHaveURL(/\/c\/banc\/g\/clickstream-agg/);
});

test('the column of a late consumer group names the topics it reads, the most behind first', async ({ page }) => {
  test.setTimeout(150_000); // the age of a partition must pass a minute before the group is late
  type Row = { name: string; topics: number; topics_by_lag?: { topic: string; lag?: number }[] };
  const rows = async (cluster: string): Promise<Row[]> => (await (await page.request.get(`/api/v1/clusters/${cluster}/consumers/board`)).json()).rows ?? [];
  await expect.poll(async () => (await rows('banc')).find((r) => r.name === 'clickstream-agg')?.topics_by_lag?.length ?? 0, { timeout: 100_000, intervals: [2000] }).toBeGreaterThan(0);
  const bubble = page.locator('#tip-bubble');
  await page.goto('/c/banc/org?tab=groups&lu=group:clickstream-agg');
  await page.getByTestId('groups-detail-topics').hover();
  await expect(bubble).toContainText(/clickstream\s: [\d\s  ]+/);

  // A group that reads many topics: how many it reads, and the five most behind.
  await expect.poll(async () => (await rows('large')).some((r) => r.topics > 5 && r.topics_by_lag?.length === 5), { timeout: 40_000, intervals: [2000] }).toBe(true);
  const group = (await rows('large')).find((r) => r.topics > 5 && r.topics_by_lag?.length === 5)!;
  await page.goto(`/c/large/org?tab=groups&lu=group:${encodeURIComponent(group.name)}`);
  await expect(page.getByTestId('groups-detail-topics')).toContainText(String(group.topics));
  await page.getByTestId('groups-detail-topics').hover();
  await expect(bubble).toContainText(' : ');
  const lags = ((await bubble.textContent()) ?? '').split('\n').flatMap((l) => {
    const m = /^.+\s: ([\d\s  ]+)$/.exec(l);
    return m ? [Number(m[1].replace(/\D/g, ''))] : [];
  });
  expect(lags).toHaveLength(5);
  expect([...lags].sort((a, b) => b - a)).toEqual(lags);
});

test('no row or tile of consumers leaves its drawing or vanishes, whatever the view and the width', async ({ page }) => {
  test.setTimeout(90_000);
  const cases: [number, number, string][] = [
    [1500, 950, 'size'],
    [1500, 950, ''],
    [1100, 800, 'size'],
    [760, 800, 'size'],
    [760, 800, ''],
  ];
  for (const [width, height, by] of cases) {
    await page.setViewportSize({ width, height });
    await page.goto(`/c/large/org?tab=groups${by && `&by=${by}`}`);
    const marks = page.locator('[data-testid="groups-row"], [data-testid="groups-tile"], [data-testid="groups-family"]');
    await expect(marks.first()).toBeVisible({ timeout: 30_000 });
    const out = await marks.evaluateAll((els) => {
      const bad: string[] = [];
      for (const e of els) {
        const frame = e.closest('svg')!.getBoundingClientRect();
        const box = e.getBoundingClientRect();
        const name = `${e.getAttribute('data-testid')} ${e.getAttribute('aria-label')}`;
        if (box.left < frame.left - 1 || box.right > frame.right + 1 || box.top < frame.top - 1 || box.bottom > frame.bottom + 1) bad.push(`${name} ${Math.round(box.left)}-${Math.round(box.right)} in ${Math.round(frame.left)}-${Math.round(frame.right)}`);
        // The smallest keep enough room to be seen and clicked.
        if (box.width < 3 || box.height < 3 || box.width * box.height < 100) bad.push(`${name} ${Math.round(box.width)}×${Math.round(box.height)}`);
      }
      return bad;
    });
    expect(out, `${width}×${height} by ${by || 'consumer group'}`).toEqual([]);
  }
});

/** The topics of `banc`, the most produced first, as the blocks ask for them. The rate is known after two readings of the end offsets (15 s): not at the first ones of a server that has just started. */
const byProduced = async (page: Page): Promise<{ name: string; rate?: number }[]> =>
  (await (await page.request.get('/api/v1/clusters/banc/topics?sort=rate&desc=true&limit=150')).json()).items ?? [];

test('topics are a map by default, and a tile chooses its topic, whose detail opens its sheet', async ({ page }) => {
  test.setTimeout(60_000); // 30 s, and the wait for the rate of the topics
  await page.goto('/c/banc/org?tab=topics');
  await expect(page.getByTestId('org-blocks')).toBeVisible();
  await expect(page.getByTestId('org-topic-orders')).toBeVisible();
  await expect.poll(async () => (await byProduced(page))[0]?.rate ?? 0, { timeout: 40_000, intervals: [1000] }).toBeGreaterThan(0);
  await page.getByTestId('org-by-produced').click();
  // Every topic keeps its tile whatever the axis: the surface follows the size.
  await expect(page.getByTestId(`org-topic-${(await byProduced(page))[0].name}`)).toBeVisible();
  await page.getByTestId('org-by-size').click();
  await page.getByTestId('org-topic-orders').click();
  await expect(page.getByTestId('org-topic-orders')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('topic-detail-sheet').click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/orders/);
});

test('the map draws the biggest of a large cluster, and says how many are left out', async ({ page }) => {
  test.setTimeout(90_000);
  const asked: URL[] = [];
  page.on('request', (r) => {
    if (/\/clusters\/large\/topics\?.*rows=short/.test(r.url())) asked.push(new URL(r.url()));
  });
  await page.goto('/c/large/org?tab=topics');
  // 25 000 topics: under load the first drawing can take more than the 5 s of a check.
  await expect(page.getByTestId('org-blocks')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('org-blocks-note')).toContainText(/10.000 plus gros sur 2\d.\d{3}/);
  const first = asked[0].searchParams;
  expect([first.get('limit'), first.get('sort'), first.get('desc')]).toEqual(['10000', 'bytes', 'true']);
  await page.getByTestId('org-blocks-rest').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page).toHaveURL(/sort=bytes/);
});

test('the smallest topics of a large cluster are one drawing: the pointer names each, a click chooses it', async ({ page }) => {
  test.setTimeout(90_000);
  await page.goto('/c/large/org?tab=topics');
  const together = page.getByTestId('org-topics-together');
  await expect(together).toBeVisible({ timeout: 60_000 });
  // An element for each of the 10,000 held the browser for seconds at every reading.
  const drawn = page.locator('[data-testid^="org-topic-"]');
  expect(await drawn.count()).toBeGreaterThan(500);
  expect(await drawn.count()).toBeLessThan(3000);
  // A place that one of the small ones covers.
  const spot = await together.evaluate((g) => {
    const b = g.getBoundingClientRect();
    for (let y = b.bottom - 20; y > b.top; y -= 3) for (let x = b.right - 20; x > b.left; x -= 3) if (g.contains(document.elementFromPoint(x, y))) return { x, y };
    return null;
  });
  expect(spot).not.toBeNull();
  await page.mouse.move(spot!.x, spot!.y);
  const named = () => page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest('[data-objet]')?.getAttribute('data-objet') ?? '', spot!);
  await expect.poll(named).not.toBe('');
  const name = await named();
  await expect(page.getByTestId(`org-topic-${name}`).locator('title')).toContainText(name);
  await page.mouse.click(spot!.x, spot!.y);
  await expect.poll(() => new URL(page.url()).searchParams.get('lu')).toBe(`topic:${name}`);
  await expect(page.getByTestId('object-detail')).toContainText(name);
  // Chosen, it stays an element, with its edge, wherever the pointer goes.
  await page.mouse.move(5, 5);
  await expect(page.getByTestId(`org-topic-${name}`)).toHaveAttribute('aria-pressed', 'true');
});

test('the size in bytes is known live only: at a date the area says partitions', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/org?tab=topics&at=${after(s)}`);
  await expect(page.getByTestId('org-blocks')).toContainText('Surface : nombre de partitions');
  await page.getByTestId('org-topic-clickstream').click();
  await expect(page.getByTestId('screen')).toContainText(/Partitions\s*12/);
});

test('each view has a sorted table, and keeps it from one to the other', async ({ page }) => {
  await page.goto('/c/banc/org');
  await page.getByTestId('org-as-table').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('org-families').locator('tbody tr').first()).toBeVisible();
  await page.getByTestId('sort-lag').click();
  await expect(page).toHaveURL(/sort=lag&dir=desc/);
  await expect(page.getByTestId('org-families').locator('tbody tr').first()).toContainText('clickstream');

  await screen(page, 'org-tab-topics');
  await expect(page.getByTestId('org-topics')).toBeVisible();
  // The topics are sorted by size without asking: a first click turns the order.
  await expect(page.getByTestId('org-topics').locator('th[data-head="bytes"]')).toHaveAttribute('aria-sort', 'descending');
  await page.getByTestId('sort-bytes').click();
  await expect(page).toHaveURL(/sort=bytes&dir=asc/);
  // The consumer groups are a screen of another domain: the menu does not carry the view there (it does from a list to the other).
  await screen(page, 'org-tab-groups');
  await page.getByTestId('org-as-table').click();
  await expect(page.getByTestId('org-groups')).toBeVisible();
  await page.getByTestId('sort-read').click();
  await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toContainText('clickstream-agg');

  await page.getByTestId('org-as-blocks').click();
  await expect(page.getByTestId('groups-row').first()).toBeVisible();
  await expect(page).not.toHaveURL(/sort=/);
});

test('the filter takes a part of the name, on the blocks and on the tables of the three views', async ({ page }) => {
  await page.goto('/c/banc/org');
  await page.getByTestId('org-filter').fill('click');
  await expect(page).toHaveURL(/q=click/);
  await expect(page.locator('[data-testid^="org-family-"]')).toHaveCount(1);

  await page.goto('/c/banc/org?tab=topics');
  await page.getByTestId('org-filter').fill('RDER');
  await expect(page.locator('[data-testid^="org-topic-"]')).toHaveCount(1);
  await page.getByTestId('org-as-table').click();
  await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(1);

  await page.goto('/c/banc/org?tab=groups&as=table');
  await page.getByTestId('org-filter').fill('ana');
  await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(1);
  await expect(page.getByTestId('org-groups')).toContainText('analytics');

  await page.goto('/c/banc/org?as=table&q=nothing-like-this');
  await expect(page.getByTestId('org-no-match')).toBeVisible();
  await page.getByTestId('org-as-blocks').click();
  await expect(page.getByTestId('org-no-match')).toBeVisible();
});

// v16, piste C : « Dernière écriture », « Taille moy. » et « Purgé » de la liste des topics. `streams` a des topics écrits et des
// topics compactés (ses changelogs), et rejoue 15 minutes en 30 s : ses séries ont un passé.
test('the table of topics says the last write, the mean size and the purge, and why a compacted topic has none', async ({ page }) => {
  test.setTimeout(90_000);
  type T = { name: string; last_write?: number; mean_size?: number; purge_rate?: number };
  const list = async (query = ''): Promise<T[]> => (await (await page.request.get(`/api/v1/clusters/streams/topics?limit=200&nature=all${query}`)).json()).items ?? [];
  const written = 'orders.v2.events';
  const compacted = 'orders-enricher-orders-store-changelog';
  await expect
    .poll(async () => {
      const items = await list();
      return Boolean(items.find((x) => x.name === written)?.last_write && items.find((x) => x.name === written)?.mean_size !== undefined);
    }, { timeout: 60_000, intervals: [1000] })
    .toBe(true);
  // The compacted topics are told by the server: no mean size, no purge.
  const server = (await list()).find((x) => x.name === compacted);
  expect(server?.last_write).toBeGreaterThan(0);
  expect(server?.mean_size).toBeUndefined();
  expect(server?.purge_rate).toBeUndefined();

  await page.goto('/c/streams/org?tab=topics&as=table');
  const table = page.getByTestId('org-topics');
  await expect(table.locator('tbody tr').first()).toBeVisible();
  await page.getByTestId('org-topics-columns').click();
  for (const id of ['last_write', 'mean_size', 'purged']) await page.getByTestId(`org-topics-column-${id}`).check();
  await page.keyboard.press('Escape');
  const heads = (await table.locator('th').allInnerTexts()).map((h) => h.trim());
  const col = (label: string) => {
    const i = heads.findIndex((h) => h.startsWith(label));
    expect(i, label).toBeGreaterThan(0);
    return i;
  };
  // Side by side, in this order.
  expect([col('Taille moy.'), col('Purgé')]).toEqual([col('Dernière écriture') + 1, col('Dernière écriture') + 2]);
  const cell = (name: string, label: string) => table.locator('tbody tr').filter({ has: page.getByText(name, { exact: true }) }).locator('td').nth(col(label));

  // A topic that is written: a recent date, a size, a purge.
  await page.getByTestId('org-filter').fill(written);
  await expect(cell(written, 'Dernière écriture')).toHaveText(/^il y a \d+ (s|min)/);
  await expect(cell(written, 'Taille moy.')).toHaveText(/^\d[\d\s ,.]* (o|Kio|Mio)$/);
  await expect(cell(written, 'Purgé')).toHaveText(/msg\/s$/);

  // A compacted topic: the date stays, the two others are a dash and say why.
  await page.getByTestId('org-filter').fill(compacted);
  await expect(cell(compacted, 'Dernière écriture')).toHaveText(/^(il y a|plus de) /);
  await expect(cell(compacted, 'Taille moy.')).toHaveText('—');
  await expect(cell(compacted, 'Purgé')).toHaveText('—');
  await cell(compacted, 'Taille moy.').hover();
  await expect(page.locator('#tip-bubble')).toContainText('compacté');
  await cell(compacted, 'Purgé').hover();
  await expect(page.locator('#tip-bubble')).toContainText('compaction ne purge pas');

  // The date sorts, the most recent first, as the API orders it.
  await page.getByTestId('org-filter').fill('');
  await page.getByTestId('sort-last_write').click();
  await expect(page).toHaveURL(/sort=last_write&dir=desc/);
  const first = (await list('&sort=last_write&desc=true'))[0];
  await expect(table.locator('tbody tr').first()).toContainText(first.name);
});

// The last write, the mean size and the purge come from the live offsets: at a past date the table has no such columns.
test('the table of topics at a past date has neither the last write, nor the mean size, nor the purge', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/org?tab=topics&as=table&at=${after(s)}`);
  const table = page.getByTestId('org-topics');
  await expect(table.locator('tbody tr').first()).toBeVisible();
  const heads = (await table.locator('th').allInnerTexts()).map((h) => h.trim());
  expect(heads.some((h) => h.startsWith('Produits'))).toBe(true);
  for (const label of ['Dernière écriture', 'Taille moy.', 'Purgé']) expect(heads.some((h) => h.startsWith(label)), label).toBe(false);
  // Nor in the list of the columns.
  await page.getByTestId('org-topics-columns').click();
  await expect(page.getByTestId('org-topics-column-replication')).toBeVisible();
  for (const id of ['last_write', 'mean_size', 'purged']) await expect(page.getByTestId(`org-topics-column-${id}`)).toHaveCount(0);
});
