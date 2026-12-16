import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { domain, openMenu, screen } from './frame-helpers';
import { openFilters } from './conso-helpers';
import { streamsFigures } from '../src/lib/streamsSummary';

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
  // A group nobody consumes for comes first, then the others by lag.
  await expect(rows(page).first()).toHaveAttribute('data-app', 'legacy-billing-sync');
  await expect(row(page, 'legacy-billing-sync')).toHaveAttribute('data-state', 'Empty');
  await expect(row(page, 'legacy-billing-sync')).toHaveAttribute('data-confidence', 'probable');
  await expect(row(page, 'legacy-billing-sync').getByTestId('stream-confidence')).toHaveText('probable');
  await expect(row(page, 'orders-enricher')).toHaveAttribute('data-confidence', 'certain');
  await expect(row(page, 'orders-enricher').getByTestId('stream-confidence')).toHaveText('certaine');

  // What the card of orders-enricher draws: at least two steps, the machines and the lag; the topics read are found by the filter (below).
  const o = row(page, 'orders-enricher');
  await expect(o.getByTestId('stream-mini')).toContainText('≥ 2');
  await expect(o.getByTestId('stream-anomaly')).toHaveText('anomalie');
  await expect(row(page, 'fraud-scoring-stream').getByTestId('stream-mini')).toContainText('≥ 1');
  await expect(row(page, 'fraud-scoring-stream').getByTestId('stream-anomaly')).toHaveCount(0);
  await openFilters(page);
  await page.getByTestId('streams-filter').fill('customers.v1.profiles');
  await expect(row(page, 'orders-enricher')).toHaveCount(1);
  await expect(row(page, 'legacy-billing-sync')).toHaveCount(0);
  await page.getByTestId('streams-filter').fill('');
  await expect(rows(page)).toHaveCount(3);
  // The lag of a group that stopped is in red: nobody is going to catch it up.
  await expect(row(page, 'legacy-billing-sync').getByTestId('stream-lag')).toHaveClass(/bad/);

  await expect(page.getByTestId('streams-count')).toHaveText('3 applications');
});

