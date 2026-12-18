import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { screen } from './frame-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

const area = (page: Page, id: string) => page.getByTestId(id).evaluate((e) => e.getBoundingClientRect().width * e.getBoundingClientRect().height);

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
  await expect(page.getByTestId('issues-panel')).toContainText('Éléments à risque');
  await expect(page.getByTestId('issues-panel')).not.toContainText('Problèmes majeurs');
  await expect(page.getByTestId('config-state')).toContainText('Configurations lues le');
  await page.getByTestId('config-refresh').click();
  await expect(page.getByTestId('config-refresh')).toBeEnabled();
  await page.goto(`/c/demo?at=${s.lost + 60_000}`);
  await expect(page.getByTestId('issues-panel')).toContainText('Problèmes majeurs identifiés');
  await expect(page.getByTestId('config-state')).toHaveCount(0);
});

test('consumers are blocks by default: the area follows the chosen measure', async ({ page }) => {
  test.setTimeout(60_000); // 30 s, and the wait for the rate of the group
  await rated(page, 'banc', 'clickstream-agg');
  await page.goto('/c/banc/org?tab=groups');
  await expect(page.getByTestId('org-by-size')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('org-blocks')).toBeVisible();

  await page.getByTestId('org-by-lag').click();
  await expect(page).toHaveURL(/by=lag/);
  // The most behind is the biggest, the one up to date is not drawn.
  await expect(page.getByTestId('org-group-clickstream-agg')).toBeVisible();
  // A block takes the level of its group. The stopped group with a lag is to watch whatever the
  // time, its retention being far (v0.42, choice A); the one that grows is not: the simulator's clock
  // decides (ok, then warn, then bad once enough readings tell that its lag grows), so its state is not
  // asserted here.
  await expect(page.getByTestId('org-group-analytics')).toHaveAttribute('data-state', 'warn');
  await expect(page.getByTestId('org-group-billing')).toHaveCount(0);
  await expect(page.getByTestId('org-blocks-note')).toContainText('à zéro');
  expect(await area(page, 'org-group-clickstream-agg')).toBeGreaterThan(await area(page, 'org-group-analytics'));

  await page.getByTestId('org-by-read').click();
  await expect(page).toHaveURL(/by=read/);
  await expect(page.getByTestId('org-group-clickstream-agg')).toContainText('msg/s');
  await page.getByTestId('org-group-clickstream-agg').click();
  await expect(page).toHaveURL(/\/c\/banc\/g\/clickstream-agg/);
});

test('a block of consumers names the topics its group reads, the most behind first, in every measure', async ({ page }) => {
  test.setTimeout(90_000); // 60 s, and the wait for the rate of the group
  await rated(page, 'banc', 'clickstream-agg');
  const bubble = page.locator('#tip-bubble');
  for (const by of ['lag', 'size', 'read']) {
    await page.goto(`/c/banc/org?tab=groups&by=${by}`);
    await page.getByTestId('org-group-clickstream-agg').hover();
    await expect(bubble).toContainText('Topics lus :');
    await expect(bubble).toContainText(/clickstream · [\d\s  ]+ de retard/);
  }

  // A group that reads many topics: the five most behind, then how many others.
  type Row = { name: string; topics: string[] | null; topics_by_lag?: { topic: string; lag: number }[] };
  const list: { items: Row[] } = await (await page.request.get('/api/v1/clusters/large/groups?sort=lag&desc=true&limit=150')).json();
  const many = new Map(list.items.filter((g) => (g.topics?.length ?? 0) > 5 && g.topics_by_lag?.length === 5).map((g) => [`org-group-${g.name}`, g]));
  expect(many.size).toBeGreaterThan(0);
  await page.goto('/c/large/org?tab=groups&by=lag');
  await expect(page.locator('[data-testid^="org-group-"]').first()).toBeVisible();
  await page.waitForTimeout(800);
  const sizes = await page.locator('[data-testid^="org-group-"]').evaluateAll((els) => els.map((e) => ({ id: e.getAttribute('data-testid') ?? '', a: e.getBoundingClientRect().width * e.getBoundingClientRect().height })));
  const best = sizes.filter((s) => many.has(s.id)).sort((x, y) => y.a - x.a)[0];
  const group = many.get(best.id) as Row;
  await page.getByTestId(best.id).hover();
  await expect(bubble).toContainText(new RegExp(`\\+${(group.topics?.length ?? 0) - 5} autres?`));
  const lines = ((await bubble.textContent()) ?? '').split('\n');
  const lags = lines.slice(lines.indexOf('Topics lus :') + 1).flatMap((l) => {
    const m = /^.+ · ([\d\s  ]+) de retard$/.exec(l);
    return m ? [Number(m[1].replace(/\D/g, ''))] : [];
  });
  expect(lags).toHaveLength(5);
  expect([...lags].sort((a, b) => b - a)).toEqual(lags);
});

