import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { topicAct } from './donnees-helpers';
import { jobView } from './physique-helpers';

// Partitions of several topics in one job (step 5b of the v10), on `atelier`, the cluster open to actions.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';

interface Job {
  id: number;
  state: string;
}

const jobs = async (page: Page): Promise<Job[]> => (await (await page.request.get(`${url}/moves`)).json()).items ?? [];
const running = async (page: Page) => (await jobs(page)).find((j) => j.state !== 'done' && j.state !== 'cancelled');

async function post(page: Page, path: string) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`${url}/${path}`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  // A job left by a test stopped half-way would block the next ones, and the plans serve the last reading.
  const left = await running(page);
  if (left) await post(page, `moves/${left.id}/cancel`);
  await expect.poll(async () => (await running(page))?.id, { timeout: 30_000 }).toBeUndefined();
  expect((await post(page, 'refresh')).ok()).toBe(true);
});

const partitionsOf = async (page: Page, name: string): Promise<{ id: number; replicas: number[] }[]> =>
  (await (await page.request.get(`${url}/topics/${name}`)).json()).partitions;

/** A broker that holds a partition of each topic, and one partition of each that it holds. */
async function holder(page: Page, first: string, second: string) {
  const a = await partitionsOf(page, first);
  const b = await partitionsOf(page, second);
  for (const x of a) {
    for (const id of x.replicas) {
      const y = b.find((p) => p.replicas.includes(id));
      if (y) return { broker: id, first: x.id, second: y.id };
    }
  }
  throw new Error('no broker holds a partition of both topics');
}

const isPlan = (r: { url: () => string }) => r.url().endsWith('/actions/plan');

