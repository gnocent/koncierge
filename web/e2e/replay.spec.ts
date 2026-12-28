import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { topicAct } from './donnees-helpers';
import { view } from './frame-helpers';

// The replay of a topic on `atelier`, the cluster open to actions: the preview that
// counts, the name of the target typed again, the job followed to its end, paused,
// resumed and cancelled. Every test makes the topics it works on: the shared ones
// keep their messages. A cluster has one replay at a time: whatever a test leaves
// running or in pause is cancelled after it.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

const confirm = (page: Page) => page.getByTestId('action-confirm');
const state = (page: Page) => page.getByTestId('replay-job');

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.afterEach(async ({ page }) => {
  // As the operator, whoever the test was.
  await page.context().clearCookies();
  await login(page);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const jobs = ((await (await page.request.get(`${url}/replays`)).json()).items ?? []) as { id: number; state: string }[];
  for (const j of jobs.filter((x) => x.state === 'running' || x.state === 'paused')) {
    await page.request.post(`${url}/replays/${j.id}/cancel`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  }
});

/** A topic of three partitions holding twelve messages, every other one "keep". */
async function source(page: Page) {
  const topic = unique('rejeu');
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  for (let i = 0; i < 12; i++) await act(page, { kind: 'message.produce', topic, partition: i % 3, key: `k${i % 4}`, value: `v${i}-${i % 2 === 0 ? 'keep' : 'drop'}`, headers: { origin: `test-${i}` } });
  return topic;
}

async function target(page: Page, partitions = 3) {
  const topic = unique('cible');
  await act(page, { kind: 'topic.create', topic, partitions, replication: 3 });
  return topic;
}

type Message = { offset: number; key: { text: string }; value: { text: string }; headers?: Record<string, string> };
async function messagesOf(page: Page, topic: string, partition: number): Promise<Message[]> {
  const r = await page.request.get(`${url}/topics/${topic}/messages?partition=${partition}&offset=0&limit=100`);
  return (await r.json()).items ?? [];
}
/** The messages of each partition, counted from the topic itself: the end offsets of the screens come from the last reading, up to 15 s old. */
async function endsOf(page: Page, topic: string, partitions = 3): Promise<number[]> {
  return Promise.all(Array.from({ length: partitions }, async (_, p) => (await messagesOf(page, topic, p)).length));
}

/**
 * A replay started behind the interface on a new target, and held at once so that nothing is
 * produced before the test looks. The loop of the server takes a new job within 2 s: if it was
 * quicker than the hold, the job is over and the target is not empty, so another target and
 * another replay are tried.
 */
async function held(page: Page, from: string): Promise<{ id: number; to: string }> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  for (let attempt = 0; attempt < 5; attempt++) {
    const to = await target(page);
    const body = { kind: 'topic.replay', topic: from, target: to };
    const plan = await (await actionCall(page, 'plan', body)).json();
    const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token });
    expect(r.ok(), await r.text()).toBe(true);
    const id = (await r.json()).result.replay as number;
    const paused = await page.request.post(`${url}/replays/${id}/pause`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    if (paused.status() === 204) return { id, to };
    expect(paused.status(), await paused.text()).toBe(409);
  }
  throw new Error('the job was never held before its first lot');
}

