import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// v34, lot P4a (r2): the state of the reassignments and its advice, read from the list of the jobs that the page already reads. The real answer of the list is
// fetched, then changed: the jobs over are kept, the one a case needs is added (the simulator has no job that lasts).

test.beforeEach(async ({ page }) => {
  await login(page);
});

const url = '/api/v1/clusters/atelier';
const ID = 9001;

const posed = (extra: Record<string, unknown>) => ({
  id: ID,
  cluster: 'atelier',
  kind: 'placement.move',
  target: 'orders',
  actor: 'admin',
  state: 'running',
  rate: 1048576,
  brokers: [],
  created: 1,
  updated: 1,
  counts: { pending: 3 },
  bytes: { pending: 1024 },
  ...extra,
});

/** The list as the server serves it, with the jobs still running taken out and, when given, one posed job; its sheet is answered for the page that opens it. */
async function serve(page: Page, add?: Record<string, unknown>) {
  await page.route(new RegExp(`${url}/moves(\\?|$)`), async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const res = await route.fetch();
    const body = await res.json();
    const kept = (body.items ?? []).filter((j: { state: string }) => j.state === 'done' || j.state === 'cancelled');
    return route.fulfill({ response: res, json: { ...body, items: add ? [posed(add), ...kept] : kept } });
  });
  if (add) await page.route(`**${url}/moves/${ID}*`, (r) => r.fulfill({ json: { job: posed(add), items: [] } }));
}

// The state is the answer at the head of the screen; the cap is in the column of the job.
const verdict = (page: Page) => page.getByTestId('moves-indicators-verdict');
const figure = (page: Page, id: string) => page.getByTestId(`moves-${id}`);
// A finished job, posed: nothing under way, whatever the other specs left.
const over = { state: 'done', ended: 2, updated: 2, counts: { done: 3 }, bytes: { done: 1024 } };
// A receiver held by the cap of the job, and the progress that carries it.
const held = { broker: 2, host: 'h2', rack: 'a', partitions: 4, moving: 1, pending: 2, done: 1, failed: 0, total_bytes: 4 * 1024 ** 2, copied_bytes: 1024 ** 2, rate: 1572864, end_ms: Date.UTC(2030, 0, 1, 12, 34), pace: 'capped' };
const measured = { bytes_known: true, to_copy: 4 * 1024 ** 2, copied: 1024 ** 2, receivers: [held], eta: { state: 'running', rate: 1572864, rate_per_receiver: 1572864, receivers: 1, window_s: 600, end_ms: Date.UTC(2030, 0, 1, 12, 34) } };

test('state: no job running says there is nothing to do', async ({ page }) => {
  await serve(page, over);
  // No broker empty nor apart, whatever the placement that the other specs left: the server says it, the screen compares nothing.
  await page.route(`**${url}/brokers/lot*`, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const brokers = (body.brokers ?? []).map((b: Record<string, unknown>) => (b.state === 'empty' ? { ...b, state: 'ok' } : b));
    return route.fulfill({ response: res, json: { ...body, brokers, odd: [] } });
  });
  await page.goto('/c/atelier/moves');
  await expect(verdict(page)).toContainText('Aucune partition ne se déplace');
  await expect(page.getByTestId('moves-advice')).toContainText('Rien');
  await expect(verdict(page)).not.toContainText('plafond');
  await expect(page.getByTestId('move-rate')).toHaveCount(0);
});

test('state: a running job says its cap, a balance of the leaders says it runs without one', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, progress: measured }]);
  await expect(verdict(page)).toContainText('ralenti par son plafond');
  await expect(page.getByTestId('state-pill')).toContainText('Une réassignation en cours');
  await expect(page.getByTestId('move-rate')).toHaveValue('1');
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: { kind: 'placement.leaders' } }]);
  await expect(page.getByTestId('state-pill')).toContainText('Une réassignation en cours');
  await expect(verdict(page)).not.toContainText('plafond');
  await expect(page.getByTestId('move-rate')).toHaveCount(0);
});

