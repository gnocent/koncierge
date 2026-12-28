import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { domain, openMenu, screen, showColumns } from './frame-helpers';
import { openFilters, streamUrl } from './conso-helpers';

// The Kafka Streams applications of a cluster, deduced from its groups, its topics and its
// positions. `streams` is the preset streams (e2e/serve.sh): orders-enricher is certain (two
// sub-topologies, a repartition, three stores), fraud-scoring-stream is certain too, with one
// sub-topology, legacy-billing-sync is probable (only the name of its changelog says it) and its
// group is empty, and the group orders-enricher-canary, which is not an application, reads the
// repartition of orders-enricher. `banc` has none.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const rows = (page: Page) => page.getByTestId('stream-row');
const row = (page: Page, name: string) => page.locator(`[data-testid="stream-row"][data-app="${name}"]`);

test('the applications are listed, what goes wrong first, with their confidence', async ({ page }) => {
  await page.goto('/c/streams/streams');
  await expect(rows(page)).toHaveCount(3);
  // A group nobody consumes for comes first.
  await expect(rows(page).first()).toHaveAttribute('data-app', 'legacy-billing-sync');
  await page.goto('/c/streams/streams?as=table');
  const line = (name: string) => page.locator(`[data-testid="stream-table-row"][data-app="${name}"]`);
  await expect(line('legacy-billing-sync')).toHaveAttribute('data-state', 'Empty');
  await expect(line('legacy-billing-sync')).toHaveAttribute('data-confidence', 'probable');
  await expect(line('legacy-billing-sync')).toContainText('probable');
  await expect(line('orders-enricher')).toHaveAttribute('data-confidence', 'certain');
  // The filter finds a topic read.
  await page.goto('/c/streams/streams?q=customers.v1.profiles');
  await expect(row(page, 'orders-enricher')).toHaveCount(1);
  await expect(row(page, 'legacy-billing-sync')).toHaveCount(0);
});

test('the confidence filters the list, in blocks, and the address keeps it', async ({ page }) => {
  await page.goto('/c/streams/streams?conf=certain');
  await expect(rows(page)).toHaveCount(2);
  await expect(row(page, 'legacy-billing-sync')).toHaveCount(0);
  await openFilters(page);
  await page.getByTestId('streams-conf-probable').click();
  await expect(page).toHaveURL(/conf=probable/);
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toHaveAttribute('data-app', 'legacy-billing-sync');
  await page.reload();
  await expect(rows(page)).toHaveCount(1);
  // No value is all of them: the token of the line « Filtrer » takes the filter off.
  await page.getByTestId('streams-conf-probable-retirer').click();
  await expect(rows(page)).toHaveCount(3);

  // By name or by a topic it reads.
  await page.goto('/c/streams/streams?q=billing.invoices');
  await expect(rows(page)).toHaveCount(1);
  await openFilters(page);
  await page.getByTestId('streams-filter').fill('nothing-like-it');
  await expect(page.getByTestId('streams-nomatch')).toHaveText('Aucune application ne correspond au filtre.');
});

