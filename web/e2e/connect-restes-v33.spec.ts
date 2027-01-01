import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { showColumns, view } from './frame-helpers';

// Kafka Connect, the remainder (v33, lot R33). `rebut` is the preset cycle (dlq.shop takes 1 message a second) with the simulated Connect; `parc` has
// two simulated Connect clusters whose plugins differ (the fake gives the versions: nothing is written by hand). The plugins are read in the
// background, so the tests wait for the first reading through the equivalent call, never for a delay.

const SINK = 'org.apache.kafka.connect.file.FileStreamSinkConnector';
const shot = async (page: Page, name: string) => {
  for (const w of [1280, 1500]) {
    await page.setViewportSize({ width: w, height: 900 });
    await page.screenshot({ path: `test-results/connect-restes/${name}-${w}.png` });
  }
};
const plugins = (page: Page) => page.request.get('/api/v1/connect-plugins').then((r) => r.json());
const read = (page: Page, n: number) =>
  expect.poll(async () => ((await plugins(page)).connects ?? []).filter((c: { at: number }) => c.at > 0).length, { timeout: 120_000 }).toBeGreaterThanOrEqual(n);

test.describe('rebut', () => {
  test('a sink that writes to a dead letter queue has its count of rejects in the table', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await act(page, { kind: 'connector.create', connect: 'main', plugin: SINK, connector: 'e2e-restes-dlq', settings: { topics: 'orders', file: '/tmp/e2e-out.txt', 'errors.deadletterqueue.topic.name': 'dlq.shop' } }, 'rebut');
    await page.goto('/c/rebut/connect?connect=main');
    await view(page, 'connect-view-table');
    const row = page.locator('[data-testid="connect-row"][data-connector="e2e-restes-dlq"]');
    await showColumns(page, 'connect-table', 'rejects');
    await expect(row.locator('td[data-col="rejects"]')).toHaveText(/^[1-9]/, { timeout: 120_000 });
    await shot(page, 'rejects');
  });
});

test.describe('plugins', () => {
  test('the plugins that differ are on the axis, the absent one is named, the others are counted', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await read(page, 2);
    await page.goto('/c/parc/connect?connect=main&health=main');
    await page.getByTestId('connect-inventory-plugins-toggle').click();
    const es = page.locator('[data-testid="connect-plugin"][data-class$="ElasticsearchSinkConnector"]');
    await expect(es).toBeVisible();
    await expect(es.locator('.dot')).toHaveCount(2);
    await expect(es.locator('.dot[data-version="14.0.12"]')).toBeVisible();
    await expect(es.locator('.dot[data-version="14.1.0"]')).toBeVisible();
    await expect(page.locator('[data-testid="connect-plugin-missing"][data-class$="S3SinkConnector"]')).toContainText('absent de lyon');
    await expect(page.getByTestId('connect-plugins-same')).toBeVisible();
    // The answer of one worker is said in the tooltip, and there is no table.
    await expect(es.locator('.dot').first()).toHaveAttribute('title', /un seul worker/);
    // A dot carries the initial of its Connect cluster (the letter of the legend) or, when it gathers several, their count (the names of its tooltip).
    const dots = es.locator('.dot');
    for (const d of await dots.all()) {
      const names = ((await d.getAttribute('title')) ?? '').split(/\s: /)[0].split(', ');
      await expect(d.locator('i')).toHaveText(names.length > 1 ? String(names.length) : /^[A-Z]$/);
      // The letter of a single cluster is the one the legend gives to that very cluster.
      if (names.length === 1) await expect(page.getByText(`${(await d.locator('i').textContent()) ?? ''} ${names[0]}`).first()).toBeVisible();
      await expect(d).toHaveClass(names.length > 1 ? /many/ : /^((?!many).)*$/);
    }
    const go = page.getByTestId('connect-plugins-go');
    await expect(go.and(page.locator('[href$="/c/parc/connect?in=lyon"]'))).toHaveCount(1);
    await expect(page.getByTestId('connect-inventory-plugins').locator('table')).toHaveCount(0);
    await shot(page, 'plugins');
  });

  test('an operator of one Connect cluster has nothing to compare with', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page, 'dora');
    await read(page, 1);
    await page.goto('/c/pilote/connect?connect=main&health=main');
    await page.getByTestId('connect-inventory-plugins-toggle').click();
    await expect(page.getByTestId('connect-plugins-alone')).toContainText('Aucun autre cluster Connect');
    await expect(page.getByTestId('connect-plugin')).toHaveCount(0);
    await shot(page, 'plugins-alone');
  });

  test('a reader does not see the zone and does not ask for it', async ({ page }) => {
    await login(page, 'lecteur');
    expect((await page.request.get('/api/v1/connect-plugins')).status()).toBe(403);
    const asked: string[] = [];
    page.on('request', (r) => r.url().includes('/connect-plugins') && asked.push(r.url()));
    await page.goto('/c/parc/connect?connect=main&health=main');
    await expect(page.getByTestId('connect-inventory-internal')).toBeVisible();
    await expect(page.getByTestId('connect-inventory-plugins')).toHaveCount(0);
    expect(asked).toEqual([]);
  });

  test('an operator of another cluster does not see the zone on a cluster she only reads', async ({ page }) => {
    await login(page, 'dorine');
    const asked: string[] = [];
    page.on('request', (r) => r.url().includes('/connect-plugins') && asked.push(r.url()));
    await page.goto('/c/parc/connect?connect=main&health=main');
    await expect(page.getByTestId('connect-inventory-internal')).toBeVisible();
    await expect(page.getByTestId('connect-inventory-plugins')).toHaveCount(0);
    await expect(page.getByTestId('connect-inventory-plugins-failed')).toHaveCount(0);
    expect(asked).toEqual([]);
  });

  test('two Kafka clusters with a Connect of the same name: the legend gives the Kafka cluster', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await read(page, 3);
    await page.goto('/c/parc/connect?connect=main&health=main');
    await page.getByTestId('connect-inventory-plugins-toggle').click();
    await expect(page.getByTestId('connect-inventory-plugins')).toContainText('main (parc)');
    await expect(page.getByTestId('connect-inventory-plugins')).toContainText('main (pilote)');
  });
});