test('state: a paused job says it is paused, and no cap while it is', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, extra: { state: 'paused', reason: 'operator' }, progress: measured }]);
  await expect(verdict(page)).toContainText('En pause');
  await expect(page.getByTestId('state-pill')).toContainText('Réassignation en pause');
  await expect(verdict(page)).not.toContainText('plafond');
  await expect(page.getByTestId('move-faster')).toHaveCount(0);
});

test('state: a job whose estimate says it stalled says it no longer moves', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, progress: { eta: { state: 'stalled', rate: 0, rate_per_receiver: 0, receivers: 1, window_s: 600 } } }]);
  await expect(verdict(page)).toContainText('La copie n’avance plus');
  await expect(page.getByTestId('state-pill')).not.toContainText('Aucune');
});

// v34 P4a r4: the figures at the head, on a posed job and its posed progress.
test('strip: a running job fills the figures at the head, each with its unit or its label, and the cap is in the column', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, extra: { counts: { done: 1, pending: 3 }, bytes: { done: 1024 ** 2, pending: 3 * 1024 ** 2 } }, progress: measured }]);
  await expect(page.getByTestId('state-pill')).toContainText('Une réassignation en cours');
  await expect(figure(page, 'parts')).toContainText('1 sur 4');
  await expect(figure(page, 'parts')).toContainText('partitions');
  await expect(figure(page, 'left')).toContainText('3 Mio');
  await expect(figure(page, 'left')).toContainText('restent à copier');
  await expect(figure(page, 'rate')).toContainText('1,5 Mio/s');
  await expect(figure(page, 'end')).toContainText('fin estimée');
  await expect(verdict(page)).toContainText('25 % copiés');
  await expect(page.getByTestId('move-rate')).toHaveValue('1');
});

test('strip: the figure of the failures goes to them in the table, and the table of the job is one view away', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, extra: { counts: { failed: 1, pending: 3 } } }]);
  const href = await figure(page, 'failed').getAttribute('href');
  const u = new URL(href!, 'http://x');
  expect([u.pathname, u.searchParams.get('job'), u.searchParams.get('view'), u.searchParams.get('state')]).toEqual(['/c/atelier/moves', String(ID), 'table', 'failed']);
  await page.getByTestId('moves-view-table').click();
  await expect(page).toHaveURL(/view=table/);
  await expect(page.getByTestId('move-parts')).toHaveAttribute('data-view', 'list');
});

test('strip: no job running says « none », with no figure left as a dash', async ({ page }) => {
  await serve(page, over);
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('state-pill')).toContainText('Aucune réassignation en cours');
  await expect(verdict(page)).toContainText('Aucune partition ne se déplace');
  for (const id of ['parts', 'left', 'rate', 'end']) await expect(figure(page, id)).toHaveCount(0);
});

// v34 P4a r6-r9: the jobs block, on the axis of the past jobs. The view in time is the office; the switch and the address (`view`) bring the table.
test('jobs block: the timeline is the office, the switch shows the table and each job is a link to its sheet', async ({ page }) => {
  await serve(page, over);
  await page.goto('/c/atelier/moves?by=past');
  await expect(page.getByTestId('moves-timeline')).toBeVisible();
  await expect(page.getByTestId('moves-list')).toHaveCount(0);
  await expect(page.getByTestId('moves-view-timeline')).toHaveAttribute('aria-pressed', 'true');
  const link = page.getByTestId(`moves-job-${ID}`);
  await expect(link).toHaveAttribute('href', new RegExp(`job=${ID}`));
  await expect(page.getByTestId(`moves-timeline-row-${ID}`)).toHaveAttribute('data-state', 'done');
  await page.getByTestId('moves-view-table').click();
  await expect(page).toHaveURL(/view=table/);
  await expect(page.getByTestId('moves-list')).toBeVisible();
  await expect(page.getByTestId(`move-row-${ID}`)).toBeVisible();
  await expect(page.getByTestId(`move-row-${ID}`)).toContainText('Fini');
  await expect(page.getByTestId('moves-timeline')).toHaveCount(0);
  await page.getByTestId('moves-view-timeline').click();
  await expect(page).not.toHaveURL(/view=/);
  await expect(page.getByTestId('moves-timeline')).toBeVisible();
});

