import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { topicAct } from './donnees-helpers';
import { crossingUrl } from './conso-helpers';

// The catch-up (v25, point 4 of the frame): one formula everywhere, the lag over what is read less what is produced for the longest
// of the topics of a group, with its base said beside it. The cluster `banc` (the preset `small`, without script: on `demo`, analytics starts again 12 minutes into a replay of 15 played in 30 s): clickstream-agg reads 30 msg/s of
// a topic that is written at 60 (it does not catch up), analytics has no member (stopped), billing is up to date. The simulator has
// no habit (12 hours of history at most, the usual speed needs 4 days): the hypothesis is proved on the server (Go) and, for what
// the screen does with it, on an answer of the route completed here (the helper `answering`).

test.beforeEach(async ({ page }) => {
  await login(page);
});

type Group = { summary: { catchup?: { state: string; eta_ms?: number; read?: number; produced?: number; hypothesis?: unknown; topic?: string }; verdict?: { name: string; proofs: unknown[] } } };

/** The route of a group, as the server gives it, once the state is the one asked for (the simulator takes a few readings). */
const settled = (page: Page, group: string, state: string) =>
  expect
    .poll(async () => ((await (await page.request.get(`/api/v1/clusters/banc/groups/${group}`)).json()) as Group).summary.catchup?.state, { timeout: 90_000, intervals: [1000] })
    .toBe(state);

