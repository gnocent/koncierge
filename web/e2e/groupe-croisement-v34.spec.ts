import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { crossingUrl, crossingTab, expectCrossingView } from './conso-helpers';

// v34 C3b.8: the holders of a topic are cards (client id, machine, partitions held). No clock, no fixed wait, no order of the cards.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the holders of the crossing are cards: client id with its bubble, machine, partitions held', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto(crossingUrl('banc', 'billing', 'orders'));
  await crossingTab(page, 'members');
  const cards = page.getByTestId('crossing-members').getByTestId('crossing-holder');
  await expect(cards).toHaveCount(2, { timeout: 30_000 });
  for (const card of await cards.all()) {
    const id = card.locator('b');
    const name = (await id.textContent())!.trim();
    expect(name.length).toBeGreaterThan(0);
    await expect(id).toHaveAttribute('title', name);
    await expect(card).toContainText('Machine');
    await expect(card).toContainText(/\d+ partitions?/);
  }
});

// v34 C3b.17: a topic open keeps its place under every tab of the pane; the places of the block are reached by click. No clock, no order of the cases.
test.describe('the block of a topic under the tabs of the group', () => {
  const at = () => '/c/gestes/g/billing-sink/t/orders';
  const onTopic = (page: import('@playwright/test').Page) => expect(page).toHaveURL((u) => u.pathname === at());

  test('each tab keeps the topic in the address and shows its part; Retard is reached again by click', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-view-members').click();
    await onTopic(page);
    await expect(page).toHaveURL((u) => u.searchParams.get('view') === 'members');
    await expect(page.getByTestId('crossing-members')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-view-activity').click();
    await onTopic(page);
    await expect(page).toHaveURL((u) => u.searchParams.get('view') === 'activity');
    await expect(page.getByTestId('group-rebalance-list')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-view-topics').click();
    await onTopic(page);
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 30_000 });
  });

  test('the four views of Retard and the flow are reached by click, and the trail alone leaves the topic', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
    await crossingTab(page, 'partitions');
    await expectCrossingView(page, 'partitions');
    await expect(page.getByTestId('crossing-partition').first()).toBeVisible({ timeout: 30_000 });
    await crossingTab(page, 'timeline');
    await expect(page.getByTestId('crossing-timeline')).toBeVisible({ timeout: 30_000 });
    await crossingTab(page, 'retention');
    await expect(page).toHaveURL((u) => u.searchParams.get('sub') === 'retention');
    await crossingTab(page, 'flow');
    await expectCrossingView(page, 'flow');
    await expect(page.getByTestId('crossing-flow-view')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('crossing-sub-tiles').click();
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 30_000 });
    await onTopic(page);
    await page.getByTestId('crossing-group').click();
    await expect(page).toHaveURL((u) => u.pathname === '/c/gestes/g/billing-sink');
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
    await expect(page.getByTestId('offsets-topics')).toHaveCount(0);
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

  test('(c) a plan that names another topic opens no form under this one, and stays in the address', async ({ page }) => {
    const group = await ownGroup(page, 'c');
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_offsets_reset', { group, to: 'earliest', topics: ['orders.retry'] });
    const asked: string[] = [];
    page.on('request', (r) => r.url().includes('/clusters/gestes/actions/plan') && asked.push(r.url()));
    const read = page.waitForResponse((r) => r.url().includes('/assistant/plans/'));
    await page.goto(path.replace(`/g/${group}`, `/g/${group}/t/orders`));
    await read;
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    await expect(page.getByTestId('offsets-topics')).toHaveCount(0);
    expect(asked).toEqual([]);
    expect(new URL(page.url()).searchParams.get('plan')).not.toBeNull();
  });

  test('(d) a jump prepared on the group arrives on the crossing of its topic, by one navigation, and the address stays', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_skip', { group: 'billing-sink', topic: 'orders', partitions: [19], count: 1 });
    const places: string[] = [];
    page.on('framenavigated', (f) => f === page.mainFrame() && places.push(new URL(f.url()).pathname));
    await page.goto(path);
    await expect(page.getByTestId('skip-where')).toContainText('Partition 19', { timeout: 90_000 });
    const group = '/c/gestes/g/billing-sink';
    const crossing = `${group}/t/orders`;
    const trail = places.filter((p, i) => p !== places[i - 1]);
    expect(trail[trail.length - 1]).toBe(crossing);
    expect(trail.filter((p) => p === crossing)).toHaveLength(1);
    expect(trail.indexOf(group)).toBeLessThan(trail.indexOf(crossing));
    expect(trail.lastIndexOf(group)).toBeLessThan(trail.indexOf(crossing));
    await expect(page).not.toHaveURL(/plan=/);
  });

  test('(e) the bar of a crossing has the gestures of the topic only, the bar of the group those of the group only', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'orders-archive', 'orders'));
    await expect(page.getByTestId('crossing-action-reset')).toBeVisible({ timeout: 90_000 });
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
    await page.goto('/c/gestes/g/orders-archive');
    await expect(page.getByTestId('group-action-reset')).toBeVisible({ timeout: 90_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
  });
  test('(f) from the crossing to the group by the trail, a plan to delete the group opens its panel', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_deletion', { group: 'orders-archive' });
    const read = page.waitForResponse((r) => r.url().includes('/assistant/plans/'));
    await page.goto(path.replace('/g/orders-archive', '/g/orders-archive/t/orders'));
    await read;
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('group-delete-preview')).toHaveCount(0);
    await page.getByTestId('crossing-group').click();
    await expect(page).toHaveURL((u) => u.pathname === '/c/gestes/g/orders-archive');
    await expect(page.getByTestId('group-delete-preview')).toBeVisible({ timeout: 60_000 });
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

  test('a reset from the row of a partition lists that partition only', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'partitions'));
    const first = page.getByTestId('crossing-partition').first();
    await expect(first).toHaveAttribute('data-partition', '19', { timeout: 90_000 });
    const asked = page.waitForRequest((r) => r.url().includes('/actions/plan') && r.postDataJSON()?.only !== undefined);
    await first.getByTestId('crossing-reset-19').click();
    await page.getByTestId('offsets-to-earliest').click();
    await page.getByTestId('action-preview-button').click();
    expect((await asked).postDataJSON()).toMatchObject({ kind: 'offsets.reset', group: 'billing-sink', topics: ['orders'], only: [19] });
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect.poll(() => planRows(page).count()).toBe(1);
    await expect(planRows(page).first()).toHaveAttribute('data-partition', '19');
  });

  test('a reader: gestures shut with the padlock, the banner says the right is missing, the bar has none', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'tiles'));
    await expect(page.getByTestId('crossing-reader-banner')).toContainText('Droit manquant', { timeout: 90_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
    await crossingTab(page, 'partitions');
    const first = page.getByTestId('crossing-partition').first();
    await expect(first.getByTestId(/crossing-skip-/)).toBeDisabled();
    await expect(first.getByTestId(/crossing-skip-/)).toHaveAttribute('data-locked', '');
  });

  test('a cluster whose gestures are shut has an empty bar', async ({ page }) => {
    await page.goto(crossingUrl('banc', 'billing', 'orders'));
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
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

  // `view=flow` with a topic is the v33 address of the flow of the crossing (the page rewrites it to Retard, sub=flow): the panes without the block are Settings, Members and Activity.
  test('the bar of a topic open has no entry of the topic under Settings, whichever way it is reached', async ({ page }) => {
    await page.goto('/c/gestes/g/billing-sink/t/orders?view=access');
    await expect(page.getByTestId('group-view-access')).toHaveAttribute('aria-current', 'page', { timeout: 90_000 });
    await expect(page.getByTestId('group-view-topics')).toBeVisible();
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('crossing-action-reset')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-view-access').click();
    await expect(page.getByTestId('group-view-access')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
    await expect(barTestids(page, 'group-action-')).toHaveCount(0);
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

  // The Summary tab of a group with a topic open shows the Summary of the group (it leaves the topic): `view=flow` with a topic would be rewritten to Retard.
  test('the Summary tab with a topic open shows the Summary of the group, live and at a past date', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders'));
    await expect(page.getByTestId('crossing-action-reset')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-view-flow').click();
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page', { timeout: 30_000 });
    await expect(page).toHaveURL((u) => u.pathname === '/c/gestes/g/billing-sink');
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

  test('a topic that the group does not read: the notice, and no entry of the bar', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'zzz-absent'));
    await expect(page.getByTestId('crossing-unknown')).toBeVisible({ timeout: 90_000 });
    await expect(barTestids(page, 'crossing-action-')).toHaveCount(0);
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
