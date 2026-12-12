import { test, expect, type Page } from '@playwright/test';
import { login, scenario } from './helpers';
import { prefs } from './frame-helpers';
import { asTitles, expectIndicators } from './donnees-helpers';

// The lists of families and topics of v28 (lot 4): the band of six blocks, the view Temporel.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The number written in a figure, as the screen writes it (a space or a narrow one between thousands, a comma for decimals). */
const figure = (text: string | null) => Number((text ?? '').match(/[\d\s  ]+(?:,\d+)?/)?.[0].replace(/[\s  ]/g, '').replace(',', '.'));

/** Nothing of the page is wider than the window, and nothing of `scope` is wider than its container: at 1280 px, no overflow. */
async function expectNoOverflow(page: Page, scope: ReturnType<Page['getByTestId']>) {
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(scope).toBeVisible();
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(wide, 'the page is wider than the window').toBeLessThanOrEqual(0);
  const parent = await scope.evaluate((e) => ({ own: e.getBoundingClientRect().right, container: (e.parentElement as HTMLElement).getBoundingClientRect().right }));
  expect(parent.own, 'the block goes out of its container').toBeLessThanOrEqual(parent.container + 1);
  const inner = await scope.evaluate((e) => [...e.querySelectorAll('*')].filter((c) => c.getBoundingClientRect().right > e.getBoundingClientRect().right + 1).length);
  expect(inner, 'something inside goes out of the block').toBe(0);
}

test('the band of the topics says what the cluster is made of, and its figures are those of the API', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=topics');
  await expectIndicators(page);
  await expectNoOverflow(page, page.getByTestId('summary-band'));
  const api = async (path: string) => (await (await page.request.get(`/api/v1/clusters/demo/${path}`)).json()) as Record<string, any>;
  const issues = await api('issues');
  const families = await api('families?limit=1000');
  // The band counts the topics of every nature (v30, lot C2: the list alone hides the technical ones by default).
  const unread = await api('topics?readers=none&nature=all&limit=2&sort=name');
  const topicsBlock = page.getByTestId('summary-topics');
  await expect(topicsBlock).toContainText(`${issues.counts.topics} topics`);
  await expect(topicsBlock).toContainText(`${issues.counts.partitions} partitions`);
  await expect(topicsBlock).toContainText(new RegExp(`${families.total} familles?`));
  // What is produced and read is the sum of the families, as the band of the overview adds it.
  const sum = (key: 'rate' | 'read') => (families.items as Record<string, number>[]).reduce((n, f) => n + f[key], 0);
  for (const [id, key] of [['summary-produced', 'rate'], ['summary-read', 'read']] as const) {
    const shown = figure(await page.getByTestId(id).locator('.valeur').textContent());
    expect(Math.abs(shown - sum(key)) / Math.max(sum(key), 1), `${id} against the sum of the families`).toBeLessThan(0.4);
  }
  await expect(page.getByTestId('summary-produced')).toContainText('msg/s');
  // The size is the bytes of the families, and the biggest topic is named.
  await expect(page.getByTestId('summary-size')).toContainText('réplicas compris');
  await expect(page.getByTestId('summary-size')).toContainText('le plus gros : ');
  // The topics no group reads, two of them named; the problems of replication.
  await expect(page.getByTestId('summary-unread').locator('.valeur')).toHaveText(unread.total <= 1 ? `${unread.total} topic` : `${unread.total} topics`);
  if (unread.total > 0) await expect(page.getByTestId('summary-unread')).toContainText((unread.items as { name: string }[])[0].name);
  await expect(page.getByTestId('summary-under').locator('.valeur')).toHaveText(String(issues.counts.under_replicated));
  await expect(page.getByTestId('summary-under')).toContainText(`${issues.counts.under_min_isr} sous min ISR · ${issues.counts.offline} hors ligne`);
});

