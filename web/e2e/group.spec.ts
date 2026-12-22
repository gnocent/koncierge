import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login, readyIn } from './helpers';
import { measure } from './measure';
import { listLevel } from './frame-helpers';
import { crossingUrl, groupTab, expectGroupView, crossingTab } from './conso-helpers';

// The page of a group (v4, criterion 3): its lag in three views kept in
// the address, an absolute scale and the gravity of each topic, a filter that
// holds a group of 2,000 topics, the reading of one topic by the group, under
// it, and the reading passed to another group. The transfer writes on
// `atelier`; `wide`, a group reading 2,000 topics, is only previewed.
const stamp = Date.now().toString(36);
const crumbs = (page: Page) => page.locator('nav.crumbs');
const panel = (page: Page) => page.getByTestId('action-panel');

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The committed offsets of a group on a topic, by partition. */
async function commits(page: Page, cluster: string, group: string, topic: string): Promise<Record<number, number>> {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}`);
  if (!r.ok()) return {};
  const positions: { topic: string; partition: number; commit?: number }[] = (await r.json()).positions ?? [];
  return Object.fromEntries(positions.filter((p) => p.topic === topic && p.commit !== undefined).map((p) => [p.partition, p.commit as number]));
}

test('the three views of the lag switch, and the address keeps the one shown', async ({ page }) => {
  // The lag in messages is the one of the members, the lag in time the one of the topics read: two tabs.
  await page.goto('/c/banc/g/analytics?view=messages');
  await expect(page.getByTestId('group-view-members')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-positions')).toBeVisible();
  await expect(page.getByTestId('group-curves')).toHaveCount(0);

  await groupTab(page, 'topics');
  await expectGroupView(page, 'topics');
  // 0.57: the lag has two pages, the map and the trajectory; the page shown is kept in the address.
  await page.getByTestId('group-sub-trajectory').click();
  await expect(page.getByTestId('group-trajectory')).toBeVisible();
  await expect(page.getByTestId('group-positions')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-sub-trajectory')).toHaveAttribute('aria-pressed', 'true');

  // 0.57: the pane « Historique » and its curves are gone from the group (the trajectory is a page of the lag).
  // v34 L2.11 (M5): the changes of the group are read under Activité, no longer under the curves.
  await groupTab(page, 'rebalances');
  await expect(page.getByTestId('group-changes')).toBeVisible();

  await groupTab(page, 'members');
  await expect(page).toHaveURL(/[?&]view=members/);
  await page.getByTestId('group-sub-balance').click();
  await expect(page.getByTestId('group-positions')).toBeVisible();
});

test('in messages, the bars have an absolute scale and each topic says how serious it is', async ({ page }) => {
  // analytics stopped 333 messages behind on each partition of orders: a scale full at 500.
  await page.goto('/c/banc/g/analytics?view=messages');
  await expect(page.getByTestId('group-legend')).toContainText('pleine à 500 messages de retard');
  await expect(page.getByTestId('group-legend')).toContainText('rattrapé par la rétention');
  const bar = page.getByTestId('group-partition').first();
  await expect
    .poll(async () => {
      const [i, track] = await Promise.all([bar.locator('.track i').boundingBox(), bar.locator('.track').boundingBox()]);
      return Math.round(((i?.width ?? 0) / (track?.width ?? 1)) * 100);
    })
    .toBe(67);
  await expect(page.getByTestId('group-bar-topic')).toHaveAttribute('data-health', 'warn');
  await expect(page.getByTestId('group-bar-topic')).toContainText('arrêté avec du retard');
  await expect(page.getByTestId('group-topic-orders')).toHaveAttribute('data-health', 'warn');
  await expect(page.getByTestId('group-topic-orders')).toContainText('arrêté avec du retard');

  // A group that keeps up: the same scale words, in green.
  await page.goto('/c/banc/g/billing?view=messages');
  await expect(page.getByTestId('group-topic-orders')).toHaveAttribute('data-health', 'ok');
  await expect(page.getByTestId('group-topic-orders')).toContainText('à jour');
});

test('a group of 2,000 topics opens and filters, its time measured @measure', async ({ page }) => {
  // The first reading of the cluster comes before the clock starts.
  await expect.poll(async () => (await page.request.get('/api/v1/clusters/wide/groups/ingest')).status(), { timeout: 60_000 }).toBe(200);
  // Timed by readyIn, polling every frame: the retries of `expect` would read a page that is
  // ready at 0.9 s at 1.9 s. The expects that follow only say what the page shows.
  // What the page asks while it opens: the group (no filter) and its flow, counted from the first request.
  const asked: string[] = [];
  page.on('request', (r) => {
    if (/\/groups\/ingest(\?|$)|\/flow\b.*group=ingest/.test(r.url())) asked.push(r.url());
  });
  const t0 = Date.now();
  await page.goto('/c/wide/g/ingest?view=messages');
  const opened = await readyIn(
    page,
    () => /^2\s000 topics sur 2\s000$/.test(document.querySelector('[data-testid="group-shown"]')?.textContent ?? '') && !!document.querySelector('[data-testid="group-topics"] .topic') && document.querySelectorAll('[data-testid="balance-member"]').length === 3,
    t0,
  );
  await expect(page.getByTestId('group-shown')).toHaveText(/^2\s000 topics sur 2\s000$/);
  await expect(page.getByTestId('group-topics').locator('.topic').first()).toBeVisible();
  await expect(page.getByTestId('balance-member')).toHaveCount(3);

  // At the opening: one request of the group and one of its flow (never one per topic or per partition).
  expect(asked.filter((u) => /\/groups\/ingest(\?|$)/.test(u)), 'one request of the group').toHaveLength(1);
  expect(asked.filter((u) => /\/flow\b/.test(u)), 'one request of the flow').toHaveLength(1);

  // The filter answers locally first, then asks the server once for the whole filter (after the debounce of Group.svelte). The filtered request is held
  // until the page has shown the local result: no delay is waited, the order is made by the hold.
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  const filteredRequests: string[] = [];
  let body: unknown;
  await page.route(/\/groups\/ingest\?(.*&)?q=0042(&|$)/, async (route) => {
    filteredRequests.push(route.request().url());
    await held;
    const res = await route.fetch();
    body = await res.json();
    await route.fulfill({ response: res, json: body });
  });
  const sent = page.waitForRequest(/\/groups\/ingest\?(.*&)?q=0042(&|$)/);
  const t1 = Date.now();
  await page.getByTestId('group-filter').fill('0042');
  // Local: the topic is alone on the page while the server has not answered yet (its request is held).
  await expect(page.getByTestId('group-shown')).toHaveText(/^1 topic sur 2\s000$/);
  await expect(page.getByTestId('group-topic-ingest.audit.0042')).toBeVisible();
  // Then the request of the filter leaves, one for the whole filter, and its answer brings the 3 partitions of the topic, one bar each.
  await sent;
  release();
  // The answer of the server holds the 3 partitions of the filtered topic (one position each), and the topic stays alone on the page.
  await expect.poll(() => body !== undefined).toBe(true);
  const positions: unknown[] = [];
  const walk = (v: unknown): void => {
    if (Array.isArray(v)) v.forEach(walk);
    else if (v && typeof v === 'object') {
      const o = v as Record<string, unknown>;
      if (o.topic === 'ingest.audit.0042' && typeof o.partition === 'number') positions.push(o);
      Object.values(o).forEach(walk);
    }
  };
  walk(body);
  expect(positions, 'the 3 partitions of the filtered topic').toHaveLength(3);
  await expect(page.getByTestId('group-shown')).toHaveText(/^1 topic sur 2\s000$/);
  expect(filteredRequests, 'one request for the whole filter').toHaveLength(1);
  const filtered = await readyIn(
    page,
    () => /^1 topic sur 2\s000$/.test(document.querySelector('[data-testid="group-shown"]')?.textContent ?? '') && !!document.querySelector('[data-testid="group-topic-ingest.audit.0042"]'),
    t1,
  );
  // Reference: the v31 opened this page in 1.60 to 1.71 s alone (1.79 to 1.86 s in the v32): the drift stays open (R33 step 12).
  measure('group: 2 000 topics opened', opened, 2000, 1650);
  measure('group: filter to 1 topic', filtered, 2000);
  await page.unroute(/\/groups\/ingest\?(.*&)?q=0042(&|$)/);

  // The filter keeps to topics: none matches, it says so.
  await page.getByTestId('group-filter').fill('nothing-like-it');
  await expect(page.getByTestId('group-topics')).toContainText('Aucun topic ne correspond au filtre.');
  await page.getByTestId('group-filter').fill('ingest.audit.00');
  await expect(page.getByTestId('group-shown')).toHaveText(/^25 topics sur 2\s000$/);
  await page.screenshot({ path: 'test-results/group/wide-filtered.png' });
});

test('a topic of the group opens its reading by the group, under the group, the topic page a link away', async ({ page }) => {
  await page.goto('/c/banc/g/billing?view=messages');
  await expect(page.getByTestId('group-topic-page-orders')).toHaveAttribute('href', /\/c\/banc\/t\/orders$/);
  await page.getByTestId('group-crossing-orders').click();
  await expect(page).toHaveURL(/\/c\/banc\/g\/billing\/t\/orders(\?|$)/);
  await expect(listLevel(page, 'Consumer groups')).toBeVisible();
  await expect(crumbs(page).getByRole('link', { name: /billing/ })).toBeVisible();
  await expect(crumbs(page).locator('strong')).toHaveText('orders');

  // The reading opens on its tiles; the table is the sub-view « Tableau » of the pane Retard.
  await crossingTab(page, 'partitions');
  // Each partition, the committed position against the end, as the API gives them.
  const api = await (await page.request.get('/api/v1/clusters/banc/groups/billing/topics/orders')).json();
  const rows = page.getByTestId('crossing-partition');
  await expect(rows).toHaveCount(6);
  for (const p of api.positions as { partition: number; commit: number }[]) {
    await expect(page.locator(`[data-testid="crossing-partition"][data-partition="${p.partition}"]`)).toHaveAttribute('data-commit', String(p.commit));
  }
  await expect(page.getByTestId('crossing-produced')).toContainText('msg/s');
  await expect(page.getByTestId('crossing-read')).toContainText('Lu par le consumer group');
  await expect(page.getByTestId('crossing-health')).toHaveAttribute('data-health', 'ok');
  await page.screenshot({ path: 'test-results/group/crossing.png' });
  // The holders of the topic are in the pane Membres.
  await crossingTab(page, 'members');
  await expect(page.getByTestId('crossing-holder')).toHaveCount(2);

  await page.getByTestId('crossing-topic').click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/orders(\?|$)/);
  await page.goBack();
  await page.getByTestId('crossing-group').click();
  await expect(page).toHaveURL(/\/c\/banc\/g\/billing(\?|$)/);
});

test('the reading passes to another group: an active one is refused, a stopped one takes the positions of the source', async ({ page }) => {
  const source = `transfert-${stamp}`;
  const target = `reprise-${stamp}`;
  // A group without members, standing where analytics stopped on orders.
  await act(page, { kind: 'offsets.align', group: source, source: 'analytics' });
  let sent: Record<string, unknown> = {};
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) sent = r.postDataJSON();
  });
  await page.goto(crossingUrl('atelier', source, 'orders', 'partitions'));
  await expect(page.getByTestId('crossing-partitions')).toBeVisible();
  await page.getByTestId('crossing-action-transfer').click();
  await expect(page.getByTestId('action-help')).toContainText(`${source} garde les siennes`);
  await expect(page.getByTestId('action-help')).toContainText('les autres consumer groups et le topic ne changent pas');
  await expect(page.getByTestId('transfer-erase')).not.toBeChecked();
  await expect(page.getByTestId('transfer-stopped')).toContainText('doit être arrêté');

  // billing has members: marked, and refused by the preview.
  await page.getByTestId('transfer-target-filter').fill('billing');
  await expect(page.getByTestId('transfer-target-billing')).toHaveAttribute('data-marked', 'true');
  await page.getByTestId('transfer-target-billing').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-group_active')).toContainText('billing');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();

  // A new group, typed: it has no member.
  await page.getByTestId('transfer-target-filter').fill(target);
  await page.getByTestId('transfer-target-new').click();
  await expect(page.getByTestId('transfer-target-picked')).toHaveText(target);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-transfer-said')).toContainText(`${target} reprendra la lecture de orders là où ${source} en est.`);
  await expect(page.getByTestId('plan-transfer-said')).toContainText(`${source} garde ses positions`);
  expect(sent).toEqual({ kind: 'offsets.transfer', group: target, source, topic: 'orders' });

  // The preview is the plan of the API, partition by partition.
  const plan = await (await actionCall(page, 'plan', sent)).json();
  expect(plan.blockers).toEqual([]);
  const rows = page.getByTestId('plan-transfer-row');
  await expect(rows).toHaveCount(plan.after.partitions.length);
  const cell = (v: number | null) => (v === null ? '' : String(v));
  const shown = await rows.evaluateAll((els) => els.map((e) => [e.getAttribute('data-partition'), e.getAttribute('data-source'), e.getAttribute('data-target'), e.getAttribute('data-after')]));
  expect(shown).toEqual(plan.after.partitions.map((r: { partition: number; source: number | null; target: number | null; after: number | null }) => [String(r.partition), cell(r.source), cell(r.target), cell(r.after)]));
  await panel(page).screenshot({ path: 'test-results/group/transfer-preview.png' });

  const before = await commits(page, 'atelier', source, 'orders');
  expect(Object.keys(before)).toHaveLength(6);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toContainText(`Lecture transférée à ${target}`);
  await expect.poll(() => commits(page, 'atelier', target, 'orders')).toEqual(before);
  expect(await commits(page, 'atelier', source, 'orders')).toEqual(before);

  // Where the source has no position, the target keeps its own: the preview says so.
  await act(page, { kind: 'offsets.delete', group: source, topics: ['orders'], only: [0] });
  await page.goto(crossingUrl('atelier', source, 'orders', 'partitions'));
  await expect(page.getByTestId('crossing-partitions')).toBeVisible();
  await page.getByTestId('crossing-action-transfer').click();
  await page.getByTestId('transfer-target-filter').fill(`${target}-2`);
  await page.getByTestId('transfer-target-new').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-source_missing')).toContainText('Partitions sans position de la source : 0.');
  await expect(page.getByTestId('plan-transfer-row').first()).toHaveAttribute('data-source', '');
});

test('the offsets actions of a group of 2,000 topics choose topics in blocks, through a filter, and partitions of one', async ({ page }) => {
  let sent: Record<string, unknown> = {};
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) sent = r.postDataJSON();
  });
  await page.goto('/c/wide/g/archive?view=messages');
  await page.getByTestId('group-action-delete').click();
  const picked = page.getByTestId('offsets-topics-picked');
  await expect(picked).toHaveText(/^2\s000 choisis sur 2\s000$/);
  await page.getByTestId('offsets-topics-filter').fill('0042');
  await page.getByTestId('offsets-topics-none').click();
  await expect(picked).toHaveText(/^1\s999 choisis sur 2\s000$/);
  await page.getByTestId('offsets-topics-filter').fill('');
  await page.getByTestId('offsets-topics-none').click();
  await expect(picked).toHaveText(/^0 choisi sur 2\s000$/);
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();

  // The topics a filter keeps, all at once; one left, its partitions in blocks.
  await page.getByTestId('offsets-topics-filter').fill('ingest.audit.004');
  await page.getByTestId('offsets-topics-all').click();
  await expect(picked).toHaveText(/^2 choisis sur 2\s000$/);
  await expect(page.getByTestId('offsets-parts')).toHaveCount(0);
  await page.getByTestId('offsets-topics-ingest.audit.0042').click();
  await expect(picked).toHaveText(/^1 choisi sur 2\s000$/);
  await expect(page.getByTestId('offsets-parts-picked')).toHaveText('3 choisies sur 3');
  await page.getByTestId('offsets-parts-1').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-summary')).toContainText('2 offsets retirés');
  expect(sent).toEqual({ kind: 'offsets.delete', group: 'archive', topics: ['ingest.audit.0046'], only: [0, 2] });
  await page.getByTestId('action-cancel').click();
});
