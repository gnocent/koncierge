import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { crossingUrl } from './conso-helpers';

// The former address of a group read on one topic (/g/G/t/T) is the page of the group filtered on the topic (q=). What the crossing showed is
// read in that page. No clock, no fixed wait.
/** The page of the group, filtered on the topic. */
const onFiltered = (page: Page, group: string, topic: string) => expect(page).toHaveURL((u) => u.pathname === `/c/${u.pathname.split('/')[2]}/g/${group}` && u.searchParams.get('q') === topic, { timeout: 90_000 });
const partitionRow = (page: Page, p: number) => page.locator(`[data-testid="group-lag-row"][data-partition="${p}"]`);

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the holders of a topic: each member of the filtered group says its client id, its machine and its partitions', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto(crossingUrl('banc', 'billing', 'orders', 'members'));
  await onFiltered(page, 'billing', 'orders');
  await page.getByTestId('group-sub-balance').click();
  const rows = page.getByTestId('balance-member');
  await expect(rows).toHaveCount(2, { timeout: 30_000 });
  for (const row of await rows.all()) {
    await row.click();
    const sheet = page.getByTestId('group-member-sheet');
    await expect(sheet).toHaveAttribute('data-member', (await row.getAttribute('data-member'))!);
    await expect(sheet.getByTestId('group-member-sheet-client')).toContainText(/\S/);
    await expect(sheet).toContainText('Machine');
    await expect(sheet.getByTestId('group-member-sheet-host')).toContainText(/\S/);
    await expect(sheet.getByTestId('group-member-sheet-count')).toContainText(/\d+/);
  }
});

// The topic stays in the address (q=) under every tab of the group; the places of the block are reached by click. No clock.
test.describe('the filter of a topic under the tabs of the group', () => {
  const kept = (page: Page) => onFiltered(page, 'billing-sink', 'orders');

  test('each tab keeps the topic in the address and shows its part; Retard is reached again by click', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('group-lag-card')).toBeVisible({ timeout: 90_000 });
    await kept(page);
    await page.getByTestId('group-view-members').click();
    await expect(page.getByTestId('group-members-verdict')).toBeVisible({ timeout: 30_000 });
    await kept(page);
    await page.getByTestId('group-view-activity').click();
    await page.getByTestId('group-rebalances-view-table').click();
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible({ timeout: 30_000 });
    await kept(page);
    await page.getByTestId('group-view-topics').click();
    await expect(page.getByTestId('group-lag-card')).toBeVisible({ timeout: 30_000 });
    await kept(page);
  });

  test('the views of Retard, the time, the retention and the flow are reached by click, and removing the filter alone leaves the topic', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('group-lag-card')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-form-table').click();
    await expect(partitionRow(page, 19)).toBeVisible({ timeout: 30_000 });
    await partitionRow(page, 19).click();
    // The retention of the partition is told in its detail.
    await expect(page.getByTestId('group-part-sheet-purge')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-view-flow').click();
    await expect(page.getByTestId('group-activity')).toBeVisible({ timeout: 30_000 });
    await kept(page);
    await page.getByTestId('group-view-description').click();
    await expect(page.getByTestId('group-sankey')).toBeVisible({ timeout: 30_000 });
    await kept(page);
    await page.getByTestId('group-view-topics').click();
    await page.getByTestId('group-form-map').click();
    await expect(page.getByTestId('group-lag-card')).toBeVisible({ timeout: 30_000 });
    await kept(page);
    const field = page.getByTestId('group-lag-filter').or(page.getByTestId('group-filter-topic'));
    await expect(field).toHaveValue('orders');
    await field.fill('');
    await expect(page).toHaveURL((u) => u.pathname === '/c/gestes/g/billing-sink' && !u.searchParams.has('q'));
  });
});