test('a very long name is cut to its line, the whole of it in the tooltip', async ({ page }) => {
  // The list is what the API says: one application with a name of 110 characters.
  const name = 'marketplace-catalog-search-index-builder-with-seller-enrichment-and-availability-rollup-streams-prod-eu-west-v7';
  await page.route('**/api/v1/clusters/streams/streams*', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.items = [{ ...body.items[0], name }, ...body.items];
    await route.fulfill({ response: r, json: body });
  });
  await page.goto('/c/streams/streams?as=table');
  const open = page.locator(`[data-testid="stream-table-row"][data-app="${name}"]`).getByTestId('stream-table-open');
  await expect(open).toHaveAttribute('title', name);
  const box = await open.boundingBox();
  expect(box!.width).toBeLessThan(450);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

const app = (page: Page, name: string) => page.goto(streamUrl('streams', name, 'summary'));
// How the application was recognised and the state of its group are in the bubble of the pill.
const pill = (page: Page) => page.getByTestId('state-pill');

test('the page of an application draws its two steps, linked by the repartition, with their stores', async ({ page }) => {
  await app(page, 'orders-enricher');
  await expect(page.getByTestId('tab-streams')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('stream-name')).toHaveText('orders-enricher');
  await expect(pill(page)).toHaveAttribute('title', /Consumer group Stable\..*avec certitude/);
  await expect(page.getByTestId('stream-ind-subs')).toContainText('2 étapes au moins');

  // What the API says is what is drawn.
  const api = await (await page.request.get('/api/v1/clusters/streams/streams/orders-enricher')).json();
  expect(api.subtopologies).toHaveLength(2);
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-step')).toHaveCount(2);
  await expect(drawing.getByTestId('stream-repartition')).toHaveCount(1);
  await expect(drawing.getByTestId('stream-repartition')).toHaveAttribute('data-topic', api.repartitions[0].topic);
  await expect(drawing.getByTestId('stream-store')).toHaveCount(3);
  for (const s of ['orders-store', 'orders-dedup-store', 'orders-by-customer-store']) {
    await expect(drawing.locator(`[data-testid="stream-store"][data-store="${s}"]`)).toHaveCount(1);
  }
  // No repartition carries the name of a store: the step that holds it is a supposition, said with the sign ≈.
  for (const s of api.stores) expect(s.approx).toBe(true);
  await expect(drawing.locator('[data-testid="stream-store"][data-approx="true"]')).toHaveCount(3);
  await expect(drawing.getByTestId('stream-store').first()).toContainText('≈');
  await expect(drawing.getByTestId('stream-source')).toHaveCount(3);
  for (const t of ['orders.v2.events', 'payments.card-auth', 'customers.v1.profiles']) {
    await expect(drawing.locator(`[data-testid="stream-source"][data-topic="${t}"]`)).toContainText('non lus');
  }
  await expect(page.getByTestId('stream-legend')).toContainText('supposée');
  // The outputs are not seen; why is in the bubble of their box.
  await expect(drawing.getByTestId('stream-unseen')).toContainText('non vues');
  expect(api.blind).toEqual(['stateless_nodes', 'stores_without_changelog', 'subtopologies_minimum', 'written_unseen']);
  await expect(drawing.getByTestId('stream-unseen').locator('title')).toContainText('Les nœuds sans état');
});

test('with two repartitions the page draws three steps and says their order is supposed', async ({ page }) => {
  // The application is what the API says, with a second repartition and a third step: the group has positions on both.
  await page.route(/\/api\/v1\/clusters\/streams\/streams\/orders-enricher(\?.*)?$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const first = body.repartitions[0];
    body.repartitions.push({ ...first, topic: first.topic.replace('0000000004', '0000000009'), name: 'second', from: 1, to: 2 });
    body.subtopologies.push({ index: 2, partitions: first.partitions, reads: body.repartitions[1].topic, stores: [] });
    body.blind.push('chain_order');
    await route.fulfill({ response: r, json: body });
  });
  await app(page, 'orders-enricher');
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-step')).toHaveCount(3);
  await expect(drawing.getByTestId('stream-repartition')).toHaveCount(2);
  await expect(drawing.getByTestId('stream-unseen').locator('title')).toContainText('l’ordre de la chaîne est celui des noms');
});

test('a box of the drawing opens its detail on the right, and the topic page is one of its ways out, with the mouse or the keyboard', async ({ page }) => {
  await app(page, 'orders-enricher');
  await page.locator('[data-testid="stream-source"][data-topic="orders.v2.events"]').click();
  const panel = page.getByTestId('side-panel').getByTestId('stream-node-panel');
  await expect(panel).toHaveAttribute('data-node', 'orders.v2.events');
  await expect(page).toHaveURL(/lu=src(%3A|:)orders\.v2\.events/);
  await expect(page.getByTestId('stream-group')).toHaveAttribute('href', /\/g\/orders-enricher/);
  await panel.getByTestId('stream-node-topic-link').click();
  await expect(page).toHaveURL(/\/c\/streams\/t\/orders\.v2\.events/);
  await page.goBack();
  await expect(page.getByTestId('stream-drawing')).toBeVisible();
  await page.locator('[data-testid="stream-store"][data-store="orders-store"]').focus();
  await page.keyboard.press('Enter');
  const store = page.getByTestId('side-panel').getByTestId('stream-node-panel');
  await expect(store).toHaveAttribute('data-node', 'orders-store');
  await expect(store.getByTestId('stream-node-title')).toContainText('orders-store');
  await store.getByTestId('stream-node-topic-link').click();
  await expect(page).toHaveURL(/\/c\/streams\/t\/orders-enricher-orders-store-changelog$/);
});

