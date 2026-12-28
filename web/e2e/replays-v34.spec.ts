import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { view, wholeInColumn } from './frame-helpers';
import type { ReplayJob } from '../src/lib/api';

// The replays of a cluster: the drawing of the one going on and of the past ones, and their tables (v34, brought to the screens of 0.59).
// The lists are posed (the screen reads them through the API), so that the cases awkward to make for real (a name too long for its box,
// a target on another cluster, an empty list) are the same each time.
const LONG = 'reconciliation-bancaire.europe-ouest.quotidienne.v33.reprise-incident-2026-11-27';
const job = (id: number, o: Partial<ReplayJob> = {}): ReplayJob => ({
  id,
  cluster: 'atelier',
  actor: 'admin',
  source: 'commandes',
  target: 'commandes.rejeu',
  spec: { keep_partitions: true },
  state: 'done',
  created: 1_700_000_000_000,
  updated: 1_700_000_000_000,
  partitions: 4,
  partitions_done: 4,
  messages: 1000,
  bytes: 0,
  done_messages: 1000,
  done_bytes: 0,
  lost: 0,
  ...o,
});

async function pose(page: Page, jobs: ReplayJob[], cluster = 'atelier') {
  await page.route(`**/api/v1/clusters/${cluster}/replays**`, (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/replays')) return route.fulfill({ json: { items: jobs } });
    const id = Number(path.split('/').pop());
    return route.fulfill({ json: { job: jobs.find((j) => j.id === id) ?? jobs[0], items: [] } });
  });
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The drawing of the replay shown (one going on, or the one asked for), the drawing of the past ones, and the table of each.
const drawing = (page: Page) => page.getByTestId('replays-block-flow');
const past = (page: Page) => page.getByTestId('replays-past');
const dot = (page: Page, id: number) => page.locator(`[data-testid="replays-past-dot"][data-job="${id}"]`);

// The partitions of the job shown are posed too, so that the drawing has a ribbon for each.
const part = (partition: number, o: Record<string, number>) => ({ partition, from: 0, until: 100, next: 0, messages: 100, bytes: 0, done_messages: 0, done_bytes: 0, ...o });
async function poseParts(page: Page, jobs: ReplayJob[], items: ReturnType<typeof part>[]) {
  await page.route('**/api/v1/clusters/atelier/replays**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/replays')) return route.fulfill({ json: { items: jobs } });
    const id = Number(path.split('/').pop());
    return route.fulfill({ json: { job: jobs.find((j) => j.id === id) ?? jobs[0], items } });
  });
}

test('the drawing is the view of the screen, the table is the other one, kept in the address', async ({ page }) => {
  await poseParts(page, [job(2, { state: 'running', done_messages: 400 }), job(1)], [part(0, { next: 40, done_messages: 40 })]);
  await page.goto('/c/atelier/replays');
  await expect(page.getByTestId('replays-view-flow')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('replays-indicators')).toBeVisible();
  await expect(drawing(page)).toBeVisible();
  await expect(page.getByTestId('replay-items')).toHaveCount(0);
  await expect(page.getByTestId('replays-list')).toHaveCount(0);
  // An unknown view is the drawing too.
  await page.goto('/c/atelier/replays?as=nothing');
  await expect(drawing(page)).toBeVisible();

  await view(page, 'replays-view-table');
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('replay-items')).toBeVisible();
  await expect(drawing(page)).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('replays-view-table')).toHaveAttribute('aria-pressed', 'true');
  // The past replays have their drawing and their table too.
  await page.getByTestId('replays-by-past').click();
  await expect(page.getByTestId('replays-list')).toBeVisible();
  await expect(past(page)).toHaveCount(0);

  await view(page, 'replays-view-flow');
  await expect(page).not.toHaveURL(/as=/);
  await expect(past(page)).toBeVisible();
  await expect(page.getByTestId('replays-list')).toHaveCount(0);
});