test('jobs block: the job shown is the running one, else the last of the list; a click on a job of the timeline poses it', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, extra: over }, { id: ID2, extra: over }]);
  await expect(page.getByTestId(`moves-job-${ID}`)).toHaveAttribute('aria-current', 'true');
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID2, extra: over }, { id: ID }]);
  await expect(page.getByTestId('move-job')).toHaveAttribute('data-job', String(ID));
  await page.getByTestId('moves-axis-past').click();
  await page.getByTestId(`moves-job-${ID2}`).click();
  await expect(page).toHaveURL(new RegExp(`job=${ID2}`));
  await expect(page.getByTestId('move-job')).toHaveAttribute('data-job', String(ID2));
});

test('jobs block: the address asks for the table, or for the timeline of a period', async ({ page }) => {
  await serve(page, over);
  await page.goto('/c/atelier/moves?as=table');
  await expect(page.getByTestId('moves-list')).toBeVisible();
  await expect(page.getByTestId('moves-view-table')).toHaveAttribute('aria-pressed', 'true');
  await page.goto('/c/atelier/moves?by=past&at=1000000&win=1h');
  await expect(page.getByTestId('moves-view-timeline')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('moves-at-note')).toBeVisible();
});

test('jobs block: with no job at all there is neither the timeline nor the switch', async ({ page }) => {
  await page.route(new RegExp(`${url}/moves(\\?|$)`), async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const res = await route.fetch();
    return route.fulfill({ response: res, json: { ...(await res.json()), items: [] } });
  });
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('moves-empty')).toBeVisible();
  await expect(page.getByTestId('moves-timeline')).toHaveCount(0);
  await expect(page.getByTestId('moves-view-timeline')).toHaveCount(0);
  await expect(page.getByTestId('moves-view-table')).toHaveCount(0);
});

// v34 P4a r12-r13: the gestures of the job, now in the sheet of the right column. The jobs are posed (ids 9001, 9002), on the cluster of the case: the list is the real one
// with only the posed jobs, the sheet of each is answered with its own progress, and the commands are posed routes (counted, refused or held). Nothing is read of the jobs of other specs.
const ID2 = 9002;
const GESTURES = ['move-pause', 'move-resume', 'move-retry', 'move-undo', 'move-cancel'];

interface Case {
  id: number;
  extra?: Record<string, unknown>;
  progress?: Record<string, unknown>;
}

async function pose(page: Page, cluster: string, jobs: Case[]) {
  const base = `/api/v1/clusters/${cluster}`;
  const made = jobs.map((j) => ({ ...posed(j.extra ?? {}), id: j.id, cluster }));
  await page.route(new RegExp(`${base}/moves(\\?|$)`), async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const res = await route.fetch();
    return route.fulfill({ response: res, json: { ...(await res.json()), items: made } });
  });
  for (const [i, j] of jobs.entries()) {
    const progress = { copied: 0, to_copy: 0, bytes_known: false, throttle: 0, samples: [], ...j.progress };
    await page.route(`**${base}/moves/${j.id}?*`, (r) => r.fulfill({ json: { job: made[i], items: [], progress } }));
    await page.route(`**${base}/moves/${j.id}`, (r) => r.fulfill({ json: { job: made[i], items: [], progress } }));
  }
}

async function show(page: Page, cluster: string, jobs: Case[], query = '') {
  await pose(page, cluster, jobs);
  await page.goto(`/c/${cluster}/moves${query}`);
  await expect(page.getByTestId('move-sheet')).toBeVisible({ timeout: 20_000 }); // the first drawing of a page under load
}

/** As show, for a test that measures: the page is opened once the read of the posed job has been answered (the answer is awaited, not a delay), then the sheet and the figures at the head are waited for. */
async function showRead(page: Page, cluster: string, jobs: Case[]) {
  await pose(page, cluster, jobs);
  const read = page.waitForResponse((r) => r.url().includes(`/clusters/${cluster}/moves/${jobs[0].id}`));
  await page.goto(`/c/${cluster}/moves`);
  await read;
  await expect(page.getByTestId('move-sheet')).toBeVisible();
  await expect(page.getByTestId('moves-indicators-verdict')).toBeVisible();
}

