import { test, expect, type Page } from '@playwright/test';
import { login, scenario } from './helpers';
import { prefs, showColumns } from './frame-helpers';
import { asTitles } from './donnees-helpers';

// The lists of families and topics: the band of the verdict and its figures, the view in time.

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
  const band = page.getByTestId('summary-band');
  await expectNoOverflow(page, band);
  const got = (await (await page.request.get('/api/v1/clusters/demo/topics?rows=short&limit=1')).json()) as { summary: Record<string, any> };
  const sum = got.summary;
  for (const [id, want] of [['summary-produced', sum.rate], ['summary-read', sum.read]] as const) {
    const shown = figure(await page.getByTestId(id).locator('b').first().textContent());
    expect(Math.abs(shown - want) / Math.max(want, 1), `${id} against the summary of the list`).toBeLessThan(0.4);
  }
  await expect(page.getByTestId('summary-produced')).toContainText('msg/s');
  await expect(page.getByTestId('summary-size')).toContainText('réplicas compris');
  if (sum.states.no_reader) await expect(page.getByTestId('summary-unread')).toContainText(`${sum.states.no_reader}`);
  await expect(page.getByTestId('summary-partitions')).toContainText(sum.faulty_partitions ? `${sum.faulty_partitions} à réparer` : 'toutes répliquées');
});

test('the band of the families has its verdict and its figures, and stays when the topics of one family are shown', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families');
  const band = page.getByTestId('summary-band');
  await expectNoOverflow(page, band);
  const families = (await (await page.request.get('/api/v1/clusters/demo/families?limit=1000')).json()) as { total: number; items: { name: string; rate: number; bytes: number; topics: number }[] };
  const biggest = [...families.items].sort((a, b) => b.bytes - a.bytes)[0];
  await expect(band).toContainText(`${biggest.name} :`);
  await expect(band).toContainText(`sur ${families.total} familles`);
  await page.goto(`/c/demo/org?tab=topics&family=${encodeURIComponent(biggest.name)}`);
  await expect(page.locator('[data-testid="critere"][data-param="family"]')).toContainText(biggest.name);
  await expect(band).toBeVisible();
  await page.goto('/c/demo/org?tab=groups');
  await expect(page.getByTestId('groups-top-lag')).toBeVisible();
});

test('a long name of family stays in the band, on 2,000 topics at 1280 px', async ({ page }) => {
  await page.goto('/c/wide/org?tab=topics');
  await expectNoOverflow(page, page.getByTestId('summary-band'));
  const real = (await (await page.request.get('/api/v1/clusters/wide/families?limit=1000')).json()) as { items: Record<string, unknown>[] } & Record<string, unknown>;
  const long = 'a-family-whose-name-is-far-too-long-for-one-block-of-six-on-a-line-of-1280-pixels';
  await page.route('**/clusters/wide/families?*', (route) => route.fulfill({ json: { ...real, items: real.items.map((f, i) => (i === 0 ? { ...f, name: long, bytes: 1e15 } : f)) } }));
  await page.goto('/c/wide/org?tab=families');
  await expect(page.getByTestId('summary-band')).toContainText(long);
  await expectNoOverflow(page, page.getByTestId('summary-band'));
});