test('no block of consumers leaves its frame or vanishes, whatever the measure and the width', async ({ page }) => {
  test.setTimeout(90_000);
  const cases: [number, number, string][] = [
    [1500, 950, 'size'],
    [1500, 950, 'read'],
    [1500, 950, 'lag'],
    [1100, 800, 'lag'],
    [760, 800, 'lag'],
  ];
  for (const [width, height, by] of cases) {
    await page.setViewportSize({ width, height });
    await page.goto(`/c/large/org?tab=groups&by=${by}`);
    await expect(page.locator('[data-testid^="org-group-"]').first()).toBeVisible();
    // The blocks slide to their place.
    await page.waitForTimeout(800);
    const out = await page.getByTestId('org-blocks').evaluate((map) => {
      const frame = map.getBoundingClientRect();
      const inside = (r: DOMRect, o: DOMRect) => r.left >= o.left - 0.5 && r.right <= o.right + 0.5 && r.top >= o.top - 0.5 && r.bottom <= o.bottom + 0.5;
      const bad: string[] = [];
      for (const cell of map.children) {
        const box = cell.getBoundingClientRect();
        for (const e of [cell, ...cell.querySelectorAll('a')]) {
          const r = e.getBoundingClientRect();
          if (!inside(r, frame) || !inside(r, box)) bad.push(`${e.getAttribute('data-testid') ?? 'cell'} ${Math.round(r.left)}-${Math.round(r.right)} in ${Math.round(frame.left)}-${Math.round(frame.right)}`);
        }
        // The smallest keep enough room to be seen and clicked.
        if (box.width < 3 || box.height < 3 || box.width * box.height < 100) bad.push(`${cell.querySelector('a')?.getAttribute('data-testid')} ${Math.round(box.width)}×${Math.round(box.height)}`);
      }
      return bad;
    });
    expect(out, `${width}×${height} by ${by}`).toEqual([]);
  }
});

/** The topics of `banc`, the most produced first, as the blocks ask for them. The rate is known after two readings of the end offsets (15 s): not at the first ones of a server that has just started. */
const byProduced = async (page: Page): Promise<{ name: string; rate?: number }[]> =>
  (await (await page.request.get('/api/v1/clusters/banc/topics?sort=rate&desc=true&limit=150')).json()).items ?? [];

test('topics are a map by default, and a tile opens its topic', async ({ page }) => {
  test.setTimeout(60_000); // 30 s, and the wait for the rate of the topics
  await page.goto('/c/banc/org?tab=topics');
  await expect(page.getByTestId('org-blocks')).toBeVisible();
  await expect(page.getByTestId('org-topic-orders')).toBeVisible();
  await expect.poll(async () => (await byProduced(page))[0]?.rate ?? 0, { timeout: 40_000, intervals: [1000] }).toBeGreaterThan(0);
  await page.getByTestId('org-by-produced').click();
  // The blocks draw what is produced: the most produced topic is there, one that produces nothing is not.
  const topics = await byProduced(page);
  await expect(page.getByTestId(`org-topic-${topics[0].name}`)).toBeVisible();
  const orders = topics.find((x) => x.name === 'orders')?.rate ?? 0;
  await expect(page.getByTestId('org-topic-orders')).toHaveCount(orders > 0 ? 1 : 0);
  await page.getByTestId('org-by-size').click();
  await page.getByTestId('org-topic-orders').click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/orders/);
});