// v34 C3b.15 and C3b.16: what a gesture reaches under a topic open (the crossing in the page of the group), and when it is shut.
// The gestures played for real are played on a group that the test makes (empty, with positions on two topics of the preset gestes).
async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', { data: { name: `croisement v34 ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  return (await r.json()).token;
}
/** The path (with its ?plan=) that the link of a tool of the assistant points to. */
async function assistantPlan(page: Page, bearer: string, name: string, args: Record<string, unknown>) {
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'gestes', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  expect(res.isError ?? false, res.content[0].text).toBe(false);
  const url = new URL(JSON.parse(res.content[0].text).link);
  return url.pathname + url.search;
}
/** The positions of a group as the API reads them: `topic/partition` and the commit. */
async function commits(page: Page, group: string): Promise<Record<string, number>> {
  return page.evaluate(async (g) => {
    const r = await fetch(`/api/v1/clusters/gestes/groups/${g}?limit=5000`);
    const d = (await r.json()) as { positions?: { topic: string; partition: number; commit?: number }[] };
    return Object.fromEntries((d.positions ?? []).filter((p) => p.commit !== undefined).map((p) => [`${p.topic}/${p.partition}`, p.commit as number]));
  }, group);
}
/** An empty group of its own, with a position on two partitions of each of two topics: the gestures played on it touch nothing else. */
async function ownGroup(page: Page, tag: string): Promise<string> {
  const name = `scope-${tag}-${Date.now()}`;
  const positions = [
    { topic: 'orders', partition: 0, offset: 3 },
    { topic: 'orders', partition: 1, offset: 4 },
    { topic: 'orders.retry', partition: 0, offset: 5 },
    { topic: 'orders.retry', partition: 1, offset: 6 },
  ];
  await act(page, { kind: 'offsets.reset', group: name, fresh: true, topics: ['orders', 'orders.retry'], to: 'positions', positions }, 'gestes');
  await expect.poll(async () => Object.keys(await commits(page, name)).length, { timeout: 60_000 }).toBe(4);
  return name;
}
const planRows = (page: Page) => page.getByTestId('plan-table-row');
const topicsOfRows = async (page: Page) => [...new Set(await planRows(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-topic'))))];
const barTestids = (page: Page, prefix: string) => page.locator(`[data-testid^="${prefix}"]`);

test.describe('portée des plans sous un topic ouvert', () => {
  test.setTimeout(150_000);

  test('(a) a reset prepared for one topic opens on the crossing with that topic only, and running it leaves the other topic of the group where it was', async ({ page }) => {
    const group = await ownGroup(page, 'a');
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_offsets_reset', { group, to: 'latest', topics: ['orders'] });
    const before = await commits(page, group);
    await page.goto(path.replace(`/g/${group}`, `/g/${group}/t/orders`));
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset', { timeout: 60_000 });
    // The form offers the topics of the group; only the one of the plan is taken.
    await expect(page.getByTestId('offsets-topics').locator('[aria-pressed="true"]')).toHaveText(['orders']);
    await expect(page).not.toHaveURL(/plan=/);
    await expect.poll(() => topicsOfRows(page)).toEqual(['orders']);
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-done')).toBeVisible({ timeout: 60_000 });
    const after = await commits(page, group);
    expect(after['orders/0']).not.toBe(before['orders/0']);
    expect(after['orders.retry/0']).toBe(before['orders.retry/0']);
    expect(after['orders.retry/1']).toBe(before['orders.retry/1']);
  });

  test('(b) a plan to reset the whole group, opened on a crossing, covers that topic only', async ({ page }) => {
    const group = await ownGroup(page, 'b');
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_offsets_reset', { group, to: 'earliest' });
    const sent = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
    await page.goto(path.replace(`/g/${group}`, `/g/${group}/t/orders`));
    const body = (await sent).postDataJSON() as { kind: string; topics?: string[] };
    expect(body.kind).toBe('offsets.reset');
    expect(body.topics).toEqual(['orders']);
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset', { timeout: 60_000 });
    await expect.poll(() => topicsOfRows(page)).toEqual(['orders']);
  });

  test('(c) a plan that names another topic than the filter opens the form of that topic only', async ({ page }) => {
    const group = await ownGroup(page, 'c');
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_offsets_reset', { group, to: 'earliest', topics: ['orders.retry'] });
    await page.goto(path.replace(`/g/${group}`, `/g/${group}/t/orders`));
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset', { timeout: 90_000 });
    await expect(page.getByTestId('offsets-topics').locator('[aria-pressed="true"]')).toHaveText(['orders.retry']);
    await expect.poll(() => topicsOfRows(page)).toEqual(['orders.retry']);
    await expect(page).not.toHaveURL(/plan=/);
  });

  test('(d) a jump prepared on the group opens its panel on the page of the group, and names its partition and topic', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_skip', { group: 'billing-sink', topic: 'orders', partitions: [19], count: 1 });
    await page.goto(path);
    await expect(page.getByTestId('skip-where')).toContainText('Partition 19', { timeout: 90_000 });
    await expect(page.getByTestId('skip-where')).toContainText('orders');
    await expect(page).toHaveURL((u) => u.pathname === '/c/gestes/g/billing-sink');
    await expect(page).not.toHaveURL(/plan=/);
  });

  test('(e) under the filter of a topic, the reset of the bar keeps to that topic and its purge is in the detail; without filter, the whole group', async ({ page }) => {
    const group = await ownGroup(page, 'e');
    await page.goto(crossingUrl('gestes', group, 'orders'));
    await onFiltered(page, group, 'orders');
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await page.getByTestId('group-action-reset').click({ timeout: 90_000 });
    await page.getByTestId('offsets-to-earliest').click();
    const sent = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
    await page.getByTestId('action-preview-button').click();
    expect(((await sent).postDataJSON() as { topics?: string[] }).topics).toEqual(['orders']);
    await expect.poll(() => topicsOfRows(page)).toEqual(['orders']);
    // The purge up to the position of the group is offered by the topic, in Activity.
    await page.goto(`/c/gestes/g/${group}?q=orders&lu=topic%3Aorders`);
    await page.getByTestId('group-topic-purge').click({ timeout: 90_000 });
    await expect(page).toHaveURL((u) => u.pathname === '/c/gestes/t/orders');
    await expect(page.getByTestId('purge-group-frozen')).toContainText(group);
  });
  test('(f) a plan to delete the group, at the former address of a topic, opens its panel on the page of the group', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_deletion', { group: 'orders-archive' });
    await page.goto(path.replace('/g/orders-archive', '/g/orders-archive/t/orders'));
    await expect(page.getByTestId('group-delete-preview')).toBeVisible({ timeout: 90_000 });
    await onFiltered(page, 'orders-archive', 'orders');
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
  });
});

test.describe('fermetures sous un topic ouvert', () => {
  test.setTimeout(150_000);

  test('?skip=p and ?skip=p,q open their panel and leave the address', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'partitions', { skip: '19' }));
    await expect(page.getByTestId('skip-where')).toContainText('Partition 19', { timeout: 90_000 });
    await expect(page).not.toHaveURL(/skip=/);
    await page.goto(crossingUrl('gestes', 'history-sink', 'orders.history', 'partitions', { skip: '41,133' }));
    await expect(page.getByTestId('skipmany-partitions')).toHaveText('41, 133', { timeout: 90_000 });
    await expect(page).not.toHaveURL(/skip=/);
  });

  test('a reset from the detail of a partition lists that partition only', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'partitions'));
    await partitionRow(page, 19).click({ timeout: 90_000 });
    const asked = page.waitForRequest((r) => r.url().includes('/actions/plan') && r.postDataJSON()?.only !== undefined);
    await page.getByTestId('group-part-sheet-reset').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    expect((await asked).postDataJSON()).toMatchObject({ kind: 'offsets.reset', group: 'billing-sink', topics: ['orders'], only: [19] });
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect.poll(() => planRows(page).count()).toBe(1);
    await expect(planRows(page).first()).toHaveAttribute('data-partition', '19');
  });

  test('a reader: the gestures of a partition are shut and say the role that is missing, the bar has none', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'partitions'));
    await partitionRow(page, 19).click({ timeout: 90_000 });
    for (const id of ['group-part-sheet-skip', 'group-part-sheet-reset']) {
      await expect(page.getByTestId(id)).toHaveAttribute('aria-disabled', 'true');
      await expect(page.getByTestId(id)).toHaveAttribute('aria-description', /rôle d’opérateur/);
    }
    await expect(page.getByTestId('group-part-sheet-who')).toBeVisible();
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
  });

  test('a cluster whose gestures are shut has an empty bar', async ({ page }) => {
    await page.goto(crossingUrl('banc', 'billing', 'orders'));
    await expect(page.getByTestId('group-lag-card')).toBeVisible({ timeout: 90_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
    await expect(page.getByTestId('actions-past')).toHaveCount(0);
  });

  test('a past date: the bar says it once and offers nothing, and ?skip= opens nothing', async ({ page }) => {
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'partitions', { at: String(at), skip: '19' }));
    await expect(page.getByTestId('actions-past')).toHaveCount(1, { timeout: 90_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
    await expect(page).not.toHaveURL(/skip=/);
    await expect(page.getByTestId('skip-where')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a past date: a plan of the assistant opens no form of writing', async ({ page }) => {
    const group = await ownGroup(page, 'past');
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_offsets_reset', { group, to: 'earliest', topics: ['orders'] });
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    const read = page.waitForResponse((r) => r.url().includes('/assistant/plans/'));
    await page.goto(`${path.replace(`/g/${group}`, `/g/${group}/t/orders`)}&at=${at}`);
    await read;
    await expect(page.getByTestId('actions-past')).toHaveCount(1, { timeout: 90_000 });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  });

  test('a past date, on the group: a plan to delete it opens no panel and leaves the address', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_deletion', { group: 'orders-archive' });
    const at = (await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at;
    const read = page.waitForResponse((r) => r.url().includes('/assistant/plans/'));
    await page.goto(`${path}&at=${at}`);
    await read;
    await expect(page.getByTestId('actions-past')).toHaveCount(1, { timeout: 90_000 });
    await expect(page).not.toHaveURL(/plan=/);
    await expect(page.getByTestId('group-delete-preview')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  });
});

// v34 C3b.27a: the bar of the block follows the block (views without it, unknown topic), and the plans under a shut gesture.
test.describe('barre du croisement et plans fermés', () => {
  test.setTimeout(150_000);
  const pastAt = async (page: Page) => String((await (await page.request.get('/api/v1/clusters/gestes/summary')).json()).at);

  test('under Settings with a topic filtered, the bar has no entry of the topic, whichever way it is reached', async ({ page }) => {
    await page.goto('/c/gestes/g/billing-sink/t/orders?view=access');
    await expect(page.getByTestId('group-view-access')).toHaveAttribute('aria-current', 'page', { timeout: 90_000 });
    await expect(page.getByTestId('group-view-topics')).toBeVisible();
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('group-action-reset')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-view-access').click();
    await expect(page.getByTestId('group-view-access')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await onFiltered(page, 'billing-sink', 'orders');
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
  });

  test('a past date, reached on Settings from Retard: the date is said and no gesture is live', async ({ page }) => {
    const at = await pastAt(page);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', undefined, { at }));
    await expect(page.getByTestId('actions-past')).toHaveCount(1, { timeout: 90_000 });
    await page.getByTestId('group-view-access').click();
    await expect(page.getByTestId('group-view-access')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await expect(page.getByTestId('actions-past')).toHaveCount(1);
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
  });

  test('the Activity tab keeps the filter of the topic and the bar of the group, live and at a past date', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('group-action-reset')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-view-flow').click();
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await onFiltered(page, 'billing-sink', 'orders');
    await expect(page.getByTestId('group-action-reset')).toBeVisible();
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    const at = await pastAt(page);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', undefined, { at }));
    await expect(page.getByTestId('actions-past')).toHaveCount(1, { timeout: 90_000 });
    await page.getByTestId('group-view-flow').click();
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await expect(page.getByTestId('actions-past')).toHaveCount(1);
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
  });

  test('a topic that the group does not read: the notice says so, the filter can be removed, and no entry of the topic', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'zzz-absent'));
    await expect(page.getByTestId('group-lag-nothing')).toContainText('zzz-absent', { timeout: 90_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await page.getByTestId('group-filter-topic-clear').click();
    await expect(page).toHaveURL((u) => !u.searchParams.has('q'));
    await expect(page.getByTestId('group-lag-nothing')).toHaveCount(0);
  });

  test('a past date, on the group: a plan to jump opens no form and gives the address no topic', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_skip', { group: 'billing-sink', topic: 'orders', partitions: [19], count: 1 });
    const at = await pastAt(page);
    const read = page.waitForResponse((r) => r.url().includes('/assistant/plans/'));
    await page.goto(`${path}&at=${at}`);
    await read;
    await expect(page.getByTestId('actions-past')).toHaveCount(1, { timeout: 90_000 });
    await expect(page).not.toHaveURL(/plan=/);
    expect(new URL(page.url()).pathname).toBe('/c/gestes/g/billing-sink');
    await expect(page.getByTestId('skip-where')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  });
});
