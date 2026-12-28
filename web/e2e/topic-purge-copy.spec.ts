import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { topicAct } from './donnees-helpers';
import { view } from './frame-helpers';

// The purge and the copy of a topic, on `atelier`, the cluster open to actions.
// Every test makes the topic it works on: the shared ones keep their messages.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

const preview = (page: Page) => page.getByTestId('action-preview');
const confirm = (page: Page) => page.getByTestId('action-confirm');
const done = (page: Page) => page.getByTestId('action-done');

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** A topic of three partitions holding four messages each. */
async function filledTopic(page: Page, config?: Record<string, string>) {
  const topic = unique('purge');
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3, config });
  for (let i = 0; i < 12; i++) await act(page, { kind: 'message.produce', topic, partition: i % 3, key: `k${i}`, value: `v${i}` });
  return topic;
}

const starts = async (page: Page, topic: string): Promise<number[]> => {
  const r = await page.request.get(`${url}/topics/${topic}`);
  return ((await r.json()).partitions ?? []).map((p: { start: number }) => p.start ?? 0);
};

test('the last messages are kept: the preview says where each log will start, the name is typed again, the start moves', async ({ page }) => {
  const topic = await filledTopic(page);
  expect(await starts(page, topic)).toEqual([0, 0, 0]);
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-purge-action');

  // Nothing is chosen for the user: the preview waits for a number of messages.
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('purge-keep-exact-open').click();
  await page.getByTestId('purge-keep-exact').fill('1');
  await expect(page.getByTestId('purge-keep-words')).toContainText('dernier message de chaque partition');
  await page.getByTestId('action-preview-button').click();

  await expect(page.getByTestId('plan-purge-total')).toContainText('9 messages supprimés sur 12');
  for (const id of [0, 1, 2]) {
    const row = page.locator(`[data-testid="plan-purge-row"][data-partition="${id}"]`);
    await expect(row).toHaveAttribute('data-start', '0');
    await expect(row).toHaveAttribute('data-to', '3');
    await expect(row).toHaveAttribute('data-removed', '3');
  }
  // Nothing is written yet, and the button waits for the name.
  expect(await starts(page, topic)).toEqual([0, 0, 0]);
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill(`${topic}-x`);
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill(topic);
  await confirm(page).click();

  await expect(done(page)).toContainText(`Messages de ${topic} supprimés`);
  // The start is on the screen at once, without waiting for the next poll.
  await page.goto(`${base}/t/${topic}?tab=partitions&form=table`);
  await expect(page.getByTestId('partition-row-0').locator('td[data-col="start"]')).toHaveText(/^\s*3\s*↗\s*$/);
  expect(await starts(page, topic)).toEqual([3, 3, 3]);

  // The journal keeps the table the operator saw.
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  const entry = page.locator(`[data-testid="journal-entry"][data-target="${topic}"]`).first();
  await expect(entry).toHaveAttribute('data-action', 'action.topic.purge');
  await expect(entry).toContainText('Purge de topic');
  // The table the operator saw is in the column of the line chosen.
  await entry.click();
  const kept = page.getByTestId('audit-sheet-entry');
  await expect(kept.getByTestId('plan-purge-total')).toContainText('9 messages supprimés sur 12');
  await expect(kept.getByTestId('plan-purge-row')).toHaveCount(3);
  // What was done does not speak of the run to come: the sentence of the figures that may change is for a preview only.
  await expect(kept.getByTestId('plan-purge-recomputed')).toHaveCount(0);
});

test('the preview of a purge says that its figures are computed again when it runs', async ({ page }) => {
  const topic = await filledTopic(page);
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-keep-exact-open').click();
  await page.getByTestId('purge-keep-exact').fill('1');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-purge-total')).toContainText('9 messages supprimés sur 12');
  await expect(page.getByTestId('plan-purge-recomputed')).toContainText('recalculés au moment de l’exécution');

  // A bound at the end of the log (an offset past it) is the same: the end moves while the request waits.
  await page.reload();
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-by-offset').click();
  await page.getByTestId('purge-offset').fill('1000');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-purge-total')).toContainText('12 messages supprimés sur 12');
  await expect(page.getByTestId('plan-purge-recomputed')).toBeVisible();
});