async function expectGestures(page: Page, offered: string[]) {
  for (const g of GESTURES) await expect(page.getByTestId('move-sheet').getByTestId(g)).toHaveCount(offered.includes(g) ? 1 : 0);
}

const healthy = { pause: { total: 0, partitions: [], healthy_since: 1, now: '' } };
const asReader = async (page: Page) => {
  await page.context().clearCookies();
  await login(page, 'lecteur');
};

test('gestures, reader: no gesture on a running job, the sheet says it is read-only', async ({ page }) => {
  await asReader(page);
  await show(page, 'atelier', [{ id: ID }]);
  await expectGestures(page, []);
  await expect(page.getByTestId('move-readonly')).toBeVisible();
});

test('gestures, reader: a job paused for the health has no resume, neither in the sheet nor under the pause', async ({ page }) => {
  await asReader(page);
  await show(page, 'atelier', [{ id: ID, extra: { state: 'paused', reason: 'under_min_isr:1' }, progress: healthy }]);
  await expectGestures(page, []);
  await expect(page.getByTestId('move-healthy')).toBeVisible();
  await expect(page.getByTestId('move-healthy-resume')).toHaveCount(0);
});

test('gestures, closed cluster: only the cancel is offered, its question sends one cancel on yes, and no « read-only » is said', async ({ page }) => {
  const sent: string[] = [];
  await page.route('**/api/v1/clusters/demo/moves/*/cancel', (r) => {
    sent.push(r.request().url());
    return r.fulfill({ status: 204 });
  });
  await show(page, 'demo', [{ id: ID }]);
  await expectGestures(page, ['move-cancel']);
  await expect(page.getByTestId('move-readonly')).toHaveCount(0);
  await page.getByTestId('move-cancel').click();
  await expect(page.getByTestId('move-cancel-ask')).toBeVisible();
  expect(sent).toHaveLength(0);
  await page.getByTestId('move-cancel-yes').click();
  await expect.poll(() => sent.length).toBe(1);
  expect(sent[0]).toMatch(new RegExp(`/moves/${ID}/cancel$`));
  await expect(page.getByTestId('move-cancel-ask')).toHaveCount(0);
  expect(sent).toHaveLength(1);
});

test('gestures, closed cluster: a paused job has no resume, a finished one no retry nor undo, and the pause for the health no resume', async ({ page }) => {
  await show(page, 'demo', [{ id: ID, extra: { state: 'paused', reason: 'under_min_isr:1' }, progress: healthy }]);
  await expectGestures(page, ['move-cancel']);
  await expect(page.getByTestId('move-healthy')).toBeVisible();
  await expect(page.getByTestId('move-healthy-resume')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'demo', [{ id: ID, extra: { state: 'done', ended: 2, counts: { done: 1, failed: 1 } } }]);
  await expectGestures(page, []);
});

test('gestures, open cluster: pause on a running job, resume on a paused one, retry and undo on a finished one', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID }]);
  await expectGestures(page, ['move-pause', 'move-cancel']);
  await expect(page.getByTestId('move-readonly')).toHaveCount(0);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: { state: 'paused', reason: 'under_min_isr:1' }, progress: healthy }]);
  await expectGestures(page, ['move-resume', 'move-cancel']);
  await expect(page.getByTestId('move-healthy-resume')).toBeVisible();
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: { state: 'done', ended: 2, counts: { done: 1, failed: 1 } } }]);
  await expectGestures(page, ['move-retry', 'move-undo']);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: { state: 'done', ended: 2, counts: { failed: 2 } } }]);
  await expectGestures(page, ['move-retry']);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await show(page, 'atelier', [{ id: ID, extra: { state: 'done', ended: 2, counts: { done: 2 } } }]);
  await expectGestures(page, ['move-undo']);
});