test('the drawing has each topic and each replay, the other cluster told, with what was planned and what was made', async ({ page }) => {
  await poseParts(page, [job(3, { state: 'paused', reason: 'operator', done_messages: 250, target: 'commandes', target_cluster: 'recette' }), job(2), job(1, { target: 'commandes', target_cluster: 'recette' })], [part(0, { next: 25, done_messages: 25 })]);
  await page.goto('/c/atelier/replays?job=3');
  await expect(page.getByTestId('replay-draw-source')).toContainText('commandes');
  await expect(page.getByTestId('replay-draw-target')).toContainText('sur recette');
  await expect(drawing(page)).toContainText('250 sur 1 000 copiés');
  await expect(page.getByTestId('replay-draw-row')).toHaveCount(1);
  await expect(page.getByTestId('replay-state')).toHaveText('En pause');
  // The past ones: one line by way (two here, one of them to another cluster), one dot by replay.
  await page.getByTestId('replays-by-past').click();
  await expect(page.getByTestId('replays-past-dot')).toHaveCount(2);
  await expect(past(page)).toContainText('recette/commandes');
  await expect(past(page)).toContainText('commandes.rejeu');
  await expect(dot(page, 1)).toHaveAttribute('data-state', 'done');
});

test('a name too long for its box is cut in the middle, its end kept', async ({ page }) => {
  await pose(page, [job(1, { source: LONG, target: `${LONG}.again`, state: 'running', done_messages: 10 })]);
  await page.goto('/c/atelier/replays');
  const name = page.getByTestId('replay-draw-source').locator('text.b');
  await expect(name).toContainText('…');
  const text = (await name.textContent()) ?? '';
  expect(text.length).toBeLessThan(LONG.length);
  expect(text.endsWith(LONG.slice(-8))).toBe(true);
});

test('with no replay the card says it is empty, in whatever view the address asks', async ({ page }) => {
  await pose(page, []);
  for (const address of ['/c/atelier/replays?as=table', '/c/atelier/replays']) {
    await page.goto(address);
    await expect(page.getByTestId('replays-empty')).toBeVisible();
    await expect(drawing(page)).toHaveCount(0);
    await expect(past(page)).toHaveCount(0);
    await expect(page.getByTestId('replays-list')).toHaveCount(0);
  }
});

test('a click on a past replay opens it, and the keyboard does as much', async ({ page }) => {
  await pose(page, [job(2), job(1, { source: 'paiements' })]);
  await page.goto('/c/atelier/replays');
  await expect(page.getByTestId('replay-job')).toHaveCount(0);
  await dot(page, 1).click();
  await expect(page).toHaveURL(/job=1/);
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '1');
  await expect(page.getByTestId('replays-view-flow')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('replays-by-past').click();
  await dot(page, 2).focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/job=2/);
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '2');
});

test('a click on a topic picks it, in the page and not in the address, with its own replays only', async ({ page }) => {
  await pose(page, [job(2, { source: 'paiements', target: 'paiements.rejeu' }), job(1, { target: 'commandes', target_cluster: 'recette' })]);
  await page.goto('/c/atelier/replays?job=1');
  await expect(page.getByTestId('replay-job')).toBeVisible();
  const url = page.url();
  await page.getByTestId('replay-draw-target').click();
  await expect(page.getByTestId('replay-draw-target')).toHaveAttribute('aria-pressed', 'true');
  const sheet = page.getByTestId('replay-topic-sheet');
  await expect(sheet).toHaveAttribute('data-topic', 'target:commandes');
  await expect(sheet.getByTestId('replay-topic-name')).toHaveText('recette/commandes');
  await expect(sheet.getByTestId('replay-topic-job')).toHaveCount(1);
  await expect(sheet.getByTestId('replay-topic-job')).toHaveAttribute('data-job', '1');
  expect(page.url()).toBe(url);
  // A second click no longer closes the sheet: Escape does.
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
  await expect(page.getByTestId('replay-job')).toBeVisible();
});

test('a replay paused on an error is a bad one, its ribbons too, and the drawing says its state', async ({ page }) => {
  await poseParts(page, [job(4, { state: 'paused', reason: 'error: broker unreachable', done_messages: 100 }), job(3, { source: 'paiements' })], [part(0, { next: 100, done_messages: 100 }), part(1, {})]);
  await page.goto('/c/atelier/replays');
  await expect(page.getByTestId('replay-state')).toHaveText('En pause');
  await expect(drawing(page)).toContainText('En pause');
  await expect(drawing(page)).toContainText('Après 3 échecs');
  await expect(drawing(page).locator('rect.card.bad').first()).toBeVisible();
  // The partition that was being read is in the colour of the fault, and its way to the target is cut.
  await expect(drawing(page).locator('[data-partition="1"] rect.on.bad')).toHaveCount(1);
  await expect(drawing(page).locator('[data-partition="1"] path.cut')).toHaveCount(1);
});