test('the map draws the biggest of a large cluster, and says how many are left out', async ({ page }) => {
  const asked: URL[] = [];
  page.on('request', (r) => {
    if (/\/clusters\/large\/topics\?/.test(r.url())) asked.push(new URL(r.url()));
  });
  await page.goto('/c/large/org?tab=topics');
  // 25 000 topics: under load the first drawing can take more than the 5 s of a check (the blocks were there just after, in the snapshot of the failure).
  await expect(page.getByTestId('org-blocks')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('org-blocks-note')).toContainText('150 plus gros sur 25');
  // v34 a15: the map draws the biggest tiles of each family and says the rest as « N autres » (a click filters the family): the 150 are no longer 150 blocks.
  await expect(page.locator('[data-testid^="org-topic-"]').first()).toBeVisible();
  await expect(page.getByTestId('topics-map-others').first()).toBeVisible();
  // The blocks' own readings: the band over them reads the biggest topic and two without reader, with a limit of their own.
  const last = asked.filter((u) => u.searchParams.get('limit') === '150').at(-1)!.searchParams;
  expect(last.get('limit')).toBe('150');
  expect(last.get('sort')).toBe('bytes');
  expect(last.get('desc')).toBe('true');
});

test('the size in bytes is known live only: at a date the area says partitions', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/org?tab=topics&at=${after(s)}`);
  await expect(page.getByTestId('org-blocks-note')).toContainText('surface en partitions');
  await expect(page.getByTestId('org-topic-clickstream')).toContainText('12 partitions');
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
  await page.getByTestId('sort-bytes').click();
  await expect(page).toHaveURL(/sort=bytes&dir=desc/);
  await screen(page, 'org-tab-groups');
  await expect(page.getByTestId('org-groups')).toBeVisible();
  await page.getByTestId('sort-read').click();
  await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toContainText('clickstream-agg');

  await page.getByTestId('org-as-blocks').click();
  await expect(page.getByTestId('org-blocks')).toBeVisible();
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
  await expect(page.getByTestId('org-range')).toHaveCount(1);
  await page.getByTestId('org-as-blocks').click();
  await expect(page.getByTestId('org-nothing')).toBeVisible();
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
  const heads = (await table.locator('th').allInnerTexts()).map((h) => h.trim());
  const col = (label: string) => {
    const i = heads.findIndex((h) => h.startsWith(label));
    expect(i, label).toBeGreaterThan(0);
    return i;
  };
  // After « Débit produit », in this order.
  expect([col('Dernière écriture'), col('Taille moy.'), col('Purgé')]).toEqual([col('Débit produit') + 1, col('Débit produit') + 2, col('Débit produit') + 3]);
  const cell = (name: string, label: string) => table.locator('tbody tr').filter({ has: page.getByText(name, { exact: true }) }).locator('td').nth(col(label));

  // A topic that is written: a recent date, a size, a purge.
  await page.getByTestId('org-filter').fill(written);
  await expect(cell(written, 'Dernière écriture')).toHaveText(/^il y a \d+ (s|min)/);
  await expect(cell(written, 'Taille moy.')).toHaveText(/^\d[\d\s ,.]* (B|KiB|MiB)$/);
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
  expect(heads.some((h) => h.startsWith('Débit produit'))).toBe(true);
  for (const label of ['Dernière écriture', 'Taille moy.', 'Purgé']) expect(heads.some((h) => h.startsWith(label)), label).toBe(false);
});