test('with one topic the form is the one of before, and a topic is added or removed with its chip', async ({ page }) => {
  await page.goto(`${base}/t/payments?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await expect(page.getByTestId('action-panel')).toContainText('Réassigner payments');
  await expect(page.getByTestId('action-parts')).toBeVisible();
  await expect(page.getByTestId('parts-topics')).toHaveCount(0);

  await page.getByTestId('parts-add').click();
  await page.getByTestId('parts-add-search').fill('orders');
  await expect(page.getByTestId('parts-add-count')).toContainText('correspond');
  // The topic of the page is not offered again.
  await expect(page.getByTestId('parts-add-payments')).toHaveCount(0);
  await page.getByTestId('parts-add-orders').click();
  await expect(page.getByTestId('action-panel')).toContainText('Déplacer des partitions');
  await expect(page.getByTestId('parts-topic-payments')).toBeVisible();
  await expect(page.getByTestId('parts-topic-orders')).toBeVisible();
  await expect(page.getByTestId('parts-orders-0')).toBeVisible();
  await expect(page.getByTestId('parts-count')).toContainText('9 partitions, 2 topics');

  await page.getByTestId('action-parts-none').click();
  await page.getByTestId('parts-orders-none').click();
  await expect(page.getByTestId('parts-count')).toContainText('0 partition, 0 topic');
  await page.getByTestId('parts-orders-all').click();
  await expect(page.getByTestId('parts-count')).toContainText('6 partitions, 1 topic');

  await page.getByTestId('parts-remove-orders').click();
  await expect(page.getByTestId('parts-topics')).toHaveCount(0);
  await expect(page.getByTestId('action-panel')).toContainText('Réassigner payments');
  await expect(page.getByTestId('action-parts')).toBeVisible();
});

test('partitions of two topics are previewed, sent as parts, and run in a single job', async ({ page }) => {
  test.setTimeout(150_000);
  const { broker, first, second } = await holder(page, 'payments', 'orders');
  const before = { payments: await partitionsOf(page, 'payments'), orders: await partitionsOf(page, 'orders') };
  const jobsBefore = (await jobs(page)).length;

  await page.goto(`${base}/t/payments?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await page.getByTestId('parts-add').click();
  await page.getByTestId('parts-add-search').fill('orders');
  await page.getByTestId('parts-add-orders').click();
  await expect(page.getByTestId('parts-count')).toContainText('9 partitions, 2 topics');
  await page.getByTestId('action-parts-none').click();
  await page.getByTestId(`action-parts-${first}`).click();
  await page.getByTestId('parts-orders-none').click();
  await page.getByTestId(`parts-orders-${second}`).click();
  await expect(page.getByTestId('parts-count')).toContainText('2 partitions, 2 topics');

  // What leaves, from which broker: the destinations are those of both topics.
  await page.getByTestId(`from-broker-${broker}`).click();
  const planned = page.waitForRequest(isPlan);
  await page.getByTestId('action-preview-button').click();
  const sent = (await planned).postDataJSON();
  expect(sent.kind).toBe('placement.move');
  expect(sent.topic).toBeUndefined();
  expect(sent.only).toBeUndefined();
  expect(sent.from).toEqual([broker]);
  expect(sent.parts).toEqual([
    { topic: 'payments', partitions: [first] },
    { topic: 'orders', partitions: [second] },
  ]);
  await expect(page.getByTestId('action-preview')).toContainText('rien n’est encore écrit');
  await expect(page.getByTestId('placement-summary')).toContainText('2 partitions à déplacer');
  await page.getByTestId('placement-moves').locator('summary').click();
  await expect(page.getByTestId('placement-move')).toHaveCount(2);
  await expect(page.getByTestId('placement-move').filter({ hasText: 'payments' })).toHaveCount(1);
  await expect(page.getByTestId('placement-move').filter({ hasText: 'orders' })).toHaveCount(1);

  await page.getByTestId('action-confirm').click();
  await expect(page).toHaveURL(/\/c\/atelier\/moves\?job=\d+/);
  await expect(page.getByTestId('action-done')).toContainText('Réassignation de partitions de 2 topics');
  await expect(page.getByTestId('move-job')).toContainText('Réassignation de partitions de 2 topics');
  await expect(page.getByTestId('move-partitions')).toContainText('sur 2');
  await jobView(page, 'items');
  await expect(page.getByTestId('move-item')).toHaveCount(2);
  // One job, followed once.
  expect((await jobs(page)).length).toBe(jobsBefore + 1);

  await expect(page.getByTestId('move-job')).toHaveAttribute('data-state', 'done', { timeout: 100_000 });
  // The oracle: the copy left the broker for the two partitions chosen, and only for them.
  await expect
    .poll(
      async () => {
        const [p, o] = [await partitionsOf(page, 'payments'), await partitionsOf(page, 'orders')];
        return !p.find((x) => x.id === first)?.replicas.includes(broker) && !o.find((x) => x.id === second)?.replicas.includes(broker);
      },
      { timeout: 40_000 },
    )
    .toBe(true);
  const after = { payments: await partitionsOf(page, 'payments'), orders: await partitionsOf(page, 'orders') };
  for (const [topic, chosen] of [['payments', first], ['orders', second]] as const) {
    for (const x of before[topic]) {
      if (x.id !== chosen) expect(after[topic].find((y) => y.id === x.id)?.replicas, `${topic}/${x.id}`).toEqual(x.replicas);
    }
  }
});

test('the search for a topic to add stays open, with its text, when the move goes from one topic to several', async ({ page }) => {
  await page.goto(`${base}/t/payments?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await expect(page.getByTestId('parts-topics')).toHaveCount(0);
  await page.getByTestId('parts-add').click();
  await page.getByTestId('parts-add-search').fill('orders');
  await page.getByTestId('parts-add-orders').click();
  // The adder is now among the chips, where it was not: it did not close.
  await expect(page.getByTestId('parts-topics')).toBeVisible();
  await expect(page.getByTestId('parts-topics').getByTestId('parts-add-panel')).toBeVisible();
  await expect(page.getByTestId('parts-add-search')).toHaveValue('orders');
  // A third topic from the same panel, with no second click on "+ add".
  await page.getByTestId('parts-add-search').fill('clickstream');
  await page.getByTestId('parts-add-clickstream').click();
  await expect(page.getByTestId('parts-topic-clickstream')).toBeVisible();
  await expect(page.getByTestId('parts-add-panel')).toBeVisible();
  // It closes with its own button.
  await page.getByTestId('parts-add').click();
  await expect(page.getByTestId('parts-add-panel')).toHaveCount(0);
});

test('the search field keeps the focus when the move goes from one topic to several, to go on adding', async ({ page }) => {
  await page.goto(`${base}/t/payments?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await page.getByTestId('parts-add').click();
  await page.getByTestId('parts-add-search').fill('orders');
  await page.getByTestId('parts-add-orders').click();
  await expect(page.getByTestId('parts-topics').getByTestId('parts-add-panel')).toBeVisible();
  await expect(page.getByTestId('parts-add-search')).toBeFocused();
  // Typed at once, with no click on the field (its text selected first): the next topic.
  await page.keyboard.press('Control+a');
  await page.keyboard.type('clickstream');
  await page.getByTestId('parts-add-clickstream').click();
  await expect(page.getByTestId('parts-topic-clickstream')).toBeVisible();
  await expect(page.getByTestId('parts-add-panel')).toBeVisible();
});