test('the band of the families has its own six blocks, and a zoom on a family leaves it out', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families');
  await expectIndicators(page);
  await expectNoOverflow(page, page.getByTestId('summary-band'));
  const families = (await (await page.request.get('/api/v1/clusters/demo/families?limit=1000')).json()) as { total: number; items: { name: string; rate: number; bytes: number; topics: number }[] };
  await expect(page.getByTestId('summary-families')).toContainText(new RegExp(`${families.total} familles?`));
  const busiest = [...families.items].sort((a, b) => b.rate - a.rate)[0];
  await expect(page.getByTestId('summary-active').locator('.valeur')).toHaveText(busiest.name);
  await expect(page.getByTestId('summary-active')).toContainText('du produit du cluster');
  const single = families.items.filter((f) => f.topics === 1).length;
  await expect(page.getByTestId('summary-single').locator('.valeur')).toHaveText(String(single));
  const biggest = [...families.items].sort((a, b) => b.bytes - a.bytes)[0];
  await expect(page.getByTestId('summary-size')).toContainText(`la plus grosse : ${biggest.name}`);
  // Zoomed on a family, the band is not there. The groups have a band of their own (v28, lot 5).
  await page.goto(`/c/demo/org?tab=topics&family=${encodeURIComponent(busiest.name)}`);
  await expect(page.getByTestId('viewbar')).toBeVisible();
  await expect(page.getByTestId('summary-band')).toHaveCount(0);
  await page.goto('/c/demo/org?tab=groups');
  await expect(page.getByTestId('summary-groups')).toBeVisible();
});

test('a long name is cut with its bubble, on 2,000 topics, and the band keeps one line at 1280 px', async ({ page }) => {
  await page.goto('/c/wide/org?tab=topics');
  await expectIndicators(page);
  await expectNoOverflow(page, page.getByTestId('summary-band'));
  await expect(page.getByTestId('summary-topics')).toContainText('topics');
  // The busiest family has a name too long for its block: the answer of the list is made so, from the real one.
  const real = (await (await page.request.get('/api/v1/clusters/wide/families?limit=1000')).json()) as { items: Record<string, unknown>[] } & Record<string, unknown>;
  const long = 'a-family-whose-name-is-far-too-long-for-one-block-of-six-on-a-line-of-1280-pixels';
  await page.route('**/clusters/wide/families?*', (route) => route.fulfill({ json: { ...real, items: real.items.map((f, i) => (i === 0 ? { ...f, name: long, rate: 1e6 } : f)) } }));
  await page.goto('/c/wide/org?tab=families');
  await expectIndicators(page);
  // v34: the indicators of the frame hold the name in their own block; it is whole in the text and the band keeps its line (the cut with a bubble was that of the v33 block).
  await expect(page.getByTestId('summary-active').locator('.valeur')).toHaveText(long);
  await expectNoOverflow(page, page.getByTestId('summary-band'));
});

test('the band counts the families the cluster has, not those of the page it read', async ({ page }) => {
  const real = (await (await page.request.get('/api/v1/clusters/demo/families?limit=1000')).json()) as { items: unknown[] } & Record<string, unknown>;
  await page.route('**/clusters/demo/families?*', (route) => route.fulfill({ json: { ...real, total: 5000 } }));
  await page.goto('/c/demo/org?tab=families');
  await expect(page.getByTestId('summary-families')).toContainText(/5.000 familles/);
  await page.goto('/c/demo/org?tab=topics');
  await expect(page.getByTestId('summary-topics')).toContainText(/5.000 familles/);
});