test('gestures, open cluster: a balance of the leaders that ended with failures has no retry', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID, extra: { kind: 'placement.leaders', rate: 0, state: 'done', ended: 2, counts: { done: 1, failed: 1 } } }]);
  await expect(page.getByTestId('move-sheet').getByTestId('move-retry')).toHaveCount(0);
});

test('shared state: a refusal of the pause (409) is said in the sheet and gives the button back', async ({ page }) => {
  await page.route('**/api/v1/clusters/atelier/moves/*/pause', (r) => r.fulfill({ status: 409, json: { code: 'pause_refused', error: 'Refus posé par le test' } }));
  await show(page, 'atelier', [{ id: ID }]);
  await page.getByTestId('move-pause').click();
  await expect(page.getByTestId('move-sheet').getByTestId('move-failure')).toContainText('Refus posé par le test');
  await expect(page.getByTestId('move-pause')).toBeEnabled();
});

test('shared state: while a command is on its way the gestures are shut, then given back', async ({ page }) => {
  let release!: () => void;
  const gate = new Promise<void>((r) => (release = r));
  let reached = 0;
  await page.route('**/api/v1/clusters/atelier/moves/*/pause', async (r) => {
    reached++;
    await gate;
    return r.fulfill({ status: 204 });
  });
  await show(page, 'atelier', [{ id: ID }]);
  await page.getByTestId('move-pause').click();
  await expect.poll(() => reached).toBe(1);
  await expect(page.getByTestId('move-pause')).toBeDisabled();
  await expect(page.getByTestId('move-cancel')).toBeDisabled();
  release();
  await expect(page.getByTestId('move-pause')).toBeEnabled();
  await expect(page.getByTestId('move-cancel')).toBeEnabled();
  expect(reached).toBe(1);
});

test('shared state: the question of the cancel is shut while the cancel is on its way (the yes cannot be sent twice)', async ({ page }) => {
  let release!: () => void;
  const gate = new Promise<void>((r) => (release = r));
  let reached = 0;
  await page.route('**/api/v1/clusters/atelier/moves/*/cancel', async (r) => {
    reached++;
    await gate;
    return r.fulfill({ status: 204 });
  });
  await show(page, 'atelier', [{ id: ID }]);
  await page.getByTestId('move-cancel').click();
  await page.getByTestId('move-cancel-yes').click();
  await expect.poll(() => reached).toBe(1);
  await expect(page.getByTestId('move-cancel-yes')).toBeDisabled();
  release();
  await expect(page.getByTestId('move-cancel-ask')).toHaveCount(0);
  expect(reached).toBe(1);
});

test('shared state: another job of the timeline leaves neither the question of the cancel nor a failure behind', async ({ page }) => {
  await page.route('**/api/v1/clusters/atelier/moves/*/pause', (r) => r.fulfill({ status: 409, json: { code: 'pause_refused', error: 'Refus posé par le test' } }));
  await show(page, 'atelier', [{ id: ID }, { id: ID2, extra: { target: 'payments', ...over } }]);
  await page.getByTestId('move-cancel').click();
  await expect(page.getByTestId('move-cancel-ask')).toBeVisible();
  await page.getByTestId('move-cancel-no').click();
  await page.getByTestId('move-pause').click();
  await expect(page.getByTestId('move-failure')).toBeVisible();
  await page.getByTestId('move-cancel').click();
  await expect(page.getByTestId('move-cancel-ask')).toBeVisible();
  await page.getByTestId('moves-axis-past').click();
  await page.getByTestId(`moves-job-${ID2}`).click();
  await expect(page.getByTestId('move-job')).toHaveAttribute('data-job', String(ID2));
  await expect(page.getByTestId('move-cancel-ask')).toHaveCount(0);
  await expect(page.getByTestId('move-failure')).toHaveCount(0);
  await page.getByTestId('moves-axis-running').click();
  await expect(page.getByTestId('move-cancel')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('move-cancel-ask')).toHaveCount(0);
  await expect(page.getByTestId('move-failure')).toHaveCount(0);
});

