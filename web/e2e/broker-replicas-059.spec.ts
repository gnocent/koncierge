import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The tab Replicas of a broker (v59): the drawing, the table and the detail in the column on the right. The broker is read once from the cluster,
// then served with what each case needs: no clock, no delay, no order between the cases.
const DATE = 1_700_000_000_000;

type Json = Record<string, unknown>;
type Row = Json & { id: number };

const leader = (id: number, size: number, more: Json = {}): Row => ({ id, role: 'leader', leader: 1, others: [2, 3], left: 2, next: 2, size, ...more });
const follower = (id: number, size: number, more: Json = {}): Row => ({ id, role: 'follower', leader: 2, others: [2, 3], left: 2, size, ...more });
const topic = (name: string, replicas: Row[]) => ({ topic: name, family: name, min_isr: 1, replicas });

/** The sums the server would say of these topics. */
function summaryOf(topics: ReturnType<typeof topic>[]) {
  const all = topics.flatMap((t) => t.replicas);
  const n = (test: (r: Row) => unknown) => all.filter(test).length;
  return {
    replicas: all.length,
    topics: topics.length,
    leaders: n((r) => r.role === 'leader'),
    copies: n((r) => r.role !== 'leader'),
    late: n((r) => r.role === 'out_of_isr'),
    moving: n((r) => r.moving),
    bytes: all.reduce((a, r) => a + (r.size as number), 0),
    bytes_unknown: 0,
    stays: all.length,
    closed: 0,
    offline: 0,
    closed_now: 0,
    offline_now: 0,
  };
}

const THREE = [topic('orders', [leader(0, 4096), follower(1, 2048, { moving: true })]), topic('audit', [follower(0, 1024, { role: 'out_of_isr', out_since: DATE })])];

/** Serves the replicas of the broker 1 of `cluster` with these topics; `change` and `broker` alter the answer and the broker itself. */
async function serve(page: Page, topics: ReturnType<typeof topic>[] = THREE, change: Json = {}, broker: Json = {}, cluster = 'demote') {
  const root = `/api/v1/clusters/${cluster}/brokers/1`;
  const [one, held] = [await page.request.get(root), await page.request.get(`${root}/replicas`)];
  expect(one.ok() && held.ok()).toBe(true);
  const base = (await one.json()) as Json;
  const { advice: _a, whole: _w, ...real } = (await held.json()) as Json;
  await page.route(`**${root}*`, (r) => r.fulfill({ json: { ...base, ...broker } }));
  await page.route(new RegExp(`${root}/replicas(\\?.*)?$`), (r) => r.fulfill({ json: { ...real, state: 'up', summary: summaryOf(topics), topics, ...change } }));
}