test('a probable application says why, and a group that stopped is red', async ({ page }) => {
  await app(page, 'legacy-billing-sync');
  await expect(pill(page)).toHaveAttribute('title', /Consumer group Empty\..*Seuls les noms des topics internes/);
  await expect(page.getByTestId('stream-indicators-verdict')).toHaveAttribute('data-niveau', 'bad');
  await expect(page.getByTestId('stream-ind-lag')).toContainText('non lus');
  // One step, the store of its changelog, the topic it reads.
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-step')).toHaveCount(1);
  await expect(drawing.getByTestId('stream-store')).toHaveCount(1);
  await expect(drawing.locator('[data-testid="stream-source"][data-topic="billing.invoices.v1"]')).toHaveCount(1);
  await expect(drawing.getByTestId('stream-repartition')).toHaveCount(0);
});

test('a second group that reads the repartition is said on the page, and the group is a click away', async ({ page }) => {
  await app(page, 'orders-enricher');
  const pipe = page.getByTestId('stream-repartition');
  await expect(pipe).toHaveAttribute('data-topic', /KSTREAM-AGGREGATE-0000000004-repartition/);
  await expect(pipe.locator('title')).toContainText('orders-enricher-canary');
  // « Que faire ? » says the gravest; the other reader is a click away from the repartition itself.
  await pipe.click();
  await page.getByTestId('side-panel').getByTestId('stream-node-reader').click();
  await expect(page).toHaveURL(/\/c\/streams\/g\/orders-enricher-canary$/);
  // The canary is not an application: its page has no line for it, and the API says so.
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('stream-mention')).toHaveCount(0);
  const r = await page.request.get('/api/v1/clusters/streams/streams/orders-enricher-canary');
  expect(r.status()).toBe(404);
  await app(page, 'orders-enricher-canary');
  // At the present the page speaks of the cluster, not of a date.
  await expect(page.getByTestId('stream-unknown')).toContainText('L’application « orders-enricher-canary » n’existe pas, ou plus, sur ce cluster');
});