test('shared state: a plan « retry » of the assistant opens the retry of the job shown, and nothing for another job', async ({ page }) => {
  const finished = { state: 'done', ended: 2, counts: { done: 1, failed: 1 } };
  const plans: Record<string, unknown> = {
    mine: { cluster: 'atelier', kind: 'placement.retry', body: { kind: 'placement.retry', job: ID } },
    other: { cluster: 'atelier', kind: 'placement.retry', body: { kind: 'placement.retry', job: ID2 } },
  };
  await page.route('**/assistant/plans/*', (r) => r.fulfill({ json: plans[r.request().url().split('/').pop() ?? ''] }));
  await show(page, 'atelier', [{ id: ID, extra: finished }, { id: ID2, extra: finished }], '?plan=mine');
  await expect(page.getByTestId('move-retry')).toHaveAttribute('aria-pressed', 'true');
  await expect(page).not.toHaveURL(/plan=/);
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  await page.route('**/assistant/plans/*', (r) => r.fulfill({ json: plans[r.request().url().split('/').pop() ?? ''] }));
  const asked = page.waitForResponse('**/assistant/plans/other');
  await show(page, 'atelier', [{ id: ID, extra: finished }, { id: ID2, extra: finished }], '?plan=other');
  await asked;
  await expect(page.getByTestId(`moves-job-${ID}`)).toHaveAttribute('aria-current', 'true');
  await expect(page.getByTestId('move-retry')).toHaveAttribute('aria-pressed', 'false');
  await expect(page).toHaveURL(/plan=other/);
});

// v34 P4a r14-r15: the rate and the concurrency of a running job, now in the sheet of the right column.
const sheet = (page: Page) => page.getByTestId('move-sheet');

test('rate and concurrency, reader: the cap and the concurrency are said, with no field', async ({ page }) => {
  await asReader(page);
  await show(page, 'atelier', [{ id: ID }]);
  await expect(sheet(page).getByTestId('move-throttle')).toBeVisible();
  await expect(sheet(page).getByTestId('move-conc-value')).toBeVisible();
  for (const id of ['move-rate', 'move-rate-apply', 'move-concurrency', 'move-conc-apply']) await expect(sheet(page).getByTestId(id)).toHaveCount(0);
  await expect(sheet(page).locator('[data-testid^="move-conc-"][aria-pressed]')).toHaveCount(0);
});

test('rate and concurrency, closed cluster: the cap and the concurrency are said, with no field', async ({ page }) => {
  await show(page, 'demo', [{ id: ID }]);
  await expect(sheet(page).getByTestId('move-throttle')).toBeVisible();
  await expect(sheet(page).getByTestId('move-conc-value')).toBeVisible();
  for (const id of ['move-rate', 'move-rate-apply', 'move-concurrency', 'move-conc-apply']) await expect(sheet(page).getByTestId(id)).toHaveCount(0);
});

test('rate: an empty, null or non numeric rate leaves the apply shut, only a typed number opens it', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID }]);
  const field = sheet(page).getByTestId('move-rate');
  const apply = sheet(page).getByTestId('move-rate-apply');
  await expect(apply).toBeDisabled();
  for (const bad of ['', '0', 'abc', '-3']) {
    await field.fill(bad);
    await expect(apply).toBeDisabled();
  }
  await field.fill('12,5');
  await expect(apply).toBeEnabled();
});

test('rate: a rate the server refuses (400) is said in the failure of the sheet', async ({ page }) => {
  let posted = 0;
  await page.route('**/api/v1/clusters/atelier/moves/*/rate', (r) => {
    posted++;
    return r.fulfill({ status: 400, json: { code: 'bad_rate', error: 'Débit refusé par le test' } });
  });
  await show(page, 'atelier', [{ id: ID }]);
  await sheet(page).getByTestId('move-rate').fill('5');
  await sheet(page).getByTestId('move-rate-apply').click();
  await expect(sheet(page).getByTestId('move-failure')).toContainText('Débit refusé par le test');
  expect(posted).toBe(1);
  await expect(sheet(page).getByTestId('move-rate')).toHaveValue('5');
});