test('the line Filtrer keeps the past replays chosen by state, author and target in both views, and says when none is left', async ({ page }) => {
  // One replay going on, so that the two axes are offered; the filters are those of the past ones.
  await pose(page, [
    job(4, { state: 'running', done_messages: 400 }),
    job(3, { state: 'cancelled', actor: 'marie' }),
    job(2, { actor: 'admin', target: 'paiements.rejeu', source: 'paiements' }),
    job(1, { actor: 'marie', target: 'commandes', target_cluster: 'recette' }),
  ]);
  const rows = page.getByTestId('replays-list').locator('tbody tr');
  await page.goto('/c/atelier/replays?by=past&as=table');
  await expect(rows).toHaveCount(3);
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('replays-by-marie').click();
  await expect(rows).toHaveCount(2);
  await page.getByTestId('replays-state-cancelled').click();
  await expect(rows).toHaveCount(1);
  // The count of the past replays is that of all of them, not of those the filters keep.
  await expect(page.getByTestId('replays-by-past')).toContainText('3');
  await page.getByTestId('filter-drawer-close').click();
  await view(page, 'replays-view-flow');
  await expect(dot(page, 3)).toHaveCount(1);
  await expect(dot(page, 1)).toHaveCount(0);
  // Several choices of a group add up; a choice that matches nothing together with the others leaves none.
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('replays-to-paiements.rejeu').click();
  await page.getByTestId('filter-drawer-close').click();
  await expect(page.getByTestId('replays-none')).toBeVisible();
  await expect(past(page)).toHaveCount(0);
  await view(page, 'replays-view-table');
  await expect(page.getByTestId('replays-none')).toBeVisible();
  await expect(page.getByTestId('replays-list')).toHaveCount(0);
  await page.getByTestId('replays-to-paiements.rejeu-retirer').click();
  await expect(page.getByTestId('replays-none')).toHaveCount(0);
});

test('the drawing of the replay going on has a bar for each partition and says what was lost; the table is the other view’s, the others are opened on job=', async ({ page }) => {
  const items = [part(0, { next: 100, done_messages: 100 }), part(1, { next: 100, done_messages: 90, lost: 10 }), part(2, { next: 40, done_messages: 40 })];
  await poseParts(page, [job(2, { state: 'running', partitions: 3, done_messages: 230, messages: 300, spec: { keep_partitions: true } }), job(1, { partitions: 3 })], items);
  // The old address of the progress view opens the drawing.
  await page.goto('/c/atelier/replays?as=advance');
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('replays-view-flow')).toHaveAttribute('aria-pressed', 'true');
  // No job in the address: the running one is shown.
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '2');
  await expect(page.getByTestId('replays-by-now')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('replay-draw-row')).toHaveCount(3);
  // The partition that the server says lost offsets shows them; the table of the partitions is the other view's.
  await expect(page.locator('[data-testid="replay-draw-row"][data-partition="1"]')).toContainText('−10');
  await expect(drawing(page).getByText('✗')).toHaveCount(1);
  await expect(page.getByTestId('replay-items')).toHaveCount(0);
  await view(page, 'replays-view-table');
  await expect(page.getByTestId('replay-item')).toHaveCount(3);
  await view(page, 'replays-view-flow');
  await page.getByTestId('replays-by-past').click();
  await dot(page, 1).click();
  await expect(page).toHaveURL(/job=1/);
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '1');
});

// The sheet of a replay is in the column on the right: the one of `job=`, or the one going on; its gestures keep their guards.
test('the sheet is that of job=, or of the replay going on: with past replays only and no job= no sheet is drawn', async ({ page }) => {
  await pose(page, [job(2), job(1)]);
  await page.goto('/c/atelier/replays?as=table');
  await expect(page.getByTestId('replays-list')).toBeVisible();
  await expect(page.getByTestId('replay-job')).toHaveCount(0);
  await page.goto('/c/atelier/replays?as=table&job=1');
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '1');
  await expect(page.getByTestId('replay-job')).toHaveCount(1);
  await expect(page.getByTestId('replay-state')).toHaveText('Terminé');
  await page.unrouteAll();
  await pose(page, [job(2, { state: 'running', done_messages: 400 }), job(1)]);
  await page.goto('/c/atelier/replays');
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-job', '2');
});

test('on a cluster open to actions the operator pauses a running replay and resumes a paused one, and cancels both', async ({ page }) => {
  await pose(page, [job(2, { state: 'running', done_messages: 400 }), job(1, { state: 'paused', done_messages: 400 })]);
  await page.goto('/c/atelier/replays?job=2');
  const sheet = page.getByTestId('replay-job');
  await expect(sheet.getByTestId('replay-pause')).toBeVisible();
  await expect(sheet.getByTestId('replay-cancel')).toBeVisible();
  await page.goto('/c/atelier/replays?job=1');
  await expect(sheet.getByTestId('replay-resume')).toBeVisible();
  await expect(sheet.getByTestId('replay-cancel')).toBeVisible();
});

