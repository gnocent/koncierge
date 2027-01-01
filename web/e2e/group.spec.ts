import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login, readyIn } from './helpers';
import { measure } from './measure';
import { listLevel } from './frame-helpers';
import { crossingUrl, groupTab, expectGroupView, crossingTab, openRemoval } from './conso-helpers';

// The page of a group (v4, criterion 3): its lag in three views kept in
// the address, an absolute scale and the gravity of each topic, a filter that
// holds a group of 2,000 topics, the reading of one topic by the group, under
// it, and the reading passed to another group. The transfer writes on
// `atelier`; `wide`, a group reading 2,000 topics, is only previewed.
const stamp = Date.now().toString(36);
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
  await expect(page.getByTestId('group-members-verdict')).toBeVisible();
  await expect(page.getByTestId('group-curves')).toHaveCount(0);

  await groupTab(page, 'topics');
  await expectGroupView(page, 'topics');
  // 0.59: the lag has two views, the drawing and the table; the one shown is kept in the address.
  await page.getByTestId('group-form-table').click();
  await expect(page.getByTestId('group-lag-table')).toBeVisible();
  await expect(page.getByTestId('group-members-verdict')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('group-form-table')).toHaveAttribute('aria-pressed', 'true');

  // 0.57: the pane « Historique » and its curves are gone from the group (the trajectory is a page of the lag).
  // v34 L2.11 (M5): the changes of the group are read under Activité, no longer under the curves.
  await groupTab(page, 'rebalances');
  // 0.59: the changes of the group are told in the History tab, their events one link away.
  await expect(page.getByTestId('group-history')).toBeVisible();
  await expect(page.getByTestId('group-changes-events')).toBeVisible();

  await groupTab(page, 'members');
  await expect(page).toHaveURL(/[?&]view=members/);
  // No member to balance here: the two views of the members are those of a group that has some.
  await expect(page.getByTestId('group-members-verdict')).toBeVisible();
  await page.goto('/c/banc/g/billing?view=members');
  await page.getByTestId('group-sub-balance').click();
  await expect(page.getByTestId('group-balance')).toBeVisible();
});

test('in messages, the bars have one scale, said, and each topic says how serious it is', async ({ page }) => {
  // analytics stopped 333 messages behind on each partition of orders.
  await page.goto('/c/banc/g/analytics?view=topics&by=topic&form=table');
  const full = page.getByTestId('group-lag-full');
  await expect(full).toContainText(/barre pleine\s: [\d\s  ]+ non lus/, { timeout: 30_000 });
  const scale = Number((await full.innerText()).replace(/\D/g, ''));
  const cell = page.getByTestId('group-lag-row').first().locator('td[data-col="lag"]');
  const lag = Number((await cell.locator('.mini > span').innerText()).replace(/\D/g, ''));
  await expect
    .poll(async () => {
      const [i, track] = await Promise.all([cell.locator('svg rect').nth(1).boundingBox(), cell.locator('svg .track').boundingBox()]);
      return Math.abs((i?.width ?? 0) / (track?.width ?? 1) - lag / scale);
    })
    .toBeLessThan(0.03);
  await expect(page.getByTestId('group-topic-orders')).toBeVisible();
  await expect(page.getByTestId('group-topic-said')).toHaveText(/en retard/);
  await expect(page.getByTestId('group-topic-said')).toHaveClass(/\bbad\b/);
  // Stopped: said at the head.
  await expect(page.getByTestId('group-lag-top-verdict')).toContainText('aucun lecteur');

  // A group that keeps up: the same words, without the alert.
  await page.goto('/c/banc/g/billing?view=topics&by=topic&form=table');
  await expect(page.getByTestId('group-topic-said')).toHaveText('à jour', { timeout: 30_000 });
  await expect(page.getByTestId('group-topic-said')).not.toHaveClass(/\bbad\b/);
});