test('the confidence filters the list, in blocks, and the address keeps it', async ({ page }) => {
  await page.goto('/c/streams/streams');
  await expect(rows(page)).toHaveCount(3);
  await expect(page.getByTestId('streams-count')).toHaveText('3 applications');
  await openFilters(page);
  await page.getByTestId('streams-conf-certain').click();
  await expect(page).toHaveURL(/conf=certain/);
  await expect(rows(page)).toHaveCount(2);
  await expect(row(page, 'legacy-billing-sync')).toHaveCount(0);
  await page.getByTestId('streams-conf-probable').click();
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toHaveAttribute('data-app', 'legacy-billing-sync');
  await page.reload();
  await expect(rows(page)).toHaveCount(1);
  // No value is all of them: the token of the line « Filtrer » takes the filter off.
  await page.getByTestId('streams-conf-probable-retirer').click();
  await expect(rows(page)).toHaveCount(3);
  await openFilters(page);

  // By name or by a topic it reads.
  await page.getByTestId('streams-filter').fill('billing.invoices');
  await expect(rows(page)).toHaveCount(1);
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
  await page.goto('/c/streams/streams');
  const long = row(page, name);
  await expect(long).toHaveCount(1);
  await expect(long.getByTestId('stream-open')).toHaveAttribute('title', name);
  const box = await long.getByTestId('stream-open').boundingBox();
  expect(box!.width).toBeLessThan(450);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

const app = (page: Page, name: string) => page.goto(`/c/streams/streams/${name}`);

test('the page of an application draws its two sub-topologies, linked by the repartition, with their stores', async ({ page }) => {
  await page.goto('/c/streams/streams');
  await page.locator('[data-testid="stream-row"][data-app="orders-enricher"]').getByTestId('stream-open').click();
  await expect(page).toHaveURL(/\/c\/streams\/streams\/orders-enricher$/);
  await expect(page.getByTestId('tab-streams')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('stream-name')).toHaveText('orders-enricher');
  await expect(page.getByTestId('stream-state')).toHaveAttribute('data-state', 'Stable');
  await expect(page.getByTestId('stream-confidence')).toHaveText('certaine');
  await expect(page.getByTestId('stream-fig-sub')).toContainText('≥ 2');
  // The stores are in the drawing, one barrel each (the strip of five figures is gone).
  await expect(page.getByTestId('stream-drawing').getByTestId('stream-store')).toHaveCount(3);

  // What the API says is what is drawn.
  const api = await (await page.request.get('/api/v1/clusters/streams/streams/orders-enricher')).json();
  expect(api.subtopologies).toHaveLength(2);
  const drawing = page.getByTestId('stream-drawing');
  // The topics read are in the drawing (up to the 6 of the limit): the count the strip of figures said.
  await expect(drawing.getByTestId('stream-source')).toHaveCount(Math.min(api.sources.length, 6));
  await expect(drawing.getByTestId('stream-subtopology')).toHaveCount(2);
  await expect(drawing.getByTestId('stream-repartition')).toHaveCount(1);
  await expect(drawing.getByTestId('stream-repartition')).toHaveAttribute('data-topic', api.repartitions[0].topic);
  await expect(drawing.getByTestId('stream-repartition')).toHaveAttribute('data-certain', 'true');
  await expect(drawing.getByTestId('stream-store')).toHaveCount(3);
  for (const s of ['orders-store', 'orders-dedup-store', 'orders-by-customer-store']) {
    await expect(drawing.locator(`[data-testid="stream-store"][data-store="${s}"]`)).toHaveCount(1);
  }
  // No repartition carries the name of a store: the sub-topology that holds it is a supposition, said with the sign ≈.
  for (const s of api.stores) expect(s.approx).toBe(true);
  await expect(drawing.locator('[data-testid="stream-store"][data-approx="true"]')).toHaveCount(3);
  await expect(drawing.getByTestId('stream-store').first()).toContainText('≈');
  await expect(drawing.getByTestId('stream-source')).toHaveCount(3);
  for (const t of ['orders.v2.events', 'payments.card-auth', 'customers.v1.profiles']) {
    await expect(drawing.locator(`[data-testid="stream-source"][data-topic="${t}"]`)).toHaveCount(1);
  }
  // The sources go to the first sub-topology by supposed links (dotted); the one that the repartition proves is plain.
  await expect(drawing.locator('[data-testid="stream-link"][data-sup="true"]')).not.toHaveCount(0);
  await expect(drawing.locator('[data-testid="stream-link"][data-sup="false"]')).not.toHaveCount(0);
  // Only the reading of the repartition is proven (the group has positions on it): which sub-topology writes it is the order of the names.
  await expect(drawing.locator('[data-testid="stream-link"][data-sup="false"]')).toHaveCount(1);
  // The outputs are not seen: nothing attributes a producer to the application.
  await expect(drawing.getByTestId('stream-unseen')).toContainText('sorties non vues');
  await expect(drawing.getByTestId('stream-unseen')).toContainText('pourquoi ?');
  // The lag of the group is on the arrows.
  await expect(drawing.getByTestId('stream-lag-label').first()).toContainText('retard');

  // What cannot be seen, in words: the three that hold for every application, the outputs, and not the links (the group reads its repartition).
  const codes = await page.getByTestId('stream-blind-item').evaluateAll((els) => els.map((e) => e.getAttribute('data-code')));
  expect(codes).toEqual(['stateless_nodes', 'stores_without_changelog', 'subtopologies_minimum', 'written_unseen']);
  await expect(page.getByTestId('stream-blind')).toContainText('Les nœuds sans état');
  await expect(page.getByTestId('stream-legend')).toContainText('Rattachement supposé');
});

test('with two repartitions the whole chain is dotted, and the page says its order is supposed', async ({ page }) => {
  // The application is what the API says, with a second repartition and a third sub-topology: the group has positions on both.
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
  await expect(drawing.getByTestId('stream-subtopology')).toHaveCount(3);
  await expect(drawing.getByTestId('stream-repartition')).toHaveCount(2);
  await expect(drawing.getByTestId('stream-repartition').first()).toHaveAttribute('data-certain', 'true');
  // Nothing proves which sub-topology writes or reads which repartition: no link is plain.
  await expect(drawing.locator('[data-testid="stream-link"][data-sup="false"]')).toHaveCount(0);
  await expect(page.locator('[data-testid="stream-blind-item"][data-code="chain_order"]')).toContainText('l’ordre de la chaîne est celui des noms');
});

test('a box of the drawing opens its detail on the right, and the topic page is one of its ways out, with the mouse or the keyboard', async ({ page }) => {
  await app(page, 'orders-enricher');
  await page.locator('[data-testid="stream-source"][data-topic="orders.v2.events"]').click();
  const panel = page.getByTestId('side-panel').getByTestId('stream-node-panel');
  await expect(panel).toHaveAttribute('data-node', 'orders.v2.events');
  await expect(page).toHaveURL(/node=src%3Aorders\.v2\.events|node=src:orders\.v2\.events/);
  await openMenu(panel);
  await expect(panel.getByTestId('stream-node-group-icon')).toHaveAttribute('data-icon', 'people');
  await expect(panel.getByTestId('stream-node-group')).toHaveAttribute('href', /\/g\/orders-enricher/);
  await panel.getByTestId('stream-node-topic-link').click();
  await expect(page).toHaveURL(/\/c\/streams\/t\/orders\.v2\.events/);
  await page.goBack();
  await expect(page.getByTestId('stream-drawing')).toBeVisible();
  await page.locator('[data-testid="stream-store"][data-store="orders-store"]').focus();
  await page.keyboard.press('Enter');
  const store = page.getByTestId('side-panel').getByTestId('stream-node-panel');
  await expect(store).toHaveAttribute('data-node', 'orders-store');
  await expect(store.getByTestId('stream-node-topic')).toHaveText('orders-enricher-orders-store-changelog');
  await expect(store.getByTestId('stream-node-sub')).toBeVisible();
  await expect(store.getByTestId('stream-node-sure')).toHaveAttribute('data-certain', /true|false/);
  await openMenu(store);
  await store.getByTestId('stream-node-topic-link').click();
  await expect(page).toHaveURL(/\/c\/streams\/t\/orders-enricher-orders-store-changelog$/);
});

test('the sentence of a group that stopped keeps its space before the lag, and the legend and the limits have their margin', async ({ page }) => {
  await app(page, 'legacy-billing-sync');
  // The text as it is read: the two sentences are apart (a space, not "plus.Retard").
  const said = await page.getByTestId('stream-stopped').evaluate((e) => e.textContent ?? '');
  expect(said).toMatch(/ne consomme plus\. Retard : /);
  for (const id of ['stream-legend', 'stream-blind']) {
    const pad = await page.getByTestId(id).evaluate((e) => parseFloat(getComputedStyle(e).paddingLeft));
    expect(pad, id).toBeGreaterThanOrEqual(8);
  }
});

test('a probable application says why, and a group that stopped says it no longer consumes', async ({ page }) => {
  await app(page, 'legacy-billing-sync');
  await expect(page.getByTestId('stream-confidence')).toHaveText('probable');
  await expect(page.getByTestId('stream-probable')).toContainText('Seuls les noms des topics internes');
  await expect(page.getByTestId('stream-state')).toHaveAttribute('data-state', 'Empty');
  await expect(page.getByTestId('stream-stopped')).toContainText('Aucun membre dans le consumer group');
  await expect(page.getByTestId('stream-stopped')).toContainText('Retard : ');
  // One sub-topology, the store of its changelog, the topic it reads.
  const drawing = page.getByTestId('stream-drawing');
  await expect(drawing.getByTestId('stream-subtopology')).toHaveCount(1);
  await expect(drawing.getByTestId('stream-store')).toHaveCount(1);
  await expect(drawing.locator('[data-testid="stream-source"][data-topic="billing.invoices.v1"]')).toHaveCount(1);
  await expect(drawing.getByTestId('stream-repartition')).toHaveCount(0);
  // Nobody consumes: the lag on the topic read is red, in the drawing.
  await expect(drawing.getByTestId('stream-lag-label').first()).toHaveClass(/bad/);
  await expect(page.getByTestId('stream-anomaly')).toHaveCount(0);
});

test('a second group that reads the repartition is an anomaly, on the list and on the page, and the group is a click away', async ({ page }) => {
  await app(page, 'orders-enricher');
  await expect(page.getByTestId('stream-anomaly')).toHaveText('anomalie');
  const banner = page.getByTestId('stream-anomaly-banner');
  await expect(banner).toHaveCount(1);
  await expect(banner).toContainText('est lu par un second consumer group');
  await expect(banner).toContainText('KSTREAM-AGGREGATE-0000000004-repartition');
  await expect(page.getByTestId('stream-stranger')).toContainText('lu aussi par orders-enricher-canary');
  await banner.getByTestId('stream-anomaly-group').click();
  await expect(page).toHaveURL(/\/c\/streams\/g\/orders-enricher-canary$/);
  // The canary is not an application: its page has no line for it, and the API says so.
  await expect(page.getByTestId('group-state')).toBeVisible();
  await expect(page.getByTestId('stream-mention')).toHaveCount(0);
  const r = await page.request.get('/api/v1/clusters/streams/streams/orders-enricher-canary');
  expect(r.status()).toBe(404);
  await app(page, 'orders-enricher-canary');
  await expect(page.getByTestId('stream-unknown')).toContainText('n’existe pas à cette date');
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
  await expect(page.getByTestId('group-state')).toBeVisible();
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
  await expect(row(page, 'orders-enricher').getByTestId('stream-mini')).toContainText('≥ 2');
  await expect(row(page, 'orders-enricher').getByTestId('stream-anomaly')).toHaveText('anomalie');
  await row(page, 'orders-enricher').getByTestId('stream-open').click();
  await expect(page).toHaveURL(new RegExp(`/c/streams/streams/orders-enricher\\?at=${at}$`));
  await expect(page.getByTestId('stream-drawing').getByTestId('stream-subtopology')).toHaveCount(2);
  await expect(page.getByTestId('stream-drawing').getByTestId('stream-store')).toHaveCount(3);
  await expect(page.getByTestId('stream-anomaly-banner')).toHaveCount(1);
  // The way back to the group keeps the date.
  await page.getByTestId('stream-group').click();
  await expect(page).toHaveURL(new RegExp(`/c/streams/g/orders-enricher\\?at=${at}$`));
  await page.getByTestId('group-view-description').click();
  await expect(page.getByTestId('stream-mention-link')).toBeVisible();

  // Before the first reading, nothing to say.
  await page.goto('/c/streams/streams?at=1000');
  await expect(page.getByTestId('no-data')).toBeVisible();
});

test('the table is one click away, five columns, and keeps the address and the filters', async ({ page }) => {
  await page.goto('/c/streams/streams');
  await expect(page.getByTestId('streams-table')).toHaveCount(0);
  await expect(page.getByTestId('streams-cards')).toBeVisible();
  await page.getByTestId('streams-view-table').click();
  await expect(page).toHaveURL(/as=table/);
  const table = page.getByTestId('streams-table');
  await expect(table.locator('th')).toHaveCount(5);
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

// The figures of the band, from a list written by hand: a pure function, no browser. What is not known is null, never a zero.
test.describe('streamsFigures', () => {
  const app = (over: Record<string, unknown> = {}) => ({ name: 'a', state: 'Stable', lag: 10, lag_known: true, anomalies: [], instances: { known: true, items: [{ id: 'x', host: 'h' }], before: { state: 'stable', count: 1 } }, ...over });
  const list = (items: unknown[], orphans: unknown = null) => ({ items, orphans }) as never;

  test('adds up what is known and says at least when something is not', () => {
    const f = streamsFigures(list([app(), app({ lag: 5 }), app({ lag_known: false, instances: { known: false, items: null, before: { state: 'stable', count: 0 } } })]));
    expect(f.apps).toBe(3);
    expect(f.instances).toEqual({ n: 2, approx: true });
    expect(f.lag).toEqual({ n: 15, approx: true });
  });

  test('a figure known for no application is null, not zero', () => {
    const f = streamsFigures(list([app({ lag_known: false, instances: undefined })]));
    expect(f.instances).toBeNull();
    expect(f.lag).toBeNull();
  });

  test('counts the applications in recovery and with an anomaly, and not the stopped ones', () => {
    const dropped = { known: true, items: [], before: { state: 'dropped', count: 2 } };
    const f = streamsFigures(list([app({ instances: dropped }), app({ state: 'Empty', instances: dropped }), app({ anomalies: [{}] })]));
    expect(f.recovering).toBe(1);
    expect(f.anomalies).toBe(1);
  });

  test('the orphans are counted when judged, and their reason is kept when not', () => {
    expect(streamsFigures(list([app()], { judged: true, reason: null, history_days: 9, items: [{}, {}] })).orphans).toEqual({ n: 2 });
    expect(streamsFigures(list([app()], { judged: false, reason: 'short_history', history_days: 2, items: [] })).orphans).toEqual({ why: 'short_history' });
    expect(streamsFigures(list([app()], null)).orphans).toEqual({ why: 'no_pass' });
  });
});

test('the menu of the detail of a box is closed by default and holds its entries once opened', async ({ page }) => {
  await app(page, 'orders-enricher');
  await page.locator('[data-testid="stream-source"][data-topic="orders.v2.events"]').click();
  const panel = page.getByTestId('side-panel').getByTestId('stream-node-panel');
  await expect(panel).toBeVisible();
  await expect(panel.locator('[role="menu"]')).toBeHidden();
  await expect(panel.getByTestId('stream-node-topic-link')).toBeHidden();
  await openMenu(panel);
  await expect(panel.locator('[role="menu"]').getByTestId('stream-node-topic-link')).toBeVisible();
});