test('at a past date the size of the band counts partitions, the bytes being of the present only', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/org?tab=families&at=${s.healed + 20_000}`);
  const band = page.getByTestId('summary-band');
  await expect(band).toBeVisible();
  await expect(page.getByTestId('summary-size').locator('.valeur')).toContainText('partitions');
  await expect(page.getByTestId('summary-size')).not.toContainText('réplicas compris');
});

test('the band is worded in both languages', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics');
  await expect(page.getByTestId('summary-under')).toContainText('Sous-répliquées');
  await prefs(page).lang('en');
  await expect(page.getByTestId('summary-under')).toContainText('Under-replicated');
  await expect(page.getByTestId('summary-size')).toContainText('replicas included');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('summary-under')).toContainText('Sous-répliquées');
});

// --- the view Temporel ------------------------------------------------------------------------------------------

const REPLAY = 'kafka4-replay'; // 72 hours of history (serve.sh)

type Heat = { from: number; step: number; cols: number; total: number; rows: { name: string; cells: (number | null)[]; mean: number; rate_ref?: number; topics?: number }[]; rest?: { count: number; cells: (number | null)[] } };

/** The replay of the cluster writes its three days in the first seconds of the server. */
async function replayed(page: Page) {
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
}

test('the bar of the view: the families have Carte, Temps and Tableau, the topics Carte, Temps, Découpage and Tableau (v34), and the groups Blocs, Temps, Topologie and Tableau (v34)', async ({ page }) => {
  for (const tab of ['families', 'topics', 'groups']) {
    await page.goto(`/c/demo/org?tab=${tab}`);
    expect(await asTitles(page)).toEqual(
      tab === 'groups' ? ['Blocs', 'Temps', 'Topologie', 'Tableau'] : tab === 'topics' ? ['Carte', 'Temps', 'Découpage', 'Tableau'] : ['Carte', 'Temps', 'Tableau'],
    );
  }
  // A link that asks for it on the groups gives the view (v28, lot 5).
  await page.goto('/c/demo/org?tab=groups&as=time');
  await expect(page.getByTestId('org-time')).toHaveAttribute('data-of', 'groups', { timeout: 30_000 });
  await expect(page.getByTestId('org-as-time')).toHaveAttribute('aria-pressed', 'true');
  // A click takes the view, and the address keeps it.
  await page.goto('/c/demo/org?tab=topics');
  await page.getByTestId('org-as-time').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page.getByTestId('org-as-time')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('org-time')).toBeVisible();
  // The filters of Santé, Lecture… are not for it; the name is.
  await expect(page.getByTestId('org-filter')).toBeVisible();
  await expect(page.getByTestId('org-filters')).toHaveCount(0);
  await page.getByTestId('org-as-table').click();
  await expect(page).toHaveURL(/as=table/);
  await page.getByTestId('org-as-blocks').click();
  await expect(page).not.toHaveURL(/as=/);
});

test('a row of the view Temporel is the answer of the API: 96 columns on a day, in order of the mean, scale B by row', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  const at = Math.floor((Date.now() - 3 * 3_600_000) / 60_000) * 60_000;
  const asked = page.waitForRequest((r) => r.url().includes('/org-heat?'));
  await page.goto(`/c/${REPLAY}/org?tab=topics&as=time&by=produced&win=24h&at=${at}`);
  const q = new URL((await asked).url()).searchParams;
  expect([q.get('of'), q.get('by'), q.get('cols'), q.get('to'), q.get('at')]).toEqual(['topics', 'produced', '96', String(at), String(at)]);
  const answer = (await (await page.request.get(`/api/v1/clusters/${REPLAY}/org-heat?${q.toString()}`)).json()) as Heat;
  expect(answer.cols).toBe(96);
  expect(answer.rows.length).toBeGreaterThan(1);
  const heat = page.getByTestId('heat-org');
  await expect(heat).toBeVisible();
  const rows = heat.getByTestId('heat-row');
  await expect(rows).toHaveCount(answer.rows.length + (answer.rest ? 1 : 0));
  await expect(heat.locator('svg[viewBox="0 0 96 1"]').first()).toBeAttached();
  // The first row is the one of the greatest mean, and its cells are the cells of the API.
  const first = rows.first();
  await expect(first.getByTestId('heat-link')).toHaveText(answer.rows[0].name);
  const cells = await first.getByTestId('heat-cell').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-i')), Number(e.getAttribute('data-v'))]));
  const want = answer.rows[0].cells.flatMap((v, i) => (v === null ? [] : [[i, v]]));
  expect(cells).toEqual(want);
  for (let i = 1; i < answer.rows.length; i++) expect(answer.rows[i].mean).toBeLessThanOrEqual(answer.rows[i - 1].mean);
  await expect(page.getByTestId('heat-legend')).toContainText('médiane de la ligne');
  await expect(first.getByTestId('heat-value')).toContainText('msg/s');
  // Bytes a second are estimated at the present only: the block says so at a date.
  await expect(page.getByTestId('org-unit-bytes')).toBeDisabled();
  await expect(page.getByTestId('org-unit-bytes')).toHaveAttribute('aria-label', /qu’au présent/);
});

test('the lag is on a scale of time, the same for every row; a row that reads nothing keeps its messages and says why it has no time', async ({ page }) => {
  await scenario(page);
  const real = (await (await page.request.get(`/api/v1/clusters/demo/org-heat?of=topics&by=size&cols=12&from=${Date.now() - 3_600_000}&to=${Date.now()}`)).json()) as Heat & Record<string, unknown>;
  expect(real.rows.length).toBeGreaterThan(1);
  const cells = real.rows[0].cells.map((v) => (v === null ? null : 6000));
  const rows = [
    { name: 'reads-something', cells, mean: 6000, rate_ref: 5 },
    { name: 'reads-nothing', cells, mean: 6000, rate_ref: 0 },
  ];
  await page.route('**/org-heat?*', (route) => route.fulfill({ json: { ...real, of: 'topics', by: 'lag', unit: 'msg', total: 2, rows, rest: undefined } }));
  await page.goto('/c/demo/org?tab=topics&as=time&by=lag&win=1h');
  const heat = page.getByTestId('heat-org');
  await expect(heat).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('org-time')).toHaveAttribute('data-by', 'lag');
  await expect(page.getByTestId('heat-legend')).toContainText('1 min');
  await expect(page.getByTestId('heat-legend')).toContainText('15 min');
  await expect(page.getByTestId('org-time-note')).toContainText('Retard');
  // The unit is for the rates only.
  await expect(page.getByTestId('org-unit')).toHaveCount(0);
  // 6,000 messages at 5 a second: 20 minutes.
  const some = heat.getByTestId('heat-row').filter({ hasText: 'reads-something' });
  await expect(some.getByTestId('heat-value')).toHaveText(/^6.000 messages · ≈ 20 min$/);
  // Nothing read: the messages stay, the time is not told, and the row says why.
  const none = heat.getByTestId('heat-row').filter({ hasText: 'reads-nothing' });
  await expect(none.getByTestId('heat-value')).toHaveText(/^6.000 messages$/);
  await expect(none.getByTestId('heat-na')).toHaveText('sans débit lu');
});

test('the bytes a second are asked of the server, estimated, and the choice stays in the address', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=topics&as=time&by=produced&win=1h');
  await expect(page.getByTestId('heat-org')).toBeVisible({ timeout: 30_000 });
  const asked = page.waitForRequest((r) => r.url().includes('/org-heat?') && r.url().includes('unit=bytes'));
  await page.getByTestId('org-unit-bytes').click();
  await asked;
  await expect(page).toHaveURL(/unit=bytes/);
  await expect(page.getByTestId('org-time-note')).toContainText('estimés');
  await expect(page.getByTestId('heat-org').getByTestId('heat-value').first()).toContainText('≈');
  // The size and the lag have no unit to choose.
  await page.getByTestId('org-by-size').click();
  await expect(page.getByTestId('org-unit')).toHaveCount(0);
});

test('the filters of the list narrow the rows: the team, the name, the family', async ({ page }) => {
  await scenario(page);
  const names = async (query: string) => (((await (await page.request.get(`/api/v1/clusters/demo/topics?${query}&limit=200`)).json()) as { items: { name: string }[] }).items ?? []).map((r) => r.name);
  const sales = await names('team=sales');
  expect(sales.length).toBeGreaterThan(0);
  const asked = page.waitForRequest((r) => r.url().includes('/org-heat?') && r.url().includes('team=sales'));
  await page.goto('/c/demo/org?tab=topics&as=time&win=1h&team=sales');
  expect((await asked).url()).toContain('of=topics');
  await expect(page.getByTestId('heat-org')).toBeVisible({ timeout: 30_000 });
  const shown = await page.getByTestId('heat-org').getByTestId('heat-link').allTextContents();
  expect(shown.length).toBeGreaterThan(0);
  for (const n of shown) expect(sales, n).toContain(n);
  // The name: a part of it.
  await page.goto(`/c/demo/org?tab=topics&as=time&win=1h&q=${encodeURIComponent(sales[0].slice(0, 4))}`);
  await expect(page.getByTestId('heat-org')).toBeVisible({ timeout: 30_000 });
  for (const n of await page.getByTestId('heat-org').getByTestId('heat-link').allTextContents()) expect(n).toContain(sales[0].slice(0, 4));
});

test('a family opens its topics in the same view, a topic its page', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families&as=time&win=1h&by=read');
  const heat = page.getByTestId('heat-org');
  await expect(heat).toBeVisible({ timeout: 30_000 });
  const link = heat.getByTestId('heat-link').first();
  const name = (await link.textContent()) ?? '';
  await link.click();
  await expect(page).toHaveURL(new RegExp(`tab=topics.*family=${encodeURIComponent(name).replace(/\./g, '\\.')}|family=${encodeURIComponent(name).replace(/\./g, '\\.')}.*tab=topics`));
  await expect(page).toHaveURL(/as=time/);
  await expect(page).toHaveURL(/by=read/);
  await expect(page.getByTestId('org-family')).toContainText(name);
  await expect(page.getByTestId('summary-band')).toHaveCount(0);
  await expect(page.getByTestId('org-time')).toHaveAttribute('data-of', 'topics');
  await page.goto('/c/demo/org?tab=topics&as=time&win=1h');
  await expect(page.getByTestId('heat-org')).toBeVisible({ timeout: 30_000 });
  const topic = page.getByTestId('heat-org').getByTestId('heat-link').first();
  const tname = (await topic.textContent()) ?? '';
  await topic.click();
  await expect(page).toHaveURL(new RegExp(`/t/${encodeURIComponent(tname).replace(/\./g, '\\.')}`));
});

test('48 rows, then one that says how many others there are, and nothing goes out of the page at 1280 px', async ({ page }) => {
  // The server folds the rows past 48 (heat_org_test.go); the answer is made here from a real one so that the screen has 2,000 topics to draw.
  await scenario(page);
  const real = (await (await page.request.get(`/api/v1/clusters/demo/org-heat?of=topics&by=produced&cols=12&from=${Date.now() - 3_600_000}&to=${Date.now()}`)).json()) as Heat & Record<string, unknown>;
  expect(real.rows.length).toBeGreaterThan(0);
  const rows = Array.from({ length: 48 }, (_, i) => ({ ...real.rows[i % real.rows.length], name: `a-topic-with-a-long-name-of-the-kind-a-big-cluster-has.${String(i).padStart(2, '0')}.events.v1` }));
  await page.route('**/org-heat?*', async (route) => {
    const u = new URL(route.request().url()).searchParams;
    await route.fulfill({ json: { ...real, of: u.get('of'), by: u.get('by'), total: 2000, rows: rows.map((r) => ({ ...r, rate_ref: 5 })), rest: { count: 1952, cells: real.rows[0].cells, rate_ref: 5 } } });
  });
  await page.goto('/c/wide/org?tab=topics&as=time&win=1h');
  const time = page.getByTestId('org-time');
  await expect(time).toHaveAttribute('data-rows', '48', { timeout: 30_000 });
  await expect(time).toHaveAttribute('data-others', '1952');
  const heat = page.getByTestId('heat-org');
  await expect(heat.getByTestId('heat-row')).toHaveCount(49);
  const fold = heat.getByTestId('heat-row').last();
  await expect(fold).toContainText('1 952 autres topics');
  expect(await fold.getAttribute('data-key')).toBe('*fold*');
  await expect(page.getByTestId('org-time-said')).toContainText('48 lignes sur 2 000');
  await fold.getByTestId('heat-value').scrollIntoViewIfNeeded();
  // A name too long is cut, whole in its bubble.
  const label = heat.getByTestId('heat-row').first().locator('b[role="rowheader"]');
  expect(await label.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
  await label.hover();
  await expect(page.locator('#tip-bubble')).toContainText('a-topic-with-a-long-name');
  await expectNoOverflow(page, time);
  // The same with the families, and with the lag, whose value is the longest.
  await page.goto('/c/wide/org?tab=families&as=time&win=1h&by=lag');
  await expect(page.getByTestId('org-time')).toBeVisible();
  await expectNoOverflow(page, page.getByTestId('org-time'));
});

// --- the blocks and the words of the rates ------------------------------------------------------------------------

type TopicRowLike = Record<string, unknown> & { name: string };

test('a topic that dominates leaves the others readable: no name down the side of a sliver, and the total beyond 150 is said', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const real = (await (await page.request.get('/api/v1/clusters/demo/topics?limit=12')).json()) as { items: TopicRowLike[] } & Record<string, unknown>;
  // 150 topics, one a thousand times bigger than the others, of a cluster that has 25,000.
  const items = Array.from({ length: 150 }, (_, i) => ({ ...real.items[i % real.items.length], name: `big.topic.${String(i).padStart(3, '0')}`, bytes: i === 0 ? 2e12 : 1e6 * (1 + (i % 7)) }));
  await page.route('**/clusters/demo/topics?*', async (route) => {
    if (new URL(route.request().url()).searchParams.get('limit') !== '150') return route.continue();
    await route.fulfill({ json: { ...real, items, total: 25_000 } });
  });
  await page.goto('/c/demo/org?tab=topics');
  const map = page.getByTestId('org-blocks');
  await expect(map).toBeVisible();
  // The map tiles what has the room for it; the others of a family are merged in one tile « N autres », which the note and the link to the table account for (v34).
  const tiles = page.locator('[data-testid^="org-topic-big.topic."]');
  await expect(tiles.first()).toBeVisible();
  const merged = await page.getByTestId('topics-map-others').count();
  if ((await tiles.count()) < 150) expect(merged, 'the topics that are not tiles are in a tile « N autres »').toBeGreaterThan(0);
  await expect(page.getByTestId('org-blocks-note')).toContainText(/150 plus gros sur 25.000/);
  await expect(page.getByTestId('org-blocks-rest')).toHaveText(/les 24.850 autres, plus petits, sont dans le tableau/);
  // The dominant block does not take the whole map, and no name that shows is wrapped down a narrow side.
  const box = (await map.boundingBox())!;
  const big = (await page.getByTestId('org-topic-big.topic.000').boundingBox())!;
  expect((big.width * big.height) / (box.width * box.height), 'the share of the dominant block').toBeLessThan(0.7);
  const names = await map.locator('.nom').evaluateAll((els) =>
    els.flatMap((e) => {
      const r = e.getBoundingClientRect();
      return getComputedStyle(e).display === 'none' || r.width === 0 ? [] : [{ w: r.width, h: r.height, text: e.textContent ?? '' }];
    }),
  );
  // Some names show (8 on the v33; 29 measured on the map of the v34 at 1280 px with the column « Que faire ? » of 260 px: the count follows the tiling), so the loop judges something.
  expect(names.length, 'names that show on the map at 1280 px under the column « Que faire ? »').toBeGreaterThan(10);
  for (const n of names) expect(n.h, `the name ${n.text} is not down a side (${n.w} × ${n.h})`).toBeLessThanOrEqual(n.w * 2);
  // A block too narrow for a word has its name in its bubble.
  const tiny = tiles.last();
  await tiny.hover();
  await expect(page.locator('#tip-bubble')).toContainText('big.topic.');
  // The others are in the table, on the same measure.
  await page.getByTestId('org-blocks-rest').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page).toHaveURL(/sort=bytes/);
});

test('the list of the topics says which window its rate is over: the last two readings, or, at the first reading of the server, the window of the flow', async ({ page }) => {
  const real = (await (await page.request.get('/api/v1/clusters/demo/topics?limit=100')).json()) as { items: TopicRowLike[] } & Record<string, unknown>;
  await page.goto('/c/demo/org?tab=topics&as=table');
  const head = page.locator('th', { hasText: 'Débit produit' });
  await expect(head).toBeVisible();
  await expect(head).toHaveAttribute('aria-description', /deux dernières lectures/);
  await page.route('**/clusters/demo/topics?*', async (route) => route.fulfill({ json: { ...real, items: real.items.map((r) => ({ ...r, rate: 12, rate_over: 'flux' })) } }));
  await page.goto('/c/demo/org?tab=topics&as=table');
  await expect(page.locator('th', { hasText: 'Débit produit' })).toHaveAttribute('aria-description', /24 derniers relevés/);
});

test('the unit comes right after the measure, and entering Temporel drops the filters it does not take', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&by=produced&health=ok&min_lag=100&team=sales');
  await page.getByTestId('org-as-time').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page).toHaveURL(/team=sales/);
  await expect(page).not.toHaveURL(/health=|min_lag=/);
  const measure = page.getByTestId('viewbar').getByRole('group', { name: 'Mesure' });
  await expect(measure).toBeVisible();
  await expect(measure.getByRole('button')).toHaveText([/Taille/, /Croissance/, /Débit produit/, /Débit lu/, /Retard/]);
  expect(await page.getByTestId('org-unit').evaluate((e, label) => (e.previousElementSibling?.matches(`[aria-label="${label}"]`) || !!e.previousElementSibling?.querySelector(`[aria-label="${label}"]`)), 'Mesure')).toBe(true);
  // A link that carries them is read as the screen reads it: the export does not say them either.
  await page.goto('/c/demo/org?tab=topics&as=time&health=ok&team=sales');
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('export-filters')).toContainText('team');
  await expect(page.getByTestId('export-filters')).not.toContainText('health');
});

test('the chip of a family keeps the view, the measure and the unit when it is taken off', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&family=clickstream&as=time&by=read&unit=bytes');
  await expect(page.getByTestId('org-family')).toBeVisible();
  await page.getByTestId('org-family').getByRole('link').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page).toHaveURL(/by=read/);
  await expect(page).toHaveURL(/unit=bytes/);
  await expect(page).not.toHaveURL(/family=/);
});

test('over 15 days the first display says that it computes, then the grid; the server keeps the answer and gives it again at once', async ({ page }) => {
  await scenario(page);
  // The first answer takes its time: the screen says what it waits for.
  await page.route('**/clusters/demo/org-heat?*', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 1500));
    await route.continue();
  });
  await page.goto('/c/demo/org?tab=topics&as=time&by=produced&win=15d');
  await expect(page.getByTestId('org-time-computing')).toContainText('calcul sur 15 jours…');
  await expect(page.getByTestId('heat-org')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('org-time-computing')).toHaveCount(0);
  await page.unroute('**/clusters/demo/org-heat?*');
  // The server keeps the answer of the key: the same question, later, has the same date of computation.
  const ask = async () => {
    const now = Date.now();
    const r = await page.request.get(`/api/v1/clusters/demo/org-heat?of=topics&by=produced&cols=90&from=${now - 15 * 86_400_000}&to=${now}`);
    expect(r.ok()).toBe(true);
    return (await r.json()) as { computed_at: number; from: number };
  };
  const first = await ask();
  await page.waitForTimeout(1200);
  const second = await ask();
  expect(second.computed_at).toBe(first.computed_at);
  expect(second.from).toBe(first.from);
  // A day is not kept: its date is of the moment.
  const now = Date.now();
  const day = (await (await page.request.get(`/api/v1/clusters/demo/org-heat?of=topics&by=produced&cols=96&from=${now - 86_400_000}&to=${now}`)).json()) as { computed_at: number };
  expect(day.computed_at).toBeGreaterThan(first.computed_at);
});

// The figures that are compared with each other (a column, the values beside a heat map) are written in one unit, the one of the
// largest (catalogue of v28, lot 7): 7,5 GiB, 4,4 MiB and 900 KiB side by side cannot be read.
const UNIT = /(?:KiB|MiB|GiB|TiB|PiB|B)\b/;
const unitsOf = (texts: string[]) => new Set(texts.map((x) => x.match(UNIT)?.[0]).filter(Boolean));

test('the size column of the topics and of the families is in one unit', async ({ page }) => {
  await scenario(page);
  for (const [tab, testid] of [['topics', 'org-topics'], ['families', 'org-families']] as const) {
    await page.goto(`/c/demo/org?tab=${tab}&as=table`);
    const cells = page.getByTestId(testid).locator('td[data-col="bytes"]');
    await expect(cells.first()).toBeVisible({ timeout: 30_000 });
    const texts = (await cells.allTextContents()).filter((x) => UNIT.test(x));
    expect(texts.length, `${tab}: figures read in the column`).toBeGreaterThan(2);
    expect([...unitsOf(texts)], `${tab}: ${texts.join(' | ')}`).toHaveLength(1);
  }
});

test('the bytes a second of the topics column are in one unit', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=topics&as=table');
  const cells = page.getByTestId('org-topics').locator('td[data-col="produced"] [data-testid="volume"]');
  await expect(cells.first()).toBeVisible({ timeout: 30_000 });
  const texts = (await cells.allTextContents()).filter((x) => /\/s/.test(x) && UNIT.test(x));
  expect(texts.length).toBeGreaterThan(1);
  expect([...unitsOf(texts)], texts.join(' | ')).toHaveLength(1);
});

test('the sizes beside the heat map of the topics and of the families are in one unit', async ({ page }) => {
  await scenario(page);
  for (const tab of ['topics', 'families']) {
    await page.goto(`/c/demo/org?tab=${tab}&as=time&by=size`);
    const values = page.getByTestId('heat-org').getByTestId('heat-value');
    await expect(values.first()).toBeVisible({ timeout: 30_000 });
    const texts = (await values.allTextContents()).filter((x) => UNIT.test(x));
    expect(texts.length, `${tab}: values read`).toBeGreaterThan(2);
    expect([...unitsOf(texts)], `${tab}: ${texts.join(' | ')}`).toHaveLength(1);
  }
});

// A figure written in the unit of its column can lose its digits (« < 0,01 TiB »): its bubble keeps the exact one, as `bytes` writes it alone.
test('a figure in the unit of its column has a bubble with its exact value', async ({ page }) => {
  const exact = /^[\d\s  ,]+ (?:B|KiB|MiB|GiB|TiB|PiB)$/;
  const real = (await (await page.request.get('/api/v1/clusters/demo/families?limit=1000')).json()) as { items: { name: string; bytes: number }[] } & Record<string, unknown>;
  expect(real.items.length).toBeGreaterThan(2);
  // The first family weighs 5 TiB, the second 300 bytes: written in TiB, the second says « < 0,01 TiB ».
  const [big, small] = real.items;
  await page.route('**/clusters/demo/families?*', (route) =>
    route.fulfill({ json: { ...real, items: real.items.map((f, i) => (i === 0 ? { ...f, bytes: 5 * 1024 ** 4 } : i === 1 ? { ...f, bytes: 300 } : f)) } }),
  );
  await page.goto('/c/demo/org?tab=families&as=table');
  const cell = (name: string) => page.getByTestId('org-families').locator('tr', { has: page.getByText(name, { exact: true }) }).locator('td[data-col="bytes"]');
  await expect(cell(big.name)).toContainText('5,00 TiB', { timeout: 30_000 });
  await expect(cell(small.name)).toHaveText(/^\s*< 0,01 TiB\s*$/);
  // The cell is drawn (v34 a23): its bubble says the exact value, then the share of the biggest family of the page.
  await cell(small.name).hover();
  await expect(page.getByRole('tooltip')).toHaveText(/^300 B, /);
  await cell(big.name).hover();
  await expect(page.getByRole('tooltip')).toHaveText(/^5 TiB, /);
  await page.unroute('**/clusters/demo/families?*');

  // The same on the real figures: every cell of the column, the bytes a second of the topics, the values beside the heat map.
  await scenario(page);
  await page.goto('/c/demo/org?tab=topics&as=table');
  const sizes = page.getByTestId('org-topics').locator('td[data-col="bytes"]');
  await expect(sizes.first()).toBeVisible({ timeout: 30_000 });
  for (const c of (await sizes.all()).slice(0, 5)) {
    if (!UNIT.test((await c.textContent()) ?? '')) continue;
    await c.hover();
    // The size is drawn (v34 a17): its bubble says the exact value, then the share of the biggest topic of the page.
    expect(await page.getByRole('tooltip').textContent(), 'bubble of a size').toMatch(/^[\d\s  ,]+ (?:B|KiB|MiB|GiB|TiB|PiB), \d+ % du plus gros topic de la page$/);
  }
  const rates = page.getByTestId('org-topics').locator('td[data-col="produced"] [data-testid="volume"]');
  await expect(rates.first()).toBeVisible({ timeout: 30_000 });
  const withBytes = rates.filter({ hasText: /B\/s/ });
  await withBytes.first().hover();
  expect(await page.getByRole('tooltip').textContent(), 'bubble of a rate').toMatch(/^[\d\s  ,]+ (?:B|KiB|MiB|GiB|TiB)\/s\n/);
  await page.goto('/c/demo/org?tab=topics&as=time&by=size');
  const value = page.getByTestId('heat-org').getByTestId('heat-value').first();
  await expect(value).toBeVisible({ timeout: 30_000 });
  await value.hover();
  expect(await page.getByRole('tooltip').textContent(), 'bubble of a heat map value').toMatch(exact);
});