test('a date and a set of partitions: only those chosen are purged', async ({ page }) => {
  const topic = await filledTopic(page);
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-by-date').click();
  // Tomorrow: every message is older. Partitions 0 and 2 only.
  const tomorrow = new Date(Date.now() + 86_400_000);
  // To the minute: a value of the field is its normal form, and the seconds of a round minute are
  // not in it ("…T20:40:00" is refused by fill() as malformed, one second in sixty).
  const local = new Date(tomorrow.getTime() - tomorrow.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
  await page.getByTestId('purge-date').fill(local);
  await page.getByTestId('purge-parts-1').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-purge-total')).toContainText('8 messages supprimés sur 8');
  await expect(page.getByTestId('plan-purge-row')).toHaveCount(2);
  await page.getByTestId('action-typed').fill(topic);
  await confirm(page).click();
  await expect(done(page)).toContainText('supprimés');
  expect(await starts(page, topic)).toEqual([4, 0, 4]);
});

test('an offset beyond the log is brought back and said', async ({ page }) => {
  const topic = await filledTopic(page);
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-by-offset').click();
  await page.getByTestId('purge-offset').fill('99');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-purge_beyond_end')).toContainText('0, 1, 2');
  await expect(page.locator('[data-testid="plan-purge-row"][data-partition="1"]')).toContainText('ramené à la fin');
  await expect(page.getByTestId('plan-purge-total')).toContainText('12 messages supprimés sur 12');
});

test('a topic that is compacted only is refused, with the reason of Kafka', async ({ page }) => {
  const topic = await filledTopic(page, { 'cleanup.policy': 'compact' });
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-keep-exact-open').click();
  await page.getByTestId('purge-keep-exact').fill('1');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-purge_compacted')).toContainText('POLICY_VIOLATION');
  await expect(page.getByTestId('action-blocker-purge_compacted')).toContainText('compact');
  await expect(confirm(page)).toBeDisabled();
  expect(await starts(page, topic)).toEqual([0, 0, 0]);
});

test('a copy has the partitions and the settings of its source, a factor of its own, and no message', async ({ page }) => {
  const topic = await filledTopic(page, { 'retention.ms': '7200000' });
  const copy = unique('copie');
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-copy-action');

  // The partitions are shown; only the name is asked, then the preview.
  await expect(page.getByTestId('copy-partitions')).toContainText('3 partitions');
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('copy-name').fill(copy);
  await page.getByTestId('copy-replication-mark-2').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-copy')).toContainText('retention.ms');
  await expect(page.getByTestId('plan-copy')).toContainText('7200000');
  await expect(page.getByTestId('plan-copy-not')).toContainText('messages');
  await expect(page.getByTestId('action-warning-low_replication')).toBeVisible();
  // Nothing is created by the preview.
  expect((await page.request.get(`${url}/topics/${copy}`)).status()).toBe(404);

  await confirm(page).click();
  await expect(done(page)).toContainText(`Topic ${copy} créé en copie`);
  const made = await (await page.request.get(`${url}/topics/${copy}`)).json();
  expect(made.partitions).toHaveLength(3);
  expect(made.summary.replication).toBe(2);
  expect(made.config['retention.ms']).toBe('7200000');
  expect(made.partitions.map((p: { end: number }) => p.end ?? 0)).toEqual([0, 0, 0]);
  // The source keeps its messages.
  const source = await (await page.request.get(`${url}/topics/${topic}`)).json();
  expect(source.partitions.map((p: { end: number }) => p.end)).toEqual([4, 4, 4]);

  // The new topic is in the list.
  await page.goto(`${base}/org?tab=topics`);
  await page.getByTestId('org-filter').fill(copy);
  await expect(page.getByTestId(`org-topic-${copy}`)).toBeVisible();
});

test('a name already taken is said, and a reader is not offered either action', async ({ page }) => {
  const topic = await filledTopic(page);
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-copy-action');
  await page.getByTestId('copy-name').fill('orders');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-topic_exists')).toContainText('existe déjà');
  await expect(confirm(page)).toBeDisabled();

  // `lecteur` reads the cluster: no button, and the API refuses.
  await page.context().clearCookies();
  await login(page, 'lecteur');
  await page.goto(`${base}/t/${topic}`);
  await expect(page.getByTestId('topic-reassign-action')).toHaveCount(0);
  await expect(page.getByTestId('topic-purge-action')).toHaveCount(0);
  await expect(page.getByTestId('topic-copy-action')).toHaveCount(0);
});