test.describe('the replicas of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });

  test('the topics are ranked by size, sorted by a column of the table, and the replicas exported as read', async ({ page }) => {
    const one = (name: string, bytes: number, growth: number) => topic(name, [leader(0, bytes, { growth })]);
    await serve(page, [one('orders', 3000, 5), one('clicks', 9000, -20), one('audit', 1000, 40)], {}, {}, 'agents');
    // The old address of the ranking opens the table.
    await page.goto('/c/agents/b/1?tab=replicas&view=rank');
    await expect(page).toHaveURL(/as=table/);
    const lines = page.locator('[data-testid^="broker-replicas-line-"]');
    const topicsOf = () => lines.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('broker-replicas-line-', '')).filter((n) => !n.includes('/')));
    await expect.poll(topicsOf).toEqual(['clicks', 'orders', 'audit']);
    const table = page.getByTestId('broker-replicas-lines');
    // The growth is sorted by how much changed, whatever the sign.
    await table.getByTestId('sort-growth').click();
    await expect.poll(topicsOf).toEqual(['audit', 'clicks', 'orders']);
    await table.getByTestId('sort-growth').click();
    await expect.poll(topicsOf).toEqual(['orders', 'clicks', 'audit']);
    await table.getByTestId('sort-name').click();
    await expect.poll(topicsOf).toEqual(['audit', 'clicks', 'orders']);
    await page.getByTestId('export-button').click();
    const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    expect(file.suggestedFilename()).toMatch(/^koncierge-agents-broker-1-replicas-.*\.csv$/);
    const text = await (await import('node:fs/promises')).readFile((await file.path()) as string, 'utf8');
    expect(text).toContain('topic,partition,role,leader,bytes,growth_bytes,rate');
    expect(text).toContain('clicks,0,leader,1,9000,-20');
  });

  test('a topic shown alone is named by the export, asked whole over time, and leads to its consumer groups', async ({ page }) => {
    await serve(page, THREE, {}, {}, 'agents');
    await page.goto('/c/agents/b/1?tab=replicas&as=table&q=ord&topic=orders&lu=topic:orders');
    await expect(page.getByTestId('broker-replicas-topic-groups')).toHaveAttribute('href', /\/c\/agents\/org\?.*tab=groups.*topic=orders/);
    await page.getByTestId('export-button').click();
    const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    const text = await (await import('node:fs/promises')).readFile((await file.path()) as string, 'utf8');
    expect(text.split('\n')[1]).toContain('"topic":"orders"');
    const asked = page.waitForRequest((r) => r.url().includes('/replicas/time'));
    await page.goto('/c/agents/b/1?tab=replicas&as=time&q=ord&topic=orders');
    expect(new URL((await asked).url()).searchParams.get('q')).toBe('orders');
  });

  test('a tile and a topic line open their detail on the right, in the address; another pane leaves it behind', async ({ page }) => {
    await serve(page);
    await page.goto('/c/demote/b/1?tab=replicas');
    const detail = page.getByTestId('broker-replicas-detail');
    // Without a choice the screen takes what lags.
    await expect(detail).toContainText('p0, copie');
    await expect(detail).toContainText('audit');
    await expect(detail).toContainText('hors ISR');
    const tile = page.getByRole('button', { name: /^orders p1, / });
    await tile.click();
    await expect(page).toHaveURL(/lu=partition(%3A|:)orders(%2F|\/)1/);
    await expect(tile).toHaveAttribute('aria-pressed', 'true');
    await expect(detail).toContainText('p1, copie');
    await expect(detail).toContainText('orders');
    await expect(detail).toContainText('Prise au');
    await expect(detail).toContainText('en déplacement');
    // The shortcuts keep the way back through this broker.
    const part = detail.getByTestId('broker-replicas-partition');
    await expect(part).toHaveAttribute('href', /\/t\/orders\?.*broker=1/);
    await expect(part).toHaveAttribute('href', /tab=partitions/);
    await expect(part).toHaveAttribute('href', /partition=1/);
    await page.getByTestId('broker-replicas-as-table').click();
    await page.getByTestId('broker-replicas-line-orders').click();
    await expect(page).toHaveURL(/lu=topic(%3A|:)orders/);
    const figure = (label: string) => detail.locator('dt', { hasText: label }).locator('+ dd');
    await expect(figure('Réplicas')).toHaveText('2');
    await expect(figure('Pèse')).toContainText('6');
    await expect(detail.getByRole('link', { name: 'Topic' })).toHaveAttribute('href', /\/t\/orders\?broker=1$/);
    await page.getByTestId('broker-tab-health').click();
    await expect(page).not.toHaveURL(/lu=/);
    await expect(detail).toHaveCount(0);
  });

  test('the table opens the same detail; an address with a topic the broker does not hold says so', async ({ page }) => {
    await serve(page);
    await page.goto('/c/demote/b/1?tab=replicas&as=table');
    await page.getByTestId('broker-replicas-line-audit').click();
    const detail = page.getByTestId('broker-replicas-detail');
    await expect(detail.locator('h4')).toContainText('audit');
    await page.goto('/c/demote/b/1?tab=replicas&rep=nowhere');
    await expect(page).toHaveURL(/lu=topic(%3A|:)nowhere/);
    await expect(detail).toContainText('Ce broker ne le porte pas.');
  });

  test('a broker that does not exist says so, with no indicator and no view', async ({ page }) => {
    await page.goto('/c/demote/b/9999?tab=replicas');
    await expect(page.getByTestId('broker-unknown')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-indicators')).toHaveCount(0);
    await expect(page.getByTestId('broker-replicas-as-draw')).toHaveCount(0);
  });

  test('a broker lost at the date says it, draws nothing, and keeps the date', async ({ page }) => {
    await serve(page, [], { state: 'lost', since: DATE, at: DATE, live: false }, { lost: true });
    await page.goto(`/c/demote/b/1?tab=replicas&at=${DATE}`);
    await expect(page.getByTestId('side-todo')).toContainText('Ce broker est perdu');
    await expect(page.getByTestId('broker-replicas-none')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-card').locator('[role="button"]')).toHaveCount(0);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`at=${DATE}`));
  });

  test('a broker lost now, that holds nothing, is not offered replicas', async ({ page }) => {
    await serve(page, [], { state: 'lost', since: DATE }, { lost: true });
    await page.goto('/c/demote/b/1?tab=replicas');
    await expect(page.getByTestId('broker-replicas-none')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-give')).toHaveCount(0);
  });

  test('a silent broker says since when and which values these are, and the figures stay shown', async ({ page }) => {
    await serve(page, THREE, { state: 'mute', since: DATE }, { stale_since: DATE, values_at: DATE - 60_000 });
    await page.goto('/c/demote/b/1?tab=replicas');
    const verdict = page.getByTestId('broker-replicas-indicators-verdict');
    await expect(verdict).toContainText('Muet depuis');
    await expect(verdict).toContainText(/valeurs du \d\d\/\d\d à \d\d:\d\d/);
    await expect(verdict).not.toContainText('Absent');
    await expect(page.getByTestId('broker-replicas-total')).toBeVisible();
    await expect(page.getByRole('button', { name: /^orders p0, / })).toBeVisible();
  });

  test('4,000 replicas are all counted, told by family, with nothing left out', async ({ page }) => {
    const many = Array.from({ length: 40 }, (_, t) => topic(`t${t}`, Array.from({ length: 100 }, (_, p) => follower(p, 1024))));
    await serve(page, many);
    await page.goto('/c/demote/b/1?tab=replicas');
    await expect(page.getByTestId('broker-replicas-total')).toContainText(/4\s000/);
    const card = page.getByTestId('broker-replicas-card');
    await expect(card.getByRole('button', { name: /^t0, / })).toBeVisible();
    await page.getByTestId('broker-replicas-as-table').click();
    await expect(card).toContainText(/4\s000 réplicas/);
  });

  test('a date in the past marks the deduced sizes, shuts the move and keeps the date on the shortcuts', async ({ page }) => {
    await serve(page, THREE, { at: DATE, live: false, estimated: true });
    await page.goto(`/c/demote/b/1?tab=replicas&at=${DATE}&lu=partition:orders/0`);
    const detail = page.getByTestId('broker-replicas-detail');
    await expect(detail).toContainText('≈');
    await expect(page.getByTestId('broker-replicas-total')).toBeVisible();
    await expect(detail.getByTestId('broker-replicas-partition')).toHaveAttribute('href', new RegExp(`at=${DATE}`));
    await expect(detail.getByTestId('broker-replicas-move')).toBeDisabled();
    await expect(detail.getByRole('link', { name: 'Alerter' })).toHaveCount(0);
    await expect(page.getByTestId('actions-past')).toBeVisible();
  });

  test('the ways out of the detail are in sight, without a menu to open, and answer the keyboard', async ({ page }) => {
    await serve(page);
    await page.goto('/c/demote/b/1?tab=replicas&lu=partition:orders/0');
    const link = page.getByTestId('broker-replicas-detail').getByTestId('broker-replicas-partition');
    await expect(link).toBeVisible();
    await link.focus();
    await expect(link).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/t\/orders\?.*tab=partitions/);
  });
});