test('concurrency: a refusal move_state says the job is ending, and gives the choice back', async ({ page }) => {
  await page.route('**/api/v1/clusters/atelier/moves/*/concurrency', (r) => r.fulfill({ status: 409, json: { code: 'move_state', error: 'Brut du serveur' } }));
  await show(page, 'atelier', [{ id: ID }]);
  const blocks = sheet(page).locator('[data-testid^="move-conc-"][aria-pressed="false"]');
  await blocks.first().click();
  await sheet(page).getByTestId('move-conc-apply').click();
  const failure = sheet(page).getByTestId('move-failure');
  await expect(failure).toContainText(/Le travail se termine|The job is ending/);
  await expect(failure).not.toContainText('Brut du serveur');
  await expect(sheet(page).getByTestId('move-conc-apply')).toBeEnabled();
});

test('shared state: a typed rate and a chosen concurrency fall at the change of job', async ({ page }) => {
  await show(page, 'atelier', [{ id: ID }, { id: ID2, extra: { target: 'payments', ...over } }]);
  const field = sheet(page).getByTestId('move-rate');
  const before = await field.inputValue();
  await field.fill('77');
  await sheet(page).locator('[data-testid^="move-conc-"][aria-pressed="false"]').first().click();
  await expect(sheet(page).getByTestId('move-conc-apply')).toBeEnabled();
  await page.getByTestId('moves-axis-past').click();
  await page.getByTestId(`moves-job-${ID2}`).click();
  await expect(page.getByTestId('move-job')).toHaveAttribute('data-job', String(ID2));
  await page.getByTestId('moves-axis-running').click();
  await expect(field).toHaveValue(before);
  await expect(sheet(page).getByTestId('move-conc-apply')).toBeDisabled();
});

// v34 P4a r17: the awkward states of the screen. The jobs are posed as in r12 (`show`); the date asked is a fixed one, 2 ms after the epoch, so nothing depends on the hour.
test('awkward: an unknown job says so, with no sheet and no job marked in the timeline', async ({ page }) => {
  await serve(page);
  await page.goto('/c/atelier/moves?job=987654321');
  await expect(page.getByTestId('move-unknown')).toBeVisible();
  await expect(page.getByTestId('move-sheet')).toHaveCount(0);
  await expect(page.locator('[data-testid^="moves-job-"][aria-current="true"]')).toHaveCount(0);
});

test('awkward: a progress that no longer comes says the cluster is silent, in the sheet', async ({ page }) => {
  // The capture of the progress dates from 1 ms after the epoch: it is stale whatever the hour.
  await show(page, 'atelier', [{ id: ID, progress: { capture_at: 1, copied: 5, to_copy: 10, bytes_known: true } }]);
  await expect(page.getByTestId('move-sheet').getByTestId('move-silent')).toBeVisible();
});

test('awkward: a title of 80 characters is cut in the middle in the timeline and whole in its bubble', async ({ page }) => {
  const target = 'a-very-long-topic-name-'.repeat(4).slice(0, 80);
  await show(page, 'atelier', [{ id: ID, extra: { target, ...over } }]);
  const link = page.getByTestId(`moves-job-${ID}`);
  const whole = await link.getAttribute('title');
  expect(whole).toContain(target);
  const text = (await link.locator('.who b').innerText()).trim();
  expect(text).toContain('…');
  expect(text.length).toBeLessThan(target.length);
});

test('awkward: a long reason folds in 320 px, with no sideways scroll', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 });
  const reason = `${'x'.repeat(200)} ${'a long reason that the broker gave '.repeat(6)}`;
  await show(page, 'atelier', [{ id: ID, extra: { state: 'failed', reason } }]);
  const why = page.getByTestId('move-reason');
  await expect(why).toBeVisible();
  const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(over).toBeLessThanOrEqual(0);
  expect(await why.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
});