test('a cluster closed to actions offers neither pause nor resume, but the cancellation passes', async ({ page }) => {
  await pose(page, [job(2, { cluster: 'demo', state: 'running', done_messages: 400 }), job(1, { cluster: 'demo', state: 'paused', done_messages: 400 })], 'demo');
  await page.goto('/c/demo/replays?job=2');
  const sheet = page.getByTestId('replay-job');
  await expect(sheet).toBeVisible();
  await expect(sheet.getByTestId('replay-pause')).toHaveCount(0);
  await expect(sheet.getByTestId('replay-cancel')).toBeVisible();
  await page.goto('/c/demo/replays?job=1');
  await expect(sheet).toHaveAttribute('data-state', 'paused');
  await expect(sheet.getByTestId('replay-resume')).toHaveCount(0);
  await expect(sheet.getByTestId('replay-cancel')).toBeVisible();
});

test('a reader sees the sheet and has no button at all', async ({ page }) => {
  await page.context().clearCookies();
  await login(page, 'lecteur');
  await pose(page, [job(2, { state: 'running', done_messages: 400 }), job(1, { state: 'paused', done_messages: 400 })]);
  for (const id of [2, 1]) {
    await page.goto(`/c/atelier/replays?job=${id}`);
    await expect(page.getByTestId('replay-job')).toBeVisible();
    await expect(page.getByTestId('replay-pause')).toHaveCount(0);
    await expect(page.getByTestId('replay-resume')).toHaveCount(0);
    await expect(page.getByTestId('replay-cancel')).toHaveCount(0);
  }
});

// The sheet of a topic of the drawing takes the column, on its pick; a replay chosen in it takes the column back.
test('the sheet of a topic lists its replays and has three shortcuts; the sheet of a replay has three', async ({ page }) => {
  await pose(page, [job(3, { state: 'running', done_messages: 400 }), job(2, { source: 'paiements' }), job(1)]);
  await page.goto('/c/atelier/replays');
  await expect(page.getByTestId('replay-job')).toBeVisible();
  await expect(page.getByTestId('replay-topic-sheet')).toHaveCount(0);
  await page.getByTestId('replay-draw-source').click();
  const sheet = page.getByTestId('replay-topic-sheet');
  await expect(sheet).toHaveAttribute('data-topic', 'source:commandes');
  await expect(sheet.getByTestId('replay-topic-name')).toHaveText('commandes');
  await expect(sheet.getByTestId('replay-topic-job')).toHaveCount(2);
  await expect(page.getByTestId('replay-topic-go-topic')).toHaveAttribute('href', '/c/atelier/t/commandes');
  await expect(page.getByTestId('replay-topic-go-messages')).toHaveAttribute('href', '/c/atelier/t/commandes?tab=messages');
  await expect(page.getByTestId('replay-topic-go-consumers')).toHaveAttribute('href', '/c/atelier/org?tab=groups&topic=commandes');
  await sheet.locator('[data-testid="replay-topic-job"][data-job="1"]').click();
  await expect(page).toHaveURL(/job=1/);
  await expect(page.getByTestId('replay-topic-sheet')).toHaveCount(0);
  const job1 = page.getByTestId('replay-job');
  await expect(job1).toHaveAttribute('data-job', '1');
  await expect(job1.getByTestId('replay-go-source')).toHaveAttribute('href', /\/c\/atelier\/t\/commandes/);
  // The box of the topic written stands at the foot of the column, as on the other screens.
  await expect(page.getByTestId('replay-go-target')).toHaveAttribute('href', '/c/atelier/t/commandes.rejeu');
  await expect(page.getByTestId('replay-go-target-messages')).toHaveAttribute('href', '/c/atelier/t/commandes.rejeu?tab=messages');
  await expect(job1.getByTestId('replay-go-journal')).toHaveAttribute('href', '/c/atelier/journal');
});