test('the page of a group that is an application links to its topology, and back', async ({ page }) => {
  await page.goto('/c/streams/g/orders-enricher?view=description');
  const mention = page.getByTestId('stream-mention');
  await expect(mention).toContainText('Application Kafka Streams');
  await expect(page.getByTestId('stream-mention-confidence')).toHaveText('certaine');
  await expect(mention).toContainText('2 sous-topologies au moins, 3 stores');
  await page.getByTestId('stream-mention-link').click();
  await expect(page).toHaveURL(/\/c\/streams\/streams\/orders-enricher$/);
  await page.getByTestId('stream-group').click();
  await expect(page).toHaveURL(/\/c\/streams\/g\/orders-enricher$/);

  // The probable one says so; a group that is not an application has no line.
  await page.goto('/c/streams/g/legacy-billing-sync?view=description');
  await expect(page.getByTestId('stream-mention-confidence')).toHaveText('probable');
  // The page of the group says that it is not one: its topology is not asked for, so no answer is a 404.
  const asked: string[] = [];
  const refused: string[] = [];
  page.on('request', (q) => { if (/\/api\/v1\/clusters\/streams\/streams\//.test(q.url())) asked.push(q.url()); });
  page.on('response', (p) => { if (p.status() === 404) refused.push(p.url()); });
  await page.goto('/c/streams/g/billing');
  await expect(page.getByTestId('state-pill')).toBeVisible();
  await expect(page.getByTestId('stream-mention')).toHaveCount(0);
  await page.waitForLoadState('networkidle');
  expect(asked).toEqual([]);
  expect(refused).toEqual([]);
});

test('at a date in the past, the list and the page are deduced from what was stored', async ({ page }) => {
  // The cluster starts a quarter of an hour in the past and replays it in 30 s: its clock is its own, the live answer says it.
  const live = await (await page.request.get('/api/v1/clusters/streams/streams')).json();
  expect(live.live).toBe(true);
  const at = live.at - 2 * 60_000;
  await expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/streams/streams/orders-enricher?at=${at}`);
        return r.ok() ? (await r.json()).lag_known : null;
      },
      { timeout: 60_000, intervals: [1000] },
    )
    .toBe(true);

  await page.goto(`/c/streams/streams?at=${at}`);
  await expect(rows(page)).toHaveCount(3);
  // The count of steps, a minimum, and the second reader of the repartition are those of the table.
  await page.goto(`/c/streams/streams?at=${at}&as=table`);
  const line = page.locator('[data-testid="stream-table-row"][data-app="orders-enricher"]');
  await expect(line).toBeVisible();
  if (!(await line.getByText('≥ 2', { exact: true }).isVisible())) await showColumns(page, 'streams-table', 'steps');
  await expect(line.getByText('≥ 2', { exact: true })).toBeVisible();
  await expect(line.locator('[title*="orders-enricher-canary lit aussi"]')).toHaveCount(1);
  await page.goto(streamUrl('streams', 'orders-enricher', 'summary', { at: String(at) }));
  await expect(page.getByTestId('stream-drawing').getByTestId('stream-step')).toHaveCount(2);
  await expect(page.getByTestId('stream-drawing').getByTestId('stream-store')).toHaveCount(3);
  await expect(page.getByTestId('stream-repartition').locator('title')).toContainText('orders-enricher-canary');
  // The way back to the group keeps the date.
  await page.getByTestId('stream-group').click();
  await expect(page).toHaveURL(new RegExp(`/c/streams/g/orders-enricher\\?at=${at}$`));
  await page.getByTestId('group-view-description').click();
  await expect(page.getByTestId('stream-mention-link')).toBeVisible();

  // Before the first reading, nothing to say.
  await page.goto('/c/streams/streams?at=1000');
  await expect(page.getByTestId('no-data')).toBeVisible();
});

test('the table is one click away, and keeps the address and the filters', async ({ page }) => {
  await page.goto('/c/streams/streams');
  await expect(page.getByTestId('streams-table')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(3);
  await page.getByTestId('streams-view-table').click();
  await expect(page).toHaveURL(/as=table/);
  const table = page.getByTestId('streams-table');
  await expect(table.getByTestId('stream-table-row')).toHaveCount(3);
  const api = await (await page.request.get('/api/v1/clusters/streams/streams')).json();
  const o = api.items.find((i: { name: string }) => i.name === 'orders-enricher');
  // The instances are the machines of the last pass (items of `instances`), not the threads of the group (`members`).
  await expect(table.locator('[data-testid="stream-table-row"][data-app="orders-enricher"]').getByTestId('stream-table-inst')).toContainText(String(o.instances.items.length));
  await page.getByTestId('streams-view-draw').click();
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('streams-table')).toHaveCount(0);
});

// The v34 frame: line 2 holds the screens of the domain, so the order is the one of the domain Consommation.
test.describe('the tab of the Streams', () => {

  test('the entry is on every cluster, after Groups in its domain, and says there is none when there is none', async ({ page }) => {
    await page.goto('/c/banc');
    await domain(page, 'consommation');
    const ids = await page.locator('[data-testid="menu-band"] a').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    const i = ids.indexOf('tab-streams');
    expect(i).toBeGreaterThan(0);
    expect(ids[i - 1]).toBe('org-tab-groups');
    await expect(page.getByTestId('tab-streams').locator('[data-icon]')).toBeVisible();

    await screen(page, 'tab-streams');
    await expect(page).toHaveURL(/\/c\/banc\/streams$/);
    await expect(page.getByTestId('tab-streams')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('streams-empty')).toContainText('Aucune application Streams reconnue');
    await expect(page.getByTestId('streams-empty')).toContainText('assignor stream');
    await expect(rows(page)).toHaveCount(0);
  });
});