test('awkward: fifty jobs are fifty lines, the block scrolls in itself and the page does not', async ({ page }) => {
  const jobs: Case[] = Array.from({ length: 50 }, (_, i) => ({ id: 9100 + i, extra: { state: 'done', counts: { done: 1 }, bytes: { done: 1 }, created: 1, updated: 2 } }));
  await show(page, 'atelier', jobs, '?at=2');
  const rows = page.getByTestId('moves-timeline-rows');
  await expect(rows.locator('li')).toHaveCount(50);
  const [scrolls, wide, high] = await Promise.all([
    page.getByTestId('moves-jobs').evaluate((e) => e.scrollHeight > e.clientHeight),
    page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
    page.evaluate(() => document.documentElement.scrollHeight - document.documentElement.clientHeight),
  ]);
  expect(scrolls).toBe(true);
  expect(wide).toBeLessThanOrEqual(0);
  expect(high).toBeLessThanOrEqual(0);
});

test('awkward: a past date says the reassignments are followed in the present, and the job and its gestures are those of now', async ({ page }) => {
  const present = 'Les réassignations se suivent au présent';
  await show(page, 'atelier', [{ id: ID }], '?at=2');
  await expect(page.getByText(present)).toBeVisible();
  await expect(page.getByTestId('move-sheet').getByTestId('move-pause')).toBeVisible();
  await page.goto('/c/atelier/moves');
  await expect(page.getByTestId('move-sheet').getByTestId('move-pause')).toBeVisible();
  await expect(page.getByTestId('moves-at-note')).toHaveCount(0);
});

// r18: the criteria of P4a. The jobs and their progress are posed with page.route on the reads only (as `show` does: the simulator has no job that lasts); no hour is asserted, no threshold in ms.
const eta = (extra: Record<string, unknown>) => ({ state: 'running', rate: 1048576, rate_per_receiver: 524288, receivers: 2, window_s: 600, ...extra });
const live = () => {
  const now = Date.now();
  const samples = Array.from({ length: 6 }, (_, i) => ({ at: now - (5 - i) * 30_000, copied: i * 1024 ** 3, running: true, receivers: 2, rate: 1048576 }));
  return { copied: 5 * 1024 ** 3, to_copy: 10 * 1024 ** 3, bytes_known: true, capture_at: now - 1000, sizes_at: now - 1000, samples, eta: eta({ end_ms: now + 3_600_000 }) };
};
const BY_STATE: Record<string, { extra: Record<string, unknown>; offered: string[] }> = {
  running: { extra: { state: 'running' }, offered: ['move-pause', 'move-cancel'] },
  paused: { extra: { state: 'paused', reason: 'under_min_isr:1' }, offered: ['move-resume', 'move-cancel'] },
  finished: { extra: { state: 'done', ended: 2, counts: { done: 1, failed: 1 } }, offered: ['move-retry', 'move-undo'] },
};

// The five gestures are never offered together (a job is running, paused or over): each state is played, and together they cover the five.
for (const width of [1280, 1500]) {
  for (const [name, c] of Object.entries(BY_STATE)) {
    test(`column ${width}, job ${name}: the sheet holds its gestures, the rate and the concurrency inside its width, with no sideways scroll`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await showRead(page, 'atelier', [{ id: ID, extra: c.extra, progress: name === 'running' ? live() : name === 'paused' ? healthy : undefined }]);
      const box = (await sheet(page).boundingBox())!;
      expect(box.width).toBeLessThanOrEqual(320);
      expect(box.width).toBeGreaterThan(200);
      const [scroll, client] = await sheet(page).evaluate((e) => [e.scrollWidth, e.clientWidth]);
      expect(scroll).toBe(client);
      await expectGestures(page, c.offered);
      for (const g of c.offered) {
        const b = (await sheet(page).getByTestId(g).boundingBox())!;
        expect(b.x, g).toBeGreaterThanOrEqual(box.x);
        expect(b.x + b.width, g).toBeLessThanOrEqual(box.x + box.width + 1);
      }
      if (name === 'running') for (const id of ['move-rate', 'move-rate-apply', 'move-conc-apply']) await expect(sheet(page).getByTestId(id)).toBeVisible();
    });
  }
}

test('column: the three states together offer the five gestures', () => {
  expect([...new Set(Object.values(BY_STATE).flatMap((c) => c.offered))].sort()).toEqual([...GESTURES].sort());
});
