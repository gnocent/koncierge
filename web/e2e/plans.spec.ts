import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';

// The plans of the assistant: prepared through MCP, opened on the page of
// their object, the form filled with its preview, confirmed by the person.

async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', {
    data: { name: `plans ${Date.now()}` },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  return (await r.json()).token;
}

async function plan(page: Page, bearer: string, name: string, args: Record<string, unknown>) {
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'atelier', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  expect(res.isError ?? false, res.content[0].text).toBe(false);
  const out = JSON.parse(res.content[0].text);
  const url = new URL(out.link);
  return { out, path: url.pathname + url.search };
}

test.describe('plans of the assistant', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
    await login(page);
  });

  test('a reassignment opens filled on its topic, with its preview', async ({ page }) => {
    const bearer = await token(page);
    // Two partitions that broker 1 holds, and one it does not take part in.
    const topic = await (await page.request.get('/api/v1/clusters/atelier/topics/orders')).json();
    const held: number[] = topic.partitions.filter((p: { replicas: number[] }) => p.replicas.includes(1)).map((p: { id: number }) => p.id);
    const kept = topic.partitions.map((p: { id: number }) => p.id).find((id: number) => !held.slice(0, 2).includes(id));
    const { path } = await plan(page, bearer, 'plan_move', { topic: 'orders', from: [1], partitions: held.slice(0, 2), rate_mib: 20 });
    expect(path).toMatch(/^\/c\/atelier\/t\/orders\?plan=/);
    await page.goto(path);
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await expect(page.getByTestId('placement-help')).toBeVisible();
    for (const id of held.slice(0, 2)) await expect(page.getByTestId(`action-parts-${id}`)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId(`action-parts-${kept}`)).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('from-broker-1')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'placement.move');
    // The plan leaves the address once opened.
    await expect(page).toHaveURL(/\/c\/atelier\/t\/orders(\?tab=partitions)?$/);
  });

  test('a reassignment of two topics opens on the first, with the second beside it and the partitions named', async ({ page }) => {
    const bearer = await token(page);
    const read = async (name: string): Promise<{ id: number; replicas: number[] }[]> => (await (await page.request.get(`/api/v1/clusters/atelier/topics/${name}`)).json()).partitions;
    const [pay, ord] = [await read('payments'), await read('orders')];
    // A broker that holds a partition of each, and one partition of each that it holds, of the others left out.
    let broker = 0;
    for (const x of pay) for (const id of x.replicas) if (!broker && ord.some((p) => p.replicas.includes(id))) broker = id;
    expect(broker).toBeGreaterThan(0);
    const payOn = pay.filter((p) => p.replicas.includes(broker)).map((p) => p.id);
    const ordOn = ord.filter((p) => p.replicas.includes(broker)).map((p) => p.id);
    const { out, path } = await plan(page, bearer, 'plan_move', {
      from: [broker],
      parts: [
        { topic: 'payments', partitions: payOn.slice(0, 1) },
        { topic: 'orders', partitions: ordOn.slice(0, 2) },
      ],
    });
    expect(out.target).toMatch(/payments\/\d.* orders\/\d/);
    expect(path).toMatch(/^\/c\/atelier\/t\/payments\?plan=/);
    await page.goto(path);
    await expect(page.getByTestId('parts-topic-payments')).toBeVisible();
    await expect(page.getByTestId('parts-topic-orders')).toBeVisible();
    await expect(page.getByTestId('parts-count')).toContainText(`${payOn.slice(0, 1).length + ordOn.slice(0, 2).length} partition`);
    await expect(page.getByTestId(`action-parts-${payOn[0]}`)).toHaveAttribute('aria-pressed', 'true');
    for (const id of ordOn.slice(0, 2)) await expect(page.getByTestId(`parts-orders-${id}`)).toHaveAttribute('aria-pressed', 'true');
    const leftOut = ord.find((p) => !ordOn.slice(0, 2).includes(p.id))!;
    await expect(page.getByTestId(`parts-orders-${leftOut.id}`)).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId(`from-broker-${broker}`)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'placement.move');
    await expect(page).toHaveURL(/\/c\/atelier\/t\/payments(\?tab=partitions)?$/);
  });

  test('a reset opens filled on its group', async ({ page }) => {
    const bearer = await token(page);
    const { out, path } = await plan(page, bearer, 'plan_offsets_reset', { group: 'analytics', to: 'earliest' });
    expect(out.positions_changed).toBeGreaterThan(0);
    await page.goto(path);
    await expect(page.getByTestId('offsets-to-earliest')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
  });

  test('a rebalance and a drain open filled, in their order and on their broker', async ({ page }) => {
    const bearer = await token(page);
    let { path } = await plan(page, bearer, 'plan_rebalance', { criteria: [{ name: 'replicas', tolerance_pct: 5 }, { name: 'leaders' }] });
    expect(path).toMatch(/^\/c\/atelier\?plan=/);
    await page.goto(path);
    await expect(page.getByTestId('criteria-replicas')).toHaveAttribute('data-rank', '1');
    await expect(page.getByTestId('criteria-leaders')).toHaveAttribute('data-rank', '2');
    await expect(page.getByTestId('criteria-disk')).toHaveAttribute('data-on', 'false');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'placement.rebalance');

    ({ path } = await plan(page, bearer, 'plan_move', { broker: 2, drain: true }));
    expect(path).toMatch(/^\/c\/atelier\/b\/2\?plan=/);
    await page.goto(path);
    await expect(page.getByTestId('placement-help')).toContainText('l’arrêter reste à vous');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'placement.drain');
  });

  test('a reset prepared by the assistant is confirmed by the person, on the partitions it named', async ({ page }) => {
    const bearer = await token(page);
    // A group of its own, standing where analytics stopped.
    const group = `assistant-${Date.now()}`;
    await act(page, { kind: 'offsets.align', group, source: 'analytics' });
    const positions = async () =>
      Object.fromEntries(
        ((await (await page.request.get(`/api/v1/clusters/atelier/groups/${group}`)).json()).positions ?? []).map((p: { partition: number; commit: number }) => [
          p.partition,
          p.commit,
        ]),
      );
    const before = await positions();
    const { path } = await plan(page, bearer, 'plan_offsets_reset', { group, to: 'earliest', topics: ['orders'], partitions: [0, 1] });
    // Nothing ran yet.
    expect(await positions()).toEqual(before);
    await page.goto(path);
    await expect(page.getByTestId('offsets-to-earliest')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
    // Moving back is the person's to allow, as without the assistant.
    await expect(page.getByTestId('action-blocker-offsets_backward')).toBeVisible();
    await page.getByTestId('action-force').check();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect.poll(async () => (await positions())[0]).not.toBe(before[0]);
    const after = await positions();
    expect(after[1]).not.toBe(before[1]);
    expect(after[2]).toBe(before[2]);
  });

  test('a plan is its author’s', async ({ page, browser }) => {
    const bearer = await token(page);
    const { path } = await plan(page, bearer, 'plan_leaders', {});
    const other = await browser.newPage();
    await login(other, 'lecteur');
    const id = new URLSearchParams(path.split('?')[1]).get('plan');
    expect((await other.request.get(`/api/v1/assistant/plans/${id}`)).status()).toBe(404);
    await other.close();
  });
});