test('the rate is chosen in blocks, the preview says how long it takes, and the job keeps it', async ({ page }) => {
  const from = await source(page);
  const to = await target(page);
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');

  // No brake is the block taken: a replay is as it was before the rate.
  await expect(page.getByTestId('replay-rate-0')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-replay-rate')).toContainText('Sans limite de débit');

  // A rate among 100, 1 000 and 10 000 messages per second: the twelve messages take about a second at 100.
  await page.getByTestId('replay-rate-100').click();
  await expect(page.getByTestId('replay-rate-100')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('replay-rate-0')).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-replay-total')).toContainText('12 messages à rejouer');
  await expect(page.getByTestId('plan-replay-rate')).toContainText('Débit limité à 100 messages/s : environ 1 s');
  await expect(page.getByTestId('plan-replay-rate')).toHaveAttribute('data-rate', '100');

  await page.getByTestId('action-typed').fill(to);
  await confirm(page).click();
  await expect(page).toHaveURL(/\/replays\?job=\d+/);
  await view(page, 'replays-view-table');
  await expect(state(page)).toHaveAttribute('data-state', 'done', { timeout: 20_000 });
  expect(await endsOf(page, to)).toEqual([4, 4, 4]);
  // The job keeps the rate it was started with.
  const jobs = ((await (await page.request.get(`${url}/replays`)).json()).items ?? []) as { target: string; spec: { rate?: number } }[];
  expect(jobs.find((j) => j.target === to)?.spec.rate).toBe(100);
});

test('the preview counts the messages that pass the filters, the name of the target is typed again, the job is followed to its end', async ({ page }) => {
  const from = await source(page);
  const to = await target(page);
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');

  // Nothing is chosen for the user: the preview waits for a target.
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('replay-value').fill('KEEP');
  await page.getByTestId('action-preview-button').click();

  // Six of the twelve messages pass, two on each partition; the preview says where they go.
  await expect(page.getByTestId('plan-replay-total')).toContainText('6 messages à rejouer');
  await expect(page.getByTestId('plan-replay-route')).toContainText(to);
  await expect(page.getByTestId('plan-replay-route')).toContainText('reste sur la partition');
  await expect(page.getByTestId('plan-replay-filters')).toContainText('KEEP');
  await expect(page.getByTestId('plan-replay-groups')).toContainText('Aucun consumer group');
  for (const id of [0, 1, 2]) {
    const row = page.locator(`[data-testid="plan-replay-row"][data-partition="${id}"]`);
    await expect(row).toHaveAttribute('data-from', '0');
    await expect(row).toHaveAttribute('data-until', '4');
    await expect(row).toHaveAttribute('data-messages', '2');
  }
  // Nothing is produced by the preview, and the button waits for the name of the target.
  expect(await endsOf(page, to)).toEqual([0, 0, 0]);
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill(from);
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill(to);
  await confirm(page).click();

  // The follow-up screen opens on the job, which runs to its end.
  await expect(page).toHaveURL(/\/replays\?job=\d+/);
  await expect(page.getByTestId('action-done')).toContainText(`Rejeu de ${from} vers ${to} lancé`);
  await view(page, 'replays-view-table');
  await expect(state(page)).toHaveAttribute('data-state', 'done', { timeout: 20_000 });
  await expect(page.getByTestId('replay-state')).toHaveText('Terminé');
  await expect(page.getByTestId('replay-messages').locator('b')).toHaveAttribute('data-done', '6');
  await expect(page.getByTestId('replay-messages').locator('b')).toHaveAttribute('data-total', '6');
  await expect(page.getByTestId('replay-partitions')).toContainText('3 sur 3');
  await expect(page.locator('[data-testid="replay-item"][data-finished="true"]')).toHaveCount(3);
  await expect(page.getByTestId('replay-pause')).toHaveCount(0);
  await expect(page.getByTestId('replay-filters')).toContainText('keep'); // the filter is kept in lower case

  // The messages arrived as they were, with the header of the replay, on the partition they came from.
  expect(await endsOf(page, to)).toEqual([2, 2, 2]);
  for (const p of [0, 1, 2]) {
    const there = await messagesOf(page, to, p);
    expect(there.map((m) => m.value.text)).toEqual((await messagesOf(page, from, p)).filter((m) => m.value.text.endsWith('keep')).map((m) => m.value.text));
    for (const m of there) {
      expect(m.headers?.origin).toMatch(/^test-\d+$/);
      const origin = JSON.parse(m.headers?.['koncierge-replay'] ?? '{}');
      expect(origin).toMatchObject({ topic: from, partition: p });
    }
  }
  // The source keeps its messages.
  expect(await endsOf(page, from)).toEqual([4, 4, 4]);

  // The journal keeps the action, then the end of the job.
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  const start = page.locator(`[data-testid="journal-entry"][data-action="action.topic.replay"][data-target="${from}"]`).first();
  await expect(start).toContainText('Rejeu de messages');
  await start.getByText('Rejeu de messages').click(); // the line chosen is told in the column, with what the replay meant
  await expect(page.getByTestId('plan-replay-total')).toContainText('6 messages');
  const end = page.locator('[data-testid="journal-entry"][data-action="replay.done"]').first();
  await expect(end).toContainText('Rejeu terminé');
  await end.getByText('Rejeu terminé').click();
  await expect(page.getByRole('complementary')).toContainText('6 messages produits'); // what the job did is told in the column
});

test('topics with other partitions: the preview warns, the key decides the partition', async ({ page }) => {
  const from = await source(page);
  const to = await target(page, 2);
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-replay-total')).toContainText('12 messages à rejouer');
  await expect(page.getByTestId('action-warning-replay_partitions_differ')).toContainText('3 → 2');
  await expect(page.getByTestId('plan-replay-route')).toContainText('la partition que sa clé désigne');
  await page.getByTestId('action-typed').fill(to);
  await confirm(page).click();
  await view(page, 'replays-view-table');
  await expect(state(page)).toHaveAttribute('data-state', 'done', { timeout: 20_000 });

  // Twelve messages in all, and every key on one partition.
  const where = new Map<string, number>();
  let total = 0;
  for (const p of [0, 1]) {
    for (const m of await messagesOf(page, to, p)) {
      total++;
      expect(where.get(m.key.text) ?? p, `key ${m.key.text}`).toBe(p);
      where.set(m.key.text, p);
    }
  }
  expect(total).toBe(12);
});

test('a range with nothing in it is refused with the reason, and the button stays off', async ({ page }) => {
  const from = await source(page);
  const to = await target(page);
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('replay-by-offsets').click();
  await page.getByTestId('replay-from').fill('99');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-replay_empty')).toContainText('rien à rejouer');
  await expect(confirm(page)).toBeDisabled();
  // A range of offsets is shared by the partitions chosen: the end excluded.
  await page.getByTestId('replay-from').fill('1');
  await page.getByTestId('replay-until').fill('3');
  await page.getByTestId('replay-parts-0').click(); // out: partitions 1 and 2 stay
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-replay-total')).toContainText('4 messages à rejouer');
  await expect(page.getByTestId('plan-replay-row')).toHaveCount(2);
  await expect(page.locator('[data-testid="plan-replay-row"][data-partition="1"]')).toHaveAttribute('data-from', '1');
  await expect(page.locator('[data-testid="plan-replay-row"][data-partition="1"]')).toHaveAttribute('data-until', '3');
  // The preview wrote nothing.
  expect(await endsOf(page, to)).toEqual([0, 0, 0]);
});

test('a job in pause is resumed and goes to its end, and says what a stop can cost', async ({ page }) => {
  const from = await source(page);
  const { id, to } = await held(page, from);
  await page.goto(`${base}/replays?job=${id}`);
  await view(page, 'replays-view-table');
  await expect(state(page)).toHaveAttribute('data-state', 'paused');
  await expect(page.getByTestId('replay-reason')).toContainText('demandée par un opérateur');
  await expect(page.getByTestId('replay-resume-note')).toContainText('une deuxième fois');
  await expect(page.getByTestId('replay-messages').locator('b')).toHaveAttribute('data-done', '0');
  expect(await endsOf(page, to)).toEqual([0, 0, 0]);

  await page.getByTestId('replay-resume').click();
  await expect(state(page)).toHaveAttribute('data-state', 'done', { timeout: 20_000 });
  await expect(page.getByTestId('replay-messages').locator('b')).toHaveAttribute('data-done', '12');
  expect(await endsOf(page, to)).toEqual([4, 4, 4]);
  // The list of the cluster has it, and the tab says where we are.
  await page.getByTestId('replays-by-past').click();
  await expect(page.getByTestId(`replay-row-${id}`)).toHaveAttribute('data-state', 'done');
  await expect(page.getByTestId('tab-replays')).toHaveAttribute('aria-current', 'page');
});

test('cancelling asks first, stops the job for good and leaves the target as it was', async ({ page }) => {
  const from = await source(page);
  const { id, to } = await held(page, from);
  await page.goto(`${base}/replays?job=${id}`);
  await view(page, 'replays-view-table');
  await expect(state(page)).toHaveAttribute('data-state', 'paused');

  await page.getByTestId('replay-cancel').click();
  await expect(page.getByTestId('replay-cancel-ask')).toContainText(to);
  await page.getByTestId('replay-cancel-no').click();
  await expect(state(page)).toHaveAttribute('data-state', 'paused');
  await page.getByTestId('replay-cancel').click();
  await page.getByTestId('replay-cancel-yes').click();
  await expect(state(page)).toHaveAttribute('data-state', 'cancelled');
  await expect(page.getByTestId('replay-state')).toHaveText('Annulé');
  await expect(page.getByTestId('replay-reason')).toContainText('rien d’autre n’y sera produit');
  await expect(page.getByTestId('replay-resume')).toHaveCount(0);
  await expect(page.getByTestId('replay-cancel')).toHaveCount(0);

  // Nothing is produced after the cancel, and another replay may start.
  await page.waitForTimeout(2_500);
  expect(await endsOf(page, to)).toEqual([0, 0, 0]);
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  await expect(page.locator('[data-testid="journal-entry"][data-action="replay.cancelled"]').first()).toContainText('Rejeu annulé');
  await page.goto(`${base}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-replay-total')).toContainText('12 messages');
  await expect(page.getByTestId('action-blocker-replay_running')).toHaveCount(0);
});

test('a replay already running blocks the next, with its number', async ({ page }) => {
  const from = await source(page);
  const { id, to } = await held(page, from);
  await page.goto(`${base}/t/${from}`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-replay_running')).toContainText(`n° ${id}`);
  await expect(confirm(page)).toBeDisabled();
});

test('a reader sees the replays and has no button to start, pause or cancel one', async ({ page }) => {
  const from = await source(page);
  const { id, to } = await held(page, from);
  await page.context().clearCookies();
  await login(page, 'lecteur');
  await page.goto(`${base}/t/${from}`);
  await expect(page.getByTestId('topic-live')).toBeVisible();
  await expect(page.getByTestId('topic-replay-action')).toHaveCount(0);
  await page.goto(`${base}/replays?job=${id}`);
  await view(page, 'replays-view-table');
  await expect(state(page)).toHaveAttribute('data-state', 'paused');
  await expect(page.getByTestId('replay-resume')).toHaveCount(0);
  await expect(page.getByTestId('replay-cancel')).toHaveCount(0);
});
