import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openCompare } from './foot-helpers';

// The broker from the inside, the sequel (lot A2b of v32). On `jbod`, six brokers whose runs the
// simulator tells: the 2 restarts five times, the 4 leaves cleanly and stays away, the 5 returns with a directory fewer.
// Open to actions for the form of the maintenance only: nothing is run.

test.beforeEach(async ({ page }) => {
  test.setTimeout(90_000);
  await login(page);
});

test.describe('écarts', () => {
  const brokers = (page: Page) => page.locator('[data-testid^="spread-broker-"]');

  test('every broker is drawn, the mean said, the table starts from the highest, a link leads to the evolution of the same measure', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-mean-replicas')).toContainText('moy.');
    await brokers(page).first().click();
    await expect(page.getByTestId('spread-detail')).toBeVisible();
    await expect(page.getByTestId('around').getByRole('link', { name: 'dans le temps' })).toHaveAttribute('href', /as=time/);
    await page.goto('/c/jbod/spread?measure=replicas&as=table');
    await expect(page.getByTestId('spread-table').locator('th[aria-sort="descending"]')).toHaveCount(1);
  });

  test('by rack, by number, and the export holds every measure of every broker', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas&by=rack');
    await expect(page.locator('[data-testid^="spread-rack-"]')).toHaveCount(3, { timeout: 60_000 });
    await page.goto('/c/jbod/spread?as=table');
    await page.getByTestId('sort-name').click();
    const names = page.getByTestId('spread-table').locator('tbody tr td:first-child');
    await expect(names).toHaveCount(6, { timeout: 60_000 });
    const keys = (await names.allInnerTexts()).map((x) => Number(x.replace(/\D/g, '')));
    expect(keys).toEqual([...keys].sort((a, b) => a - b));
    await page.getByTestId('export-button').click();
    await page.getByTestId('export-format-json').click();
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = (await import('node:fs')).readFileSync(await download.path(), 'utf8');
    const items = JSON.parse(text).items;
    expect(items).toHaveLength(6);
    for (const k of ['replicas', 'replicas_gap', 'disk', 'cpu', 'bytes_in_estimated']) expect(Object.keys(items[0])).toContain(k);
  });

  test('h: a measure that only an agent gives, on a cluster without agent, is said so', async ({ page }) => {
    await page.goto('/c/atelier/spread?measure=cpu');
    await expect(page.getByText('Processeur et mémoire : aucun agent configuré.')).toBeVisible({ timeout: 60_000 });
  });
});

test.describe('latences', () => {
  test('a latency curve adds its band and the mean of the interval, both read in the address', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=health&win=24h&spread=1&mean=1&view=curves');
    await expect(page.getByTestId('curve-mean').first()).toBeAttached({ timeout: 90_000 });
    await expect(page.getByTestId('curve-spread').first()).toBeAttached({ timeout: 30_000 });
    await expect(page.getByTestId('curve-spread-legend').first()).toContainText('du plus bas au plus haut');
    await expect(page.getByTestId('curve-mean-legend').first()).toContainText('moyenne des requêtes');
    await page.goto('/c/agents/b/1?tab=health&win=24h&view=curves');
    await expect(page.getByTestId('curve-mean')).toHaveCount(0);
  });

  test('the band is refused under 6 h, with its reason', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=health&win=1h&spread=1&view=curves');
    const block = page.getByTestId('lat-spread-on').first();
    await expect(block).toBeDisabled({ timeout: 90_000 });
    await expect(page.getByTestId('curve-spread')).toHaveCount(0);
  });

  test('f: an empty mean series greys it without accusing the agent, the band and the 99th percentile stay', async ({ page }) => {
    await page.route(/curve\?.*mean_ms/, (route) => route.fulfill({ json: { speed: false, points: [] } }));
    await page.goto('/c/agents/b/1?tab=health&win=24h&mean=1&view=curves');
    await expect(page.getByText('aucune moyenne').first()).toBeVisible({ timeout: 90_000 });
    await expect(page.getByText('agent trop ancien')).toHaveCount(0);
    await expect(page.getByText('d’avant la v32')).toHaveCount(0);
    await expect(page.getByTestId('curve-mean')).toHaveCount(0);
    await expect(page.getByTestId('lat-mean-rules').first()).toHaveAttribute('href', /\/settings\?.*section=clusters/);
  });
});

test.describe('habituel', () => {
  test('the bytes in and out say their usual on the page, and the head says a gap of twice or more', async ({ page }) => {
    // Written: twice the usual. Read: 2 % over it, which is no gap.
    await page.route(/\/clusters\/agents\/through\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const all = (v: number) => body.flow.written.map(() => v);
      body.flow = { ...body.flow, written: all(2_048_000), read: all(5_222_400), estimated: false, partial: false, read_unknown: undefined, usual: { written: all(1_024_000), read: all(5_120_000) }, usual_missing: undefined, ratio: 2 };
      for (const t of body.topics?.rows ?? []) delete t.odd_since;
      await route.fulfill({ response: res, json: { ...body, topics: body.topics && { ...body.topics, rows: body.topics.rows.map((t: object) => ({ ...t, ratio: undefined })), others: undefined } } });
    });
    await page.goto('/c/agents/b/4?tab=summary');
    await expect(page.getByTestId('through-written')).toContainText('1 000 Kio/s d’habitude', { timeout: 60_000 });
    await expect(page.getByTestId('through-read')).toContainText('d’habitude');
    await expect(page.getByTestId('through-top')).toContainText('2 fois son habitude');
  });
});

test.describe('état i', () => {
  test('i: under 7 days of history the block Usual of the bytes in is greyed, with its reason', async ({ page }) => {
    await page.goto('/c/agents/b/4?tab=health&win=1h&usual=band&view=curves');
    const bytesIn = page.locator('figure.curve[data-testid^="curve-broker_metric"]').filter({ hasText: 'Octets produits' }).first();
    await expect(bytesIn).toBeVisible({ timeout: 90_000 });
    // No curve of this view has a usual to show: the block of the foot is off, with the reason of those that keep one.
    await openCompare(page);
    const block = page.getByTestId('foot-usual-band');
    await expect(block).toContainText('il faut 7 j', { timeout: 60_000 });
    await expect(block).toBeDisabled();
  });
});