// E3a.11: the form of a replay opened by the address (`start=<topic>`): the form of the page of a topic, prepared for the column.
// What is started here writes on the cluster of the suite, so the topics are made here and what is left running is cancelled after.
test.describe('the form opened by start=', () => {
  const stamp = Date.now().toString(36);
  const own = (prefix: string) => `${prefix}-v34e-${stamp}`;
  const confirm = (page: Page) => page.getByTestId('action-confirm');

  test.afterEach(async ({ page }) => {
    await page.context().clearCookies();
    await login(page);
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const jobs = ((await (await page.request.get('/api/v1/clusters/atelier/replays')).json()).items ?? []) as { id: number; state: string }[];
    for (const j of jobs.filter((x) => x.state === 'running' || x.state === 'paused')) {
      await page.request.post(`/api/v1/clusters/atelier/replays/${j.id}/cancel`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    }
  });

  test('a replay started from the replays: preview, name typed again, then the job is followed on job=', async ({ page }) => {
    const from = own('src');
    const to = own('dst');
    await act(page, { kind: 'topic.create', topic: from, partitions: 1, replication: 3 });
    await act(page, { kind: 'topic.create', topic: to, partitions: 1, replication: 3 });
    for (let i = 0; i < 3; i++) await act(page, { kind: 'message.produce', topic: from, partition: 0, key: `k${i}`, value: `v${i}` });
    await page.goto(`/c/atelier/replays?start=${from}`);
    await expect(page.getByTestId('replay-start')).toHaveAttribute('data-topic', from);
    await page.getByTestId(`replay-target-${to}`).click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-replay-total')).toContainText('3 messages à rejouer');
    // The name is typed again: without it the button stays shut.
    await expect(confirm(page)).toBeDisabled();
    await page.getByTestId('action-typed').fill(to);
    await confirm(page).click();
    await expect(page).toHaveURL(/\/replays\?job=\d+/);
    await expect(page).not.toHaveURL(/start=/);
    await expect(page.getByTestId('replay-job')).toBeVisible();
    await expect(page.getByTestId('replay-start')).toHaveCount(0);
  });

  test('a topic that the masking rules aim at has its note, one that none aims at has not', async ({ page }) => {
    const masked = `masked.${own('m')}`;
    await act(page, { kind: 'topic.create', topic: masked, partitions: 1, replication: 3 });
    await page.goto(`/c/atelier/replays?start=${masked}`);
    await expect(page.getByTestId('replay-masking-note')).toContainText('le masque ne protège que la lecture dans Koncierge');
    await page.goto('/c/atelier/replays?start=orders');
    await expect(page.getByTestId('replay-by-offsets')).toBeVisible();
    await expect(page.getByTestId('replay-masking-note')).toHaveCount(0);
  });

  test('with a replay open too, the form is in the content and the sheet keeps the column, and closing it removes start=', async ({ page }) => {
    await pose(page, [job(1)]);
    await page.goto('/c/atelier/replays?job=1&start=orders');
    await expect(page.getByTestId('replay-by-offsets')).toBeVisible();
    // The form is in the content, the sheet keeps the column.
    await expect(page.getByTestId('side-panel').getByTestId('replay-job')).toBeVisible();
    await expect(page.getByTestId('side-panel').getByTestId('replay-start')).toHaveCount(0);
    await page.getByTestId('action-cancel').click();
    await expect(page).not.toHaveURL(/start=/);
    await expect(page).toHaveURL(/job=1/);
    await expect(page.getByTestId('replay-job')).toBeVisible();
  });

  test('a reader gets no form, and the reason is said', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/atelier/replays?start=orders');
    await expect(page.getByTestId('replay-start-shut')).toContainText('le rôle d’opérateur est nécessaire');
    await expect(page.getByTestId('replay-by-offsets')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });
});

test.describe('the entry « Rejouer un topic… »', () => {
  test('the operator has the button even with no replay, and it opens the choice of the topic, which poses start= and launches nothing', async ({ page }) => {
    await pose(page, []);
    const posts: string[] = [];
    page.on('request', (r) => r.method() === 'POST' && posts.push(r.url()));
    await page.goto('/c/atelier/replays');
    await expect(page.getByTestId('replay-start')).toHaveCount(0);
    await page.getByTestId('replays-start').click();
    await expect(page.getByTestId('replay-source')).toBeVisible();
    await page.getByTestId('replay-source-orders').click();
    await expect(page).toHaveURL(/start=orders/);
    await expect(page.getByTestId('replay-start')).toHaveAttribute('data-topic', 'orders');
    await expect(page.getByTestId('replay-source')).toHaveCount(0);
    expect(posts.filter((u) => !u.includes('/preview'))).toEqual([]);
  });

  test('a reader has no button, not even a shut one', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/atelier/replays');
    await expect(page.getByTestId('replays-indicators')).toBeVisible();
    await expect(page.getByTestId('replays-start')).toHaveCount(0);
  });

  test('a name of 200 characters typed past the collected list keeps the layout and poses start=', async ({ page }) => {
    await pose(page, []);
    // A list that was cut: the picker then takes a typed name.
    await page.route('**/api/v1/clusters/atelier/topics?**', (route) => route.fulfill({ json: { items: [{ name: 'orders', internal: false }], total: 10_001 } }));
    const long = `t${'x'.repeat(199)}`;
    await page.goto('/c/atelier/replays');
    await page.getByTestId('replays-start').click();
    await page.getByTestId('replay-source-filter').fill(long);
    const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth && (document.querySelector('[data-testid="replay-start"]')?.scrollWidth ?? 0) <= (document.querySelector('[data-testid="replay-start"]')?.clientWidth ?? 0));
    expect(await fits()).toBe(true);
    await page.getByTestId('replay-source-new').click();
    await expect(page).toHaveURL(new RegExp(`start=${long}`));
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
});

// The closures of the page of a topic, applied to the same gesture from the replays (one test for each).
test.describe('the entry and the form are closed as the page of a topic closes a replay', () => {
  const PAST = () => Date.now() - 600_000;

  test('a cluster closed to actions: the button stays, shut with its reason, and start= opens nothing but the reason', async ({ page }) => {
    await pose(page, [], 'demo');
    await page.goto('/c/demo/replays');
    const b = page.getByTestId('replays-start');
    await expect(b).toBeVisible();
    await expect(b).toHaveAttribute('aria-disabled', 'true');
    await expect(b).toHaveClass(/closed/);
    await b.click({ force: true });
    await expect(page.getByTestId('replay-source')).toHaveCount(0);
    await page.goto('/c/demo/replays?start=orders');
    await expect(page.getByTestId('replay-start-shut')).toContainText('fermé aux actions');
    await expect(page.getByTestId('replay-by-offsets')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a past date: the button stays, shut, and start= opens nothing but the reason', async ({ page }) => {
    await pose(page, []);
    await page.goto(`/c/atelier/replays?at=${PAST()}`);
    const b = page.getByTestId('replays-start');
    await expect(b).toHaveAttribute('aria-disabled', 'true');
    await b.click({ force: true });
    await expect(page.getByTestId('replay-source')).toHaveCount(0);
    await page.goto(`/c/atelier/replays?at=${PAST()}&start=orders`);
    await expect(page.getByTestId('replay-start-shut')).toContainText('revenez à Maintenant');
    await expect(page.getByTestId('replay-by-offsets')).toHaveCount(0);
  });

  test('a silent source (the reading fails with an old one in hand): the button is shut, and a form already up keeps its input with the reason above it', async ({ page }) => {
    let broken = false;
    await page.route('**/api/v1/clusters/atelier/replays**', (route) => (broken ? route.fulfill({ status: 500, json: { error: 'down' } }) : route.fulfill({ json: { items: [] } })));
    await page.goto('/c/atelier/replays?start=orders');
    await expect(page.getByTestId('replay-by-offsets')).toBeVisible();
    await page.getByTestId('replay-key').fill('ma-saisie');
    broken = true;
    const b = page.getByTestId('replays-start');
    // The page reads again every 10 s: the wait is for the state, not a measure.
    await expect(b).toHaveAttribute('aria-disabled', 'true', { timeout: 30_000 });
    await expect(page.getByTestId('replay-start-shut')).toContainText('ne répond plus');
    await expect(page.getByTestId('replay-by-offsets')).toBeVisible();
    await expect(page.getByTestId('replay-key')).toHaveValue('ma-saisie');
  });

  test('a silent source already there when start= is opened: no form, the reason is said', async ({ page }) => {
    let broken = false;
    await page.route('**/api/v1/clusters/atelier/replays**', (route) => (broken ? route.fulfill({ status: 500, json: { error: 'down' } }) : route.fulfill({ json: { items: [] } })));
    await page.goto('/c/atelier/replays');
    // The first reading must be in hand before the source falls silent (a silent source with no reading at all is the other case, tested below).
    await expect(page.getByTestId('replays-empty')).toBeVisible();
    broken = true;
    await expect(page.getByTestId('replays-start')).toHaveAttribute('aria-disabled', 'true', { timeout: 30_000 });
    // The button is shut: the address is posed as a link followed would pose it.
    await page.evaluate(() => {
      history.pushState({}, '', '/c/atelier/replays?start=orders');
      dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(page.getByTestId('replay-start-shut')).toContainText('ne répond plus');
    await expect(page.getByTestId('replay-by-offsets')).toHaveCount(0);
  });

  test('a replay unknown after a known one: the sentence, no gesture anywhere, no command sent', async ({ page }) => {
    await pose(page, [job(2, { state: 'running', done_messages: 400 }), job(1, { state: 'paused', done_messages: 400 })]);
    await page.route('**/api/v1/clusters/atelier/replays/999999**', (route) => route.fulfill({ status: 404, json: { code: 'not_found', error: 'not found' } }));
    const commands: string[] = [];
    page.on('request', (r) => r.method() === 'POST' && commands.push(r.url()));
    await page.goto('/c/atelier/replays?job=2');
    await expect(page.getByTestId('replay-pause')).toBeVisible();
    await page.evaluate(() => {
      history.pushState({}, '', '/c/atelier/replays?job=999999');
      dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(page.getByTestId('replay-unknown')).toContainText('999999');
    for (const g of ['replay-pause', 'replay-resume', 'replay-cancel', 'replay-job']) await expect(page.getByTestId(g)).toHaveCount(0);
    expect(commands).toEqual([]);
  });

  test('the first reading fails: the button is shut, and the reason is said', async ({ page }) => {
    await page.route('**/api/v1/clusters/atelier/replays**', (route) => route.fulfill({ status: 500, json: { error: 'down' } }));
    await page.goto('/c/atelier/replays');
    const b = page.getByTestId('replays-start');
    await expect(b).toHaveAttribute('aria-disabled', 'true');
    await b.hover();
    await expect(page.locator('#tip-bubble')).toContainText('ne répond plus');
  });

  test('a cancellation asked is seen whole in the column, on a low window too', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await pose(page, [job(2, { state: 'running', done_messages: 400 })]);
    await page.goto('/c/atelier/replays?job=2');
    await page.getByTestId('replay-cancel').click();
    await wholeInColumn(page.getByTestId('replay-cancel-ask'));
  });

  test('a cancellation asked, then a past date posed and removed: the confirmation is gone', async ({ page }) => {
    await pose(page, [job(2, { state: 'running', done_messages: 400 })]);
    await page.goto('/c/atelier/replays?job=2');
    await page.getByTestId('replay-cancel').click();
    await expect(page.getByTestId('replay-cancel-ask')).toBeVisible();
    await page.evaluate((at) => {
      history.pushState({}, '', `/c/atelier/replays?job=2&at=${at}`);
      dispatchEvent(new PopStateEvent('popstate'));
    }, PAST());
    await expect(page.getByTestId('replay-cancel')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('replay-cancel-ask')).toHaveCount(0);
    await page.evaluate(() => {
      history.pushState({}, '', '/c/atelier/replays?job=2');
      dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(page.getByTestId('replay-cancel')).not.toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('replay-cancel-ask')).toHaveCount(0);
  });

  test('the form of a replay is in the content, its button of validation in the window at 1280 px', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await pose(page, []);
    await page.goto('/c/atelier/replays?start=orders');
    const form = page.getByTestId('replay-start');
    await expect(form).toBeVisible();
    await expect(page.getByTestId('side-panel').getByTestId('replay-start')).toHaveCount(0);
    await expect(page.getByTestId('action-preview-button')).toBeInViewport();
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(wide, 'horizontal overflow').toBeLessThanOrEqual(0);
  });

  test('a past date: the gestures of a replay stay, shut, with the reason, and open no confirmation', async ({ page }) => {
    await pose(page, [job(2, { state: 'running', done_messages: 400 }), job(1, { state: 'paused', done_messages: 400 })]);
    for (const [id, gest] of [[2, 'replay-pause'], [1, 'replay-resume']] as const) {
      await page.goto(`/c/atelier/replays?job=${id}&at=${PAST()}`);
      const sheet = page.getByTestId('replay-job');
      for (const g of [gest, 'replay-cancel']) {
        const b = sheet.getByTestId(g);
        await expect(b).toBeVisible();
        await expect(b).toHaveAttribute('aria-disabled', 'true');
        await expect(b).toHaveAttribute('title', /revenez à Maintenant/);
        await b.click({ force: true });
      }
      await expect(sheet.getByTestId('replay-cancel-ask')).toHaveCount(0);
    }
  });

  test('a masking that cannot be read, for an account that may read it: no form, the reason is said', async ({ page }) => {
    await pose(page, []);
    await page.route('**/api/v1/clusters/atelier/topics/orders/masking', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/atelier/replays?start=orders');
    await expect(page.getByTestId('replay-start-failed')).toBeVisible();
    await expect(page.getByTestId('replay-by-offsets')).toHaveCount(0);
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a topic that cannot be read: no form either', async ({ page }) => {
    await pose(page, []);
    await page.route('**/api/v1/clusters/atelier/topics/orders', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/atelier/replays?start=orders');
    await expect(page.getByTestId('replay-start-failed')).toBeVisible();
    await expect(page.getByTestId('replay-by-offsets')).toHaveCount(0);
  });
});

test.describe('état et « Que faire ? »', () => {
  const pill = (page: Page) => page.getByTestId('state-pill');

  test('a replay paused on an error: the state is bad, the advice leads to its sheet', async ({ page }) => {
    await pose(page, [job(4, { state: 'paused', reason: 'error: broker unreachable', done_messages: 100 }), job(3, { source: 'paiements' })]);
    await page.goto('/c/atelier/replays');
    await expect(pill(page)).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('replays-advice-error')).toBeVisible();
    await page.getByTestId('replays-advice-error-link').click();
    await expect(page).toHaveURL(/job=4/);
    await expect(page.getByTestId('replay-job')).toBeVisible();
  });

  test('offsets lost, as the server counts them: the state warns, the advice leads to the sheet that holds the count', async ({ page }) => {
    await pose(page, [job(5, { lost: 12 }), job(3, { source: 'paiements' })]);
    await page.goto('/c/atelier/replays');
    await expect(pill(page)).toHaveAttribute('data-niveau', 'warn');
    await expect(page.getByTestId('replays-advice-lost')).toContainText('12');
    await page.getByTestId('replays-advice-lost-link').click();
    await expect(page).toHaveURL(/job=5/);
  });

  test('every replay done and nothing lost: the state is sound and the advice says nothing waits', async ({ page }) => {
    await pose(page, [job(3)]);
    await page.goto('/c/atelier/replays');
    await expect(pill(page)).toHaveAttribute('data-niveau', 'ok');
    await expect(page.getByTestId('replays-advice-calm')).toBeVisible();
    await expect(page.getByTestId('replays-advice-error')).toHaveCount(0);
  });

  test('a silent source (the reading fails with an old one in hand): the state is mute and the advice says the last reading', async ({ page }) => {
    let broken = false;
    await page.route('**/api/v1/clusters/atelier/replays**', (route) => (broken ? route.fulfill({ status: 500, json: { error: 'down' } }) : route.fulfill({ json: { items: [job(3)] } })));
    await page.goto('/c/atelier/replays');
    await expect(pill(page)).toHaveAttribute('data-niveau', 'ok');
    broken = true;
    // The page reads again by itself: the wait is for the state.
    await expect(pill(page)).toHaveAttribute('data-niveau', 'mute', { timeout: 30_000 });
    await expect(page.getByTestId('replays-advice-mute')).toContainText('dernière lecture');
  });

  test('a replay asked by job= that does not exist keeps its sentence', async ({ page }) => {
    await pose(page, [job(3)]);
    // Registered last, it answers first.
    await page.route('**/api/v1/clusters/atelier/replays/99**', (route) => route.fulfill({ status: 404, json: { code: 'not_found', error: 'not found' } }));
    await page.goto('/c/atelier/replays?job=99');
    await expect(page.getByTestId('replay-unknown')).toContainText('99');
  });
});

test.describe('critères de l’écran', () => {
  const open = async (page: Page) => {
    await pose(page, [job(4, { state: 'paused', reason: 'error: broker unreachable', done_messages: 100 }), job(3, { source: 'paiements' })]);
    await page.goto('/c/atelier/replays');
    await expect(page.getByTestId('action-bar')).toBeVisible();
    await expect(page.getByTestId('replays-block-flow')).toBeVisible();
  };

  test('1440 x 900: the bar is wholly in the first screen and the flow starts in it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const bar = (await page.getByTestId('action-bar').boundingBox())!;
    const flow = (await page.getByTestId('replays-block-flow').boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(900);
    expect(flow.y, 'top of the flow').toBeLessThan(900);
  });

  test('1440 x 900: 35 commands at most in the first screen, the flow aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="replays-block-flow"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1280 px: no horizontal scroll of the page', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await open(page);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(wide, 'horizontal overflow').toBeLessThanOrEqual(0);
  });
});