test('at a past date the size of the band is not known, and the verdict counts partitions', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/org?tab=families&at=${s.healed + 20_000}`);
  await expect(page.getByTestId('summary-size')).toHaveAttribute('data-indisponible', 'true');
  await expect(page.getByTestId('summary-band')).toContainText('des partitions');
});

test('the band is worded in both languages', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics');
  await expect(page.getByTestId('summary-size')).toContainText('réplicas compris');
  await prefs(page).lang('en');
  await expect(page.getByTestId('summary-size')).toContainText('replicas included');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('summary-size')).toContainText('réplicas compris');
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

test('the bar of the view: the families and the topics have Dessin, Temps and Tableau, the groups Dessin and Tableau', async ({ page }) => {
  for (const tab of ['families', 'topics', 'groups']) {
    await page.goto(`/c/demo/org?tab=${tab}`);
    expect(await asTitles(page)).toEqual(tab === 'groups' ? ['Dessin', 'Tableau'] : ['Dessin', 'Temps', 'Tableau']);
  }
  // A link that asked for the former view in time of the groups gives their drawing.
  await page.goto('/c/demo/org?tab=groups&as=time');
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('org-as-blocks')).toHaveAttribute('aria-pressed', 'true');
  // A click takes the view, and the address keeps it.
  await page.goto('/c/demo/org?tab=topics');
  await page.getByTestId('org-as-time').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page.getByTestId('org-as-time')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('org-time')).toBeVisible();
  await expect(page.getByTestId('org-filter')).toBeVisible();
  await page.getByTestId('org-as-table').click();
  await expect(page).toHaveURL(/as=table/);
  await page.getByTestId('org-as-blocks').click();
  await expect(page).not.toHaveURL(/as=/);
});

/** The lines of the view in time: one for each topic, one for each family when they are many. */
const lines = (page: Page) => page.getByTestId('org-time').locator('[role="button"][data-testid^="org-time-"]');
const namesOf = async (page: Page) => (await lines(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.slice('org-time-'.length))));

test('a line of the view in time is a topic of the list, over 96 columns on a day, the most produced first', async ({ page }) => {
  test.setTimeout(300_000);
  await replayed(page);
  const at = Math.floor((Date.now() - 3 * 3_600_000) / 60_000) * 60_000;
  const asked = page.waitForRequest((r) => r.url().includes('/org-heat?') && r.url().includes('by=produced'));
  await page.goto(`/c/${REPLAY}/org?tab=topics&as=time&by=produced&win=24h&at=${at}`);
  const q = new URL((await asked).url()).searchParams;
  expect([q.get('of'), q.get('cols'), q.get('to'), q.get('at'), String(Number(q.get('to')) - Number(q.get('from')))]).toEqual(['topics', '96', String(at), String(at), String(86_400_000)]);
  const list = (await (await page.request.get(`/api/v1/clusters/${REPLAY}/topics?rows=short&limit=10000&at=${at}`)).json()) as { items: { name: string; rate?: number }[] };
  await expect(lines(page)).toHaveCount(list.items.length);
  const rates = new Map(list.items.map((r) => [r.name, r.rate ?? -1]));
  const shown = (await namesOf(page)).map((n) => rates.get(n)!);
  expect(shown).toEqual([...shown].sort((a, b) => b - a));
  const first = lines(page).first();
  await expect(first).toContainText('msg/s');
  await expect(first.locator('path').first()).toBeAttached();
});

test('the view in time follows the period of the foot, from 1 h to 15 days', async ({ page }) => {
  await scenario(page);
  for (const [win, cols, span, said] of [['1h', '12', 3_600_000, '1 h'], ['7d', '84', 7 * 86_400_000, '7 j']] as const) {
    const asked = page.waitForRequest((r) => r.url().includes('/org-heat?') && r.url().includes('by=lag'));
    await page.goto(`/c/demo/org?tab=topics&as=time&by=lag&win=${win}`);
    const q = new URL((await asked).url()).searchParams;
    expect([q.get('cols'), Number(q.get('to')) - Number(q.get('from'))]).toEqual([cols, span]);
    await expect(page.getByTestId('org-time')).toContainText(`Non lus, sur ${said}`);
  }
});

test('the lag says its scale and its unread messages; a line whose curve is not measured draws none', async ({ page }) => {
  await scenario(page);
  const real = (await (await page.request.get(`/api/v1/clusters/demo/org-heat?of=topics&by=size&cols=12&from=${Date.now() - 3_600_000}&to=${Date.now()}`)).json()) as Heat & Record<string, unknown>;
  expect(real.rows.length).toBeGreaterThan(1);
  const [measured, other] = [real.rows[0].name, real.rows[1].name];
  const cells = real.rows[0].cells.map(() => 6000);
  const rows = [{ name: measured, cells, behind: cells.map(() => 1200), mean: 6000, now: 6000, behind_now: 1200 }];
  await page.route('**/org-heat?*', (route) => route.fulfill({ json: { ...real, of: 'topics', by: 'lag', unit: 'msg', total: 1, rows, rest: undefined } }));
  await page.goto('/c/demo/org?tab=topics&as=time&by=lag&win=1h');
  await expect(page.getByTestId(`org-time-${measured}`)).toContainText('non lus', { timeout: 30_000 });
  await expect(page.getByTestId(`org-time-${measured}`).locator('path').first()).toBeAttached();
  await expect(page.getByTestId(`org-time-${other}`)).not.toContainText('non lus');
  await expect(page.getByTestId('org')).toContainText('2 h de retard et plus');
});

test('the filters of the list narrow the lines: the team, the name', async ({ page }) => {
  await scenario(page);
  const listed = async (query: string) => (((await (await page.request.get(`/api/v1/clusters/demo/topics?${query}&limit=200`)).json()) as { items: { name: string }[] }).items ?? []).map((r) => r.name);
  const sales = await listed('team=sales');
  expect(sales.length).toBeGreaterThan(0);
  const asked = page.waitForRequest((r) => r.url().includes('/org-heat?') && r.url().includes('team=sales'));
  await page.goto('/c/demo/org?tab=topics&as=time&win=1h&team=sales');
  expect((await asked).url()).toContain('of=topics');
  await expect(lines(page).first()).toBeVisible({ timeout: 30_000 });
  for (const n of await namesOf(page)) expect(sales, n).toContain(n);
  // The name: a part of it.
  await page.goto(`/c/demo/org?tab=topics&as=time&win=1h&q=${encodeURIComponent(sales[0].slice(0, 4))}`);
  await expect(lines(page).first()).toBeVisible({ timeout: 30_000 });
  for (const n of await namesOf(page)) expect(n).toContain(sales[0].slice(0, 4));
});

test('a family leads to its topics in the same view, a topic to its sheet', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families&as=time&win=1h&by=read');
  await expect(lines(page).first()).toBeVisible({ timeout: 30_000 });
  const name = (await namesOf(page))[0];
  await lines(page).first().click();
  await page.getByTestId('family-detail-topics').click();
  await expect(page).toHaveURL(/tab=topics/);
  await expect(page).toHaveURL(/as=time/);
  await expect(page).toHaveURL(/by=(read|lag)/);
  await expect(page.locator('[data-testid="critere"][data-param="family"]')).toContainText(name);
  await page.goto('/c/demo/org?tab=topics&as=time&win=1h');
  await expect(lines(page).first()).toBeVisible({ timeout: 30_000 });
  const topic = (await namesOf(page))[1];
  await page.getByTestId(`org-time-${topic}`).click();
  await expect(page.getByTestId(`org-time-${topic}`)).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('topic-detail-sheet').click();
  await expect(page).toHaveURL(new RegExp(`/t/${encodeURIComponent(topic).replace(/\./g, '\\.')}`));
});

test('beyond 60 topics a line is a family, and nothing goes out of the page at 1280 px', async ({ page }) => {
  await page.goto('/c/wide/org?tab=topics&as=time&win=1h');
  const list = (await (await page.request.get('/api/v1/clusters/wide/topics?rows=short&limit=10000')).json()) as { items: { name: string; family?: string }[] };
  await expect(lines(page)).toHaveCount(new Set(list.items.map((r) => r.family ?? r.name)).size, { timeout: 30_000 });
  await expectNoOverflow(page, page.getByTestId('org-time'));
  // The same with the families, and with the lag, whose value is the longest.
  await page.goto('/c/wide/org?tab=families&as=time&win=1h&by=lag');
  await expect(lines(page).first()).toBeVisible({ timeout: 30_000 });
  await expectNoOverflow(page, page.getByTestId('org-time'));
});

// --- the blocks and the words of the rates ------------------------------------------------------------------------

type TopicRowLike = Record<string, unknown> & { name: string };

test('beyond what one answer serves, the map names each topic it has and leads to the table for the others', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const real = (await (await page.request.get('/api/v1/clusters/demo/topics?rows=short&limit=12')).json()) as { items: TopicRowLike[] } & Record<string, unknown>;
  // 150 topics, one a thousand times bigger than the others, of a cluster that has 25,000.
  const items = Array.from({ length: 150 }, (_, i) => ({ ...real.items[i % real.items.length], name: `big.topic.${String(i).padStart(3, '0')}`, bytes: i === 0 ? 2e12 : 1e6 * (1 + (i % 7)) }));
  await page.route('**/clusters/demo/topics?*rows=short*', (route) => route.fulfill({ json: { ...real, items, total: 25_000 } }));
  await page.goto('/c/demo/org?tab=topics');
  await expect(page.locator('[data-testid^="org-topic-big.topic."]')).toHaveCount(150);
  await expect(page.getByTestId('org-blocks-note')).toContainText(/150 plus gros sur 25.000/);
  await expect(page.getByTestId('org-blocks-rest')).toHaveText(/les 24.850 autres, plus petits, sont dans le tableau/);
  await page.getByTestId('org-blocks-rest').click();
  await expect(page).toHaveURL(/as=table/);
  await expect(page).toHaveURL(/sort=bytes/);
});

test('the list of the topics says its rate is over the same window as the flow: the last 6 minutes', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&as=table');
  const head = page.locator('th[data-head="produced"]');
  await expect(head).toBeVisible();
  await expect(head).toHaveAttribute('aria-description', /24 derniers relevés/);
});

test('the view in time keeps the filters, and the export says them', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&by=produced&team=sales&min_lag=100');
  await page.getByTestId('org-as-time').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page).toHaveURL(/team=sales/);
  await expect(page).toHaveURL(/min_lag=100/);
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('export-filters')).toContainText('team');
  await expect(page.getByTestId('export-filters')).toContainText('min_lag');
});

test('the chip of a family keeps the view and the axis when it is taken off', async ({ page }) => {
  await page.goto('/c/demo/org?tab=topics&family=clickstream&as=time&by=read');
  await expect(page.locator('[data-testid="critere"][data-param="family"]')).toBeVisible();
  await page.getByTestId('critere-off-family').click();
  await expect(page).toHaveURL(/as=time/);
  await expect(page).toHaveURL(/by=read/);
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
  await expect(page.getByTestId('org-time-computing')).toContainText('calcul sur 15 j…');
  await expect(page.getByTestId('org-time-computing')).toHaveCount(0, { timeout: 30_000 });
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

// The rates of a column are written in one unit, the one of the largest; a size keeps its own (mock-ups of v0.59).
const UNIT = /(?:Kio|Mio|Gio|Tio|Pio|(?<![A-Za-z])o)\b/;
const unitsOf = (texts: string[]) => new Set(texts.map((x) => x.match(UNIT)?.[0]).filter(Boolean));

/** The bytes a size says, in its own unit (« 3,8 Tio », « 71 Gio »). */
const inBytes = (s: string) => {
  const [, figure, unit] = s.match(/([\d\s\u00a0\u202f]+(?:,\d+)?)\s*(o|Kio|Mio|Gio|Tio|Pio)\b/)!;
  return Number(figure.replace(/\s/g, '').replace(',', '.')) * 1024 ** ['o', 'Kio', 'Mio', 'Gio', 'Tio', 'Pio'].indexOf(unit);
};

/** The sizes of a table sorted on them: each in its own unit, from the biggest down, and its bubble says the same figure. */
async function sizesSortedAndSaid(page: Page, testid: string) {
  const cells = page.getByTestId(testid).locator('td[data-col="bytes"]');
  await expect(cells.first()).toBeVisible({ timeout: 30_000 });
  const texts = (await cells.allTextContents()).map((x) => x.trim()).filter((x) => UNIT.test(x));
  expect(texts.length, `${testid}: figures read in the column`).toBeGreaterThan(2);
  const values = texts.map(inBytes);
  expect(values, texts.join(' | ')).toEqual([...values].sort((a, b) => b - a));
  for (const i of [0, 1, 2]) {
    await cells.nth(i).hover();
    await expect(page.getByRole('tooltip')).toHaveText(new RegExp(`^${(await cells.nth(i).textContent())!.trim()}, \\d+ %`));
  }
}

test('the sizes of the topics and of the families are sorted by their value, and their bubble says it', async ({ page }) => {
  await scenario(page);
  for (const [tab, testid] of [['topics', 'org-topics'], ['families', 'org-families']] as const) {
    await page.goto(`/c/demo/org?tab=${tab}&as=table`);
    await sizesSortedAndSaid(page, testid);
  }
});

test('the bytes a second of the topics column are in one unit', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=topics&as=table');
  // The bytes a second are a column of their own, shown on demand.
  await showColumns(page, 'org-topics', 'bytes_rate');
  const cells = page.getByTestId('org-topics').locator('td[data-col="bytes_rate"] [data-testid="volume"]');
  await expect(cells.first()).toBeVisible({ timeout: 30_000 });
  const texts = (await cells.allTextContents()).filter((x) => /\/s/.test(x) && UNIT.test(x));
  expect(texts.length).toBeGreaterThan(1);
  expect([...unitsOf(texts)], texts.join(' | ')).toHaveLength(1);
});

// Each size is written in its own unit (mock-ups of v0.59), so that a small one keeps its digits beside a big one; its bubble says it again.
test('a size is written in its own unit, and its bubble has its exact value', async ({ page }) => {
  const exact = /^[\d\s  ,]+ (?:o|Kio|Mio|Gio|Tio|Pio)$/;
  const real = (await (await page.request.get('/api/v1/clusters/demo/families?limit=1000')).json()) as { items: { name: string; bytes: number }[] } & Record<string, unknown>;
  expect(real.items.length).toBeGreaterThan(2);
  // The first family weighs 5 TiB, the second 300 bytes.
  const [big, small] = real.items;
  await page.route('**/clusters/demo/families?*', (route) =>
    route.fulfill({ json: { ...real, items: real.items.map((f, i) => (i === 0 ? { ...f, bytes: 5 * 1024 ** 4 } : i === 1 ? { ...f, bytes: 300 } : f)) } }),
  );
  await page.goto('/c/demo/org?tab=families&as=table');
  const cell = (name: string) => page.getByTestId('org-families').locator('tr', { has: page.getByText(name, { exact: true }) }).locator('td[data-col="bytes"]');
  await expect(cell(big.name)).toContainText('5 Tio', { timeout: 30_000 });
  await expect(cell(small.name)).toHaveText(/^\s*300 o\s*$/);
  // The cell is drawn (v34 a23): its bubble says the exact value, then the share of the biggest family of the page.
  await cell(small.name).hover();
  await expect(page.getByRole('tooltip')).toHaveText(/^300 o, /);
  await cell(big.name).hover();
  await expect(page.getByRole('tooltip')).toHaveText(/^5 Tio, /);
  await page.unroute('**/clusters/demo/families?*');

  // The same on the real figures: every cell of the column, the bytes a second of the topics.
  await scenario(page);
  await page.goto('/c/demo/org?tab=topics&as=table');
  const sizes = page.getByTestId('org-topics').locator('td[data-col="bytes"]');
  await expect(sizes.first()).toBeVisible({ timeout: 30_000 });
  for (const c of (await sizes.all()).slice(0, 5)) {
    if (!UNIT.test((await c.textContent()) ?? '')) continue;
    await c.hover();
    // The size is drawn (v34 a17): its bubble says the exact value, then the share of the biggest topic of the page.
    expect(await page.getByRole('tooltip').textContent(), 'bubble of a size').toMatch(/^[\d\s  ,]+ (?:o|Kio|Mio|Gio|Tio|Pio), \d+ % du plus gros topic de la page$/);
  }
  // The bytes a second are a column of their own, shown on demand.
  await showColumns(page, 'org-topics', 'bytes_rate');
  const rates = page.getByTestId('org-topics').locator('td[data-col="bytes_rate"] [data-testid="volume"]');
  await expect(rates.first()).toBeVisible({ timeout: 30_000 });
  const withBytes = rates.filter({ hasText: /o\/s/ });
  await withBytes.first().hover();
  expect(await page.getByRole('tooltip').textContent(), 'bubble of a rate').toMatch(/^[\d\s  ,]+ (?:o|Kio|Mio|Gio|Tio)\/s\n/);
});