/** The page of a group on an answer of the route that `patch` has completed: what the screen does with a figure the simulator cannot give. */
async function answering(page: Page, group: string, patch: (g: Group) => void) {
  await page.route(new RegExp(`/api/v1/clusters/banc/groups/${group}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = (await res.json()) as Group;
    patch(body);
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(`/c/banc/g/${group}?view=topics`);
}

test('a group that does not catch up says so with its base, and says why it has no hypothesis', async ({ page }) => {
  test.setTimeout(120_000);
  await settled(page, 'clickstream-agg', 'never');
  await page.goto('/c/banc/g/clickstream-agg?view=topics');
  const figure = page.getByTestId('group-catchup');
  await expect(figure).toContainText('ne rattrape pas');
  await expect(figure).toContainText('Rattrapage estimé');
  // The base, over the window the speeds are computed over (24 readings live), and a tooltip that explains it.
  const base = page.getByTestId('group-catchup-base');
  await expect(base).toContainText(/au rythme actuel : 30 msg\/s lus, 6\d msg\/s produits \(sur 24 relevés\)/);
  await expect(base).toHaveAttribute('title', /fenêtre glissante des 24 derniers relevés/);
  // No usual speed in the history of the simulator: no hypothesis, and the sentence says why.
  await expect(page.getByTestId('group-catchup-hypothesis')).toHaveCount(0);
  await expect(page.getByTestId('group-catchup-note')).toHaveText(/Pas d’hypothèse : pas d’habitude connue/);
  await expect(figure).toHaveAttribute('data-state', 'never');
});

test('a group up to date says so, a stopped one has a dash and a sentence', async ({ page }) => {
  test.setTimeout(120_000);
  await settled(page, 'billing', 'up_to_date');
  await page.goto('/c/banc/g/billing?view=topics');
  await expect(page.getByTestId('group-catchup')).toContainText('à jour');
  await expect(page.getByTestId('group-catchup-base')).toHaveCount(0);
  await expect(page.getByTestId('group-catchup-hypothesis')).toHaveCount(0);

  await settled(page, 'analytics', 'stopped');
  await page.goto('/c/banc/g/analytics?view=topics');
  const figure = page.getByTestId('group-catchup');
  await expect(figure.locator('b')).toHaveText('—');
  await expect(page.getByTestId('group-catchup-note')).toHaveText(/Consumer group arrêté : rien n’est lu, pas d’estimation/);
  await expect(figure).toHaveAttribute('data-state', 'stopped');
});

test('a time is given with its base and never with a hypothesis', async ({ page }) => {
  test.setTimeout(120_000);
  await answering(page, 'billing', (g) => {
    g.summary.catchup = { state: 'eta', eta_ms: 840_000, read: 1200, produced: 900, topic: 'orders', hypothesis: { eta_ms: 1, read_p95: 5, produced: 4, days: 7 } };
  });
  const figure = page.getByTestId('group-catchup');
  // The time is followed by the hour it ends at (« · vers 11:02 ») when the reading is dated.
  await expect(figure.locator('b')).toHaveText(/^≈ 14 min( · vers \d{2}:\d{2})?$/);
  await expect(page.getByTestId('group-catchup-base')).toContainText('1,2 k msg/s lus, 900 msg/s produits');
  await expect(page.getByTestId('group-catchup-hypothesis')).toHaveCount(0);
});

test('a hypothesis has its own dashed frame, its base and the word "hypothèse"', async ({ page }) => {
  test.setTimeout(120_000);
  await answering(page, 'billing', (g) => {
    g.summary.catchup = { state: 'never', topic: 'orders', read: 640, produced: 900, hypothesis: { eta_ms: 7_800_000, read_p95: 1100, produced: 900, days: 7 } };
  });
  const figure = page.getByTestId('group-catchup');
  await expect(figure.locator('b').first()).toHaveText('ne rattrape pas');
  await expect(page.getByTestId('group-catchup-base')).toContainText('640 msg/s lus, 900 msg/s produits');
  const hyp = page.getByTestId('group-catchup-hypothesis');
  await expect(hyp).toContainText('hypothèse');
  await expect(page.getByTestId('group-catchup-hypothesis-line')).toHaveText('à sa vitesse habituelle (p95 sur 7 j) : environ 2 h 10');
  await expect(hyp).toContainText('base : 1,1 k msg/s lus (p95 sur 7 j), 900 msg/s produits (sur 24 relevés)');
  expect((await hyp.evaluate((e) => getComputedStyle(e).borderTopStyle))).toBe('dashed');
  // Two lines of figures in the frame at most: the time and its speed, not a third.
  await expect(page.getByTestId('group-catchup-note')).toHaveCount(0);
});

test('a hypothesis of a group of several topics says it is the whole group, with the production of all its topics, beside the base of one topic', async ({ page }) => {
  test.setTimeout(120_000);
  await answering(page, 'billing', (g) => {
    g.summary.catchup = { state: 'never', topic: 'orders', read: 640, produced: 900, hypothesis: { eta_ms: 7_800_000, read_p95: 1100, produced: 2100, topics: 3, days: 7 } };
  });
  // The base is of one topic, named; the hypothesis is of the whole group and names its own production.
  await expect(page.getByTestId('group-catchup-base')).toContainText('sur orders : 640 msg/s lus, 900 msg/s produits');
  await expect(page.getByTestId('group-catchup-hypothesis')).toContainText('tous les topics du consumer group');
  await expect(page.getByTestId('group-catchup-hypothesis')).toContainText('2,1 k msg/s produits par les 3 topics qu’il lit');
});

test('a group that reads what is produced keeps pace: no time, no "ne rattrape pas", no hypothesis, its base said', async ({ page }) => {
  test.setTimeout(120_000);
  await answering(page, 'billing', (g) => {
    g.summary.catchup = { state: 'keeping_pace', topic: 'orders', read: 57.8, produced: 57.9, hypothesis: { eta_ms: 1, read_p95: 5, produced: 4, topics: 1, days: 7 } };
    g.summary.verdict = { name: 'healthy', proofs: [{ code: 'keeping_pace', text: 'Keeping pace.', values: { lag: 6000, topic: 'orders', read: 57.8, produced: 57.9 } }] };
  });
  const figure = page.getByTestId('group-catchup');
  await expect(figure.locator('b').first()).toHaveText('suit la production');
  await expect(figure).toHaveAttribute('data-state', 'keeping_pace');
  await expect(page.getByTestId('group-catchup-base')).toContainText('58 msg/s lus, 58 msg/s produits');
  await expect(page.getByTestId('group-catchup-note')).toHaveText(/retard stable/);
  await expect(page.getByTestId('group-catchup-hypothesis')).toHaveCount(0);
  await expect(page.getByText('ne rattrape pas')).toHaveCount(0);
});

test('in the list, a group that keeps pace says so with its base, between the times and the groups up to date', async ({ page }) => {
  test.setTimeout(120_000);
  await page.route(/\/api\/v1\/clusters\/banc\/groups\?/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const g of body.items as { name: string; catchup?: unknown }[]) {
      if (g.name === 'billing') g.catchup = { state: 'keeping_pace', read: 57.8, produced: 57.9, topic: 'orders' };
    }
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/banc/org?tab=groups&as=table');
  const cell = page.getByTestId('org-groups').locator('tbody tr').filter({ hasText: 'billing' }).first().getByTestId('org-group-catchup');
  await expect(cell.locator('b')).toHaveText('suit la production');
  await expect(cell).toContainText('retard stable');
  await expect(cell).toContainText('58 msg/s lus · 58 msg/s produits');
  await expect(cell).toHaveAttribute('data-state', 'keeping_pace');
  // The words are in both languages.
  await prefs(page).lang('en');
  await expect(cell.locator('b')).toHaveText('keeps pace');
  await prefs(page).lang('fr');
});

test('a usual speed that does not exceed what is produced says so, in place of a time', async ({ page }) => {
  test.setTimeout(120_000);
  await answering(page, 'billing', (g) => {
    g.summary.catchup = { state: 'never', topic: 'orders', read: 640, produced: 900, hypothesis: { read_p95: 800, produced: 900, days: 5 } };
  });
  await expect(page.getByTestId('group-catchup-hypothesis-line')).toHaveText('même à sa vitesse habituelle (p95 sur 7 j : 800 msg/s lus), il ne rattrape pas');
});

test('the verdict of a group that catches up says what its time rests on', async ({ page }) => {
  test.setTimeout(120_000);
  await answering(page, 'billing', (g) => {
    g.summary.verdict = { name: 'healthy', proofs: [{ code: 'catching_up', text: 'Catching up.', values: { lag: 6000, eta_ms: 120_000, topic: 'orders', read: 60, produced: 10 } }] };
  });
  await expect(page.getByTestId('group-verdict')).toContainText('environ 2 min (il lit 60 msg/s pour 10 msg/s produits)');
});

// --- the list of the groups ---------------------------------------------------------------------------

type Row = { name: string; catchup?: { state: string } };

/** The groups of the list as the server sorts them by catch-up, once the four of the simulator have theirs. */
const listed = (page: Page) =>
  expect
    .poll(async () => ((await (await page.request.get('/api/v1/clusters/banc/groups?sort=catchup&limit=100')).json()).items as Row[]).map((g) => `${g.name}:${g.catchup?.state}`), {
      timeout: 90_000,
      intervals: [1000],
    })
    .toEqual(['clickstream-agg:never', expect.stringMatching(/:up_to_date$/), expect.stringMatching(/:up_to_date$/), 'analytics:stopped']);

test('the list has a column of catch-up, the groups that do not catch up first, the dashes last', async ({ page }) => {
  test.setTimeout(120_000);
  await listed(page);
  await page.goto('/c/banc/org?tab=groups&as=table');
  const table = page.getByTestId('org-groups');
  await expect(table.locator('thead th', { hasText: 'Rattrapage' })).toBeVisible();
  const rows = table.locator('tbody tr');
  const cell = (name: string) => rows.filter({ hasText: name }).first().getByTestId('org-group-catchup');
  await expect(cell('clickstream-agg').locator('b')).toHaveText('ne rattrape pas');
  await expect(cell('clickstream-agg')).toContainText('pas d’habitude connue');
  await expect(cell('analytics').locator('b')).toHaveText('—');
  await expect(cell('analytics')).toContainText('arrêté : pas d’estimation');
  await expect(cell('billing').locator('b')).toHaveText('à jour');

  // The sort: the first click puts the groups that do not catch up first, the second reverses it; the dash stays last either way.
  const names = () => table.locator('tbody td[data-col="name"]').allInnerTexts();
  await page.getByTestId('sort-catchup').click();
  await expect.poll(async () => (await names())[0]).toBe('clickstream-agg');
  expect((await names()).at(-1)).toBe('analytics');
  await page.getByTestId('sort-catchup').click();
  await expect.poll(async () => (await names())[0]).not.toBe('clickstream-agg');
  expect((await names()).at(-1)).toBe('analytics');
  expect((await names()).at(-2)).toBe('clickstream-agg');
  // The head of the column says the formula, and over which window.
  await table.locator('thead th', { hasText: 'Rattrapage' }).hover();
  await expect(page.locator('#tip-bubble')).toContainText(/Retard ÷ \(lecture − production\)[\s\S]*24 derniers relevés/);
});

test('in the list, the time is in bold with its base under it, the hypothesis in its own words', async ({ page }) => {
  test.setTimeout(120_000);
  await page.route(/\/api\/v1\/clusters\/banc\/groups\?/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const g of body.items as { name: string; health?: string; catchup?: unknown }[]) {
      if (g.name === 'billing') g.catchup = { state: 'eta', eta_ms: 840_000, read: 1200, produced: 900, topic: 'orders' };
      if (g.name === 'clickstream-agg') g.catchup = { state: 'never', read: 640, produced: 900, hypothesis: { eta_ms: 7_800_000, read_p95: 1100, produced: 900, days: 7 } };
      if (g.name === 'analytics') g.catchup = { state: 'unknown' };
    }
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/banc/org?tab=groups&as=table');
  const cell = (name: string) => page.getByTestId('org-groups').locator('tbody tr').filter({ hasText: name }).first().getByTestId('org-group-catchup');
  // The time is in bold, and since v30 the hour it ends at (the date of the reading plus the time) follows it in the same line.
  // Strict: a date that does not compute (« vers NaN:NaN ») must fail, a substring would let it through.
  await expect(cell('billing').locator('b')).toHaveText(/^≈ 14 min · vers (\S+ )?\d{2}:\d{2}$/);
  await expect(cell('billing')).toContainText('1,2 k msg/s lus · 900 msg/s produits');
  await expect(cell('clickstream-agg').locator('b')).toHaveText('ne rattrape pas');
  await expect(cell('clickstream-agg')).toContainText('hypothèse : environ 2 h 10 à sa vitesse habituelle (p95 sur 7 j)');
  // Never a base and a hypothesis at once in a cell: two figures at most.
  await expect(cell('clickstream-agg')).not.toContainText('produits');
  await expect(cell('analytics').locator('b')).toHaveText('—');
  await expect(cell('analytics')).toContainText('vitesse pas encore mesurée');
});

test('a family of topics says when its groups catch up, in the column of its state', async ({ page }) => {
  test.setTimeout(120_000);
  await listed(page);
  await page.goto('/c/banc/org?as=table');
  const families = page.getByTestId('org-families');
  const state = (name: string) => families.locator('tbody tr').filter({ hasText: name }).first().locator('td[data-col="state"]');
  await expect(state('clickstream')).toHaveText('ne rattrape pas');
  await expect(state('orders')).toHaveText('arrêté');
});

// --- the other screens -----------------------------------------------------------------------------------

test('the reading of a topic by a group says its catch-up under its base, and names the lag in time for what it is', async ({ page }) => {
  test.setTimeout(120_000);
  await settled(page, 'clickstream-agg', 'never');
  await page.goto(crossingUrl('banc', 'clickstream-agg', 'clickstream'));
  await expect(page.getByTestId('crossing-catchup')).toHaveText('ne rattrape pas');
  await expect(page.getByTestId('crossing-catchup-base')).toContainText(/au rythme actuel : 30 msg\/s lus, 6\d msg\/s produits/);
  // Live, the age of the oldest unread is known and has its own label; the estimate of the delay is never called a catch-up.
  await expect(page.getByTestId('crossing-delay').locator('xpath=following-sibling::span')).toHaveText('Âge du plus ancien non lu');
  await page.goto(crossingUrl('banc', 'billing', 'orders'));
  await expect(page.getByTestId('crossing-catchup')).toHaveText('à jour');
});

test('the groups that read a topic have a column of catch-up beside their lag in time', async ({ page }) => {
  test.setTimeout(120_000);
  await settled(page, 'clickstream-agg', 'never');
  await page.goto('/c/banc/t/clickstream?tab=consumers&view=table');
  const table = page.getByTestId('consumers');
  await expect(table).toBeVisible({ timeout: 30_000 });
  await expect(table.locator('thead th')).toContainText(['Consumer group', 'État', 'Membres', 'Lu', 'Retard en messages', 'Retard en temps', 'Rattrapage']);
  const cell = page.getByTestId('consumer-clickstream-agg').getByTestId('consumer-catchup');
  await expect(cell).toHaveText('ne rattrape pas');
  await cell.hover();
  await expect(page.locator('#tip-bubble')).toContainText('au rythme actuel : 30 msg/s lus');
  await expect(page.locator('#tip-bubble')).toContainText('24 derniers relevés');
});

test('the ribbon of a group in the flow says its catch-up and its base, the node the word', async ({ page }) => {
  test.setTimeout(120_000);
  await settled(page, 'clickstream-agg', 'never');
  await page.goto('/c/banc/flow');
  await expect(page.getByTestId('flow-node-gf:clickstream')).toContainText('ne rattrape pas');
  const ribbon = page.locator('[data-testid="flow-link"][data-target="gf:clickstream"]').first();
  const box = await ribbon.boundingBox();
  await page.mouse.move((box?.x ?? 0) + (box?.width ?? 0) / 2, (box?.y ?? 0) + (box?.height ?? 0) / 2);
  const tip = page.getByTestId('flow-tip');
  await expect(tip).toContainText('Rattrapage : ne rattrape pas');
  await expect(tip).toContainText(/au rythme actuel : 30 msg\/s lus, 6\d msg\/s produits/);
  // The delay is not worded as a catch-up any more.
  await expect(tip).not.toContainText('Rattrapage estimé');
});

test('aligning the groups of a topic shows when each catches up, and the lag in time under its name', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto('/c/atelier/t/clickstream');
  await topicAct(page, 'topic-align-action');
  const ref = page.getByTestId('align-ref-clickstream-agg');
  await expect(ref.getByTestId('align-catchup-clickstream-agg')).toHaveText('ne rattrape pas', { timeout: 90_000 });
  await ref.getByTestId('align-catchup-clickstream-agg').hover();
  await expect(page.locator('#tip-bubble')).toContainText('30 msg/s lus');
});