test('a group of 2,000 topics opens and filters, its time measured @measure', async ({ page }) => {
  // The first reading of the cluster comes before the clock starts.
  await expect.poll(async () => (await page.request.get('/api/v1/clusters/wide/groups/ingest')).status(), { timeout: 60_000 }).toBe(200);
  // Timed by readyIn, polling every frame: the retries of `expect` would read a page that is
  // ready at 0.9 s at 1.9 s. The expects that follow only say what the page shows.
  // What the page asks while it opens: the group (no filter) and its one reading of the whole, counted from the first request.
  const asked: string[] = [];
  page.on('request', (r) => {
    if (/\/groups\/ingest(\/lag-grid)?(\?|$)/.test(r.url())) asked.push(r.url());
  });
  const t0 = Date.now();
  await page.goto('/c/wide/g/ingest?view=topics&form=table');
  const opened = await readyIn(page, () => !!document.querySelector('[data-testid="group-lag-row"]'), t0);
  await expect(page.getByTestId('group-lag-card')).toContainText(/5\s000 partitions lues sur 6\s000/);

  // At the opening: one request of the group and one of its positions (never one per topic or per partition).
  expect(asked.filter((u) => /\/groups\/ingest(\?|$)/.test(u)), 'one request of the group').toHaveLength(1);
  expect(asked.filter((u) => /\/lag-grid\?by=all&lines=40&/.test(u)), 'one reading of the whole').toHaveLength(1);

  // A large group: the whole stays on screen, said as being read, until the server has answered the filter, asked once. The filtered request is
  // held until the page has shown it: no delay is waited, the order is made by the hold.
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  const filteredRequests: string[] = [];
  const route = /\/groups\/ingest\/lag-grid\?(.*&)?q=audit\.0042&(.*&)?lines=40(&|$)/;
  await page.route(route, async (r) => {
    filteredRequests.push(r.request().url());
    await held;
    await r.fulfill({ response: await r.fetch() });
  });
  const sent = page.waitForRequest(route);
  const answered = page.waitForResponse(route);
  const rows = page.getByTestId('group-lag-row');
  const t1 = Date.now();
  await page.getByTestId('group-filter-topic').fill('audit.0042');
  await page.getByTestId('group-filter-topic').press('Enter');
  await sent;
  await expect(page.getByTestId('group-lag-card')).toContainText('lecture…');
  release();
  // The answer of the server holds the 3 partitions of the filtered topic, and the topic stays alone on the page.
  expect(await (await answered).json()).toMatchObject({ partitions: 3, topics: 1 });
  await expect(rows).toHaveCount(3);
  for (const row of await rows.all()) await expect(row).toHaveAttribute('data-topic', 'ingest.audit.0042');
  expect(filteredRequests, 'one request for the whole filter').toHaveLength(1);
  const filtered = await readyIn(
    page,
    () => [...document.querySelectorAll('[data-testid="group-lag-row"]')].map((e) => e.getAttribute('data-topic')).join() === Array(3).fill('ingest.audit.0042').join(),
    t1,
  );
  // Reference: the v31 opened this page in 1.60 to 1.71 s alone (1.79 to 1.86 s in the v32): the drift stays open (R33 step 12).
  measure('group: 2 000 topics opened', opened, 2000, 1650);
  measure('group: filter to 1 topic', filtered, 2000);
  await page.unroute(route);

  // The filter that none matches says so.
  await page.getByTestId('group-filter-topic-clear').click();
  await page.getByTestId('group-filter-topic').fill('nothing-like-it');
  await page.getByTestId('group-filter-topic').press('Enter');
  await expect(page.getByTestId('group-lag-nothing')).toContainText('Aucune partition ne correspond à « nothing-like-it ».');
  // The empty card and the field both offer to take the filter off.
  await page.getByTestId('group-lag-nothing').getByTestId('group-filter-topic-clear').click();
  const many = page.waitForResponse(/\/groups\/ingest\/lag-grid\?(.*&)?q=ingest\.audit\.00&(.*&)?lines=40(&|$)/);
  await page.getByTestId('group-filter-topic').fill('ingest.audit.00');
  await page.getByTestId('group-filter-topic').press('Enter');
  expect(await (await many).json()).toMatchObject({ partitions: 75, topics: 25 });
  await page.screenshot({ path: 'test-results/group/wide-filtered.png' });
});

test('the members and the topics of a group of 2,000 topics are read in their tabs', async ({ page }) => {
  await expect.poll(async () => (await page.request.get('/api/v1/clusters/wide/groups/ingest')).status(), { timeout: 60_000 }).toBe(200);
  await page.goto('/c/wide/g/ingest?view=members&sub=balance');
  await expect(page.getByTestId('balance-member')).toHaveCount(3);
  await page.getByTestId('group-view-description').click();
  await expect(page.getByTestId('group-description')).toContainText(/2\s000 topics/);
});

test('a topic of the group opens its reading by the group, under the group, the topic page a link away', async ({ page }) => {
  // 0.59: the former screen of the crossing is the lag of the group, filtered on the topic.
  await page.goto(crossingUrl('banc', 'billing', 'orders', 'partitions'));
  await expect(page).toHaveURL(/\/c\/banc\/g\/billing\?(.*&)?q=orders(&|$)/);
  await expect(listLevel(page, 'Consumer groups')).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: 'billing' })).toBeVisible();

  // Each partition, the committed position against the end, as the API gives them.
  const api = await (await page.request.get('/api/v1/clusters/banc/groups/billing/topics/orders')).json();
  const rows = page.getByTestId('group-lag-row');
  await expect(rows).toHaveCount(6, { timeout: 30_000 });
  for (const p of api.positions as { partition: number; commit: number }[]) {
    const cell = page.locator(`[data-testid="group-lag-row"][data-topic="orders"][data-partition="${p.partition}"] td[data-col="commit"]`);
    await expect.poll(async () => Number((await cell.innerText()).replace(/\D/g, ''))).toBe(p.commit);
  }
  await expect(page.getByTestId('group-lag-reads')).toContainText('msg/s');
  await expect(page.getByTestId('group-lag-reads')).toContainText(/produi/);
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  await page.screenshot({ path: 'test-results/group/crossing.png' });

  // The topic of a partition is a link of its detail, and the way back keeps the group.
  await rows.first().click();
  await page.getByTestId('group-part-sheet-topic-link').click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/orders(\?|$)/);
  await page.goBack();
  await expect(page).toHaveURL(/\/c\/banc\/g\/billing(\?|$)/);
  // The holders of the topic are in the tab Membres.
  await page.getByTestId('group-view-members').click();
  await page.getByTestId('group-sub-balance').click();
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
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
  await expect(page.getByTestId('group-lag-table')).toBeVisible();
  await page.getByTestId('group-action-transfer').click();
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
  await expect(page.getByTestId('group-lag-table')).toBeVisible();
  await page.getByTestId('group-action-transfer').click();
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
  await openRemoval(page);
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