test.describe('topics internes déclarés', () => {
  test('several triplets: the zone links to the setting', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page, 'supa');
    await page.goto('/c/ambigu/connect?connect=main&health=main');
    const link = page.getByTestId('connect-inventory-declare');
    await expect(link).toBeVisible({ timeout: 120_000 });
    await expect(link).toHaveAttribute('href', /\/settings\?section=clusters$/);
    await expect(link).toContainText('Les déclarer dans les réglages');
    await shot(page, 'declare-link');
  });

  test('someone who is not a super administrator is told who can declare, with no link to a screen she cannot open', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await page.goto('/c/ambigu/connect?connect=main&health=main');
    await expect(page.getByTestId('connect-inventory-declare-ask')).toBeVisible({ timeout: 120_000 });
    await expect(page.getByTestId('connect-inventory-declare')).toHaveCount(0);
  });

  test('declared topics are said so, and a declared topic that does not exist has no link', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await page.goto('/c/declare/connect?connect=main&health=main');
    await page.getByTestId('connect-inventory-internal-toggle').click({ timeout: 120_000 });
    await expect(page.getByTestId('connect-inventory-byname')).toContainText('déclarés dans les réglages');
    await expect(page.locator('a[title="journal.applicatif"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="connect-inventory-defect"][data-code="absent"]').first()).toBeVisible();
    await expect(page.locator('a[title="absent-offsets"]')).toHaveCount(0);
  });

  test('a declared topic has the badge Connect in the list, a topic that nobody declares does not', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await page.goto('/c/declare/org?tab=topics&nature=all&as=table');
    const row = (name: string) => page.locator('tr', { has: page.locator(`a[title="${name}"]`) });
    await expect(row('journal.applicatif').locator('[data-testid="org-row-nature"][data-nature="connect"]')).toContainText('Connect', { timeout: 60_000 });
    // A topic that nobody declares keeps no mark of nature.
    await expect(row('clics.web.bruts')).toBeVisible();
    await expect(row('clics.web.bruts').getByTestId('org-row-nature')).toHaveCount(0);
    await shot(page, 'declare-badge');
  });

  test('the summary of a declared topic names its Connect and links to it, another topic has no such line', async ({ page }) => {
    test.setTimeout(200_000);
    await login(page);
    await page.goto('/c/declare/t/journal.applicatif?tab=description');
    const line = page.getByTestId('topic-declared-by');
    await expect(line).toContainText('Topic interne de main', { timeout: 60_000 });
    await expect(page.getByTestId('topic-declared-by-link')).toHaveAttribute('href', /\/c\/declare\/connect\?.*connect=main/);
    await page.goto('/c/declare/t/clics.web.bruts');
    await expect(page.getByTestId('topic-flow-physical')).toBeVisible({ timeout: 60_000 });
    await page.goto('/c/declare/t/clics.web.bruts?tab=description');
    await expect(page.getByTestId('topic-declared-by')).toHaveCount(0);
  });
});
