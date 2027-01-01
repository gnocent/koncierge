import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { jobView, problems } from './physique-helpers';

// The follow-up of a reassignment (v30, lot F1): the speed and the estimated end of a job, what it did, its curve; the preview
// before it is launched; the part of the cluster a rebalance covers. On `atelier`, the one cluster open to actions, with a throttle
// of 1 KiB/s so that a job lasts: it is followed over the readings of the sizes of the replicas, taken every 30 s.
const url = '/api/v1/clusters/atelier';
const slow = 1024;

interface Job {
  id: number;
  state: string;
}

const jobs = async (page: Page): Promise<Job[]> => (await (await page.request.get(`${url}/moves`)).json()).items ?? [];
const running = async (page: Page) => (await jobs(page)).find((j) => j.state !== 'done' && j.state !== 'cancelled');

async function command(page: Page, id: number, what: string) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`${url}/moves/${id}/${what}`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/** No job left running by a test before. */
async function clear(page: Page) {
  const left = await running(page);
  if (left) await command(page, left.id, 'cancel');
  await expect.poll(async () => (await running(page))?.id, { timeout: 60_000 }).toBeUndefined();
}

/** A copy of one partition of clickstream (hundreds of MiB on the simulator) that lasts: 1 KiB/s. */
async function slowJob(page: Page): Promise<number> {
  const topic = await (await page.request.get(`${url}/topics/clickstream`)).json();
  const { replicas } = topic.partitions[0] as { replicas: number[] };
  const map = await (await page.request.get(`${url}/map`)).json();
  const all: number[] = map.racks.flatMap((r: { machines: { brokers: { id: number }[] }[] }) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
  await act(page, { kind: 'placement.move', topic: 'clickstream', partition: 0, from: [replicas[0]], brokers: all.filter((id) => !replicas.includes(id)), rate: slow });
  const job = await running(page);
  expect(job).toBeTruthy();
  return job!.id;
}

test.describe.serial('suivi', () => {
  let id = 0;
  test.beforeAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await clear(page);
    id = await slowJob(page);
    await page.close();
  });
  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await clear(page);
    await page.close();
  });
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the band says it is measuring, then gives an end said as an estimate', async ({ page }) => {
    test.setTimeout(300_000);
    await page.goto(`/c/atelier/moves?job=${id}`);
    await expect(page.getByTestId('moves-indicators')).toBeVisible();
    // The figure of the end says what it is whatever the state.
    await expect(page.getByTestId('moves-end')).toContainText(/fin (estimée|suspendue|au plus tôt|, entre)|fin, entre/);
    // Three readings of the sizes (30 s apart on this cluster) before a speed is told.
    await expect(page.getByTestId('moves-rate').locator('b')).toContainText('/s', { timeout: 240_000 });
    // The throttle the speed is read against, in the column.
    await expect(page.getByTestId('move-rate')).toHaveValue(/^0[.,]001/);
    await expect(page.getByTestId('moves-end').locator('b')).not.toHaveText('—');
    await expect(page.getByTestId('moves-end')).toContainText(/fin estimée|fin au plus tôt|fin, entre/);
    await expect(page.getByTestId('move-job')).toHaveAttribute('data-state', 'running');
  });

  test('the line of the reassignment says the end, with the same word as the page', async ({ page }) => {
    await page.goto('/c/atelier');
    // The operations under way close the list of the problems of the map.
    await problems(page);
    const line = page.getByTestId('issue-op-reassignment');
    await expect(line).toContainText('Réassignation en cours', { timeout: 20_000 });
    const end = line.getByTestId('fleet-op-end');
    await expect(end).toContainText(/fin estimée (vers|around) /);
    // The bubble says it is an estimate, with its range when there is one.
    await expect(end.locator('.est')).toHaveAttribute('title', /^estimation, recalculée à chaque relevé/);
    // It is the figure of the page of the job.
    const jobPage = await (await page.request.get(`${url}/moves/${id}`)).json();
    expect(jobPage.progress.eta.end_ms).toBeGreaterThan(Date.now());
    await expect(line.getByTestId('fleet-op-external')).toHaveCount(0);
  });

  test('what is done counts the bytes of the partition in progress, said by partition', async ({ page }) => {
    await page.goto(`/c/atelier/moves?job=${id}`);
    // The count agrees in number: the job of this preset may hold one partition.
    await expect(page.getByTestId('moves-parts')).toContainText(/\d+ sur \d+/);
    await expect(page.getByTestId('moves-parts')).toContainText(/partitions? arrivées?/);
    await expect(page.getByTestId('move-estimate')).not.toBeEmpty();
    await expect(page.getByTestId('move-sheet')).toContainText('Estimé au départ');
    await jobView(page, 'items');
    await expect(page.locator('[data-testid="move-item"][data-state="moving"]')).toHaveCount(1);
    const size = page.getByTestId('move-item').first().getByTestId('move-item-size');
    await expect(size).toContainText(/ %$/);
  });

  test('the curve draws the readings, and a pause makes a band', async ({ page }) => {
    test.setTimeout(240_000);
    await page.goto(`/c/atelier/moves?job=${id}`);
    await expect(page.getByTestId('move-curve')).toBeVisible();
    // The pauses are drawn on the view of the job over time.
    await page.getByTestId('moves-view-time').click();
    await expect(page.getByTestId('move-time')).toBeVisible();
    await expect(page.getByTestId('move-time-pause')).toHaveCount(0);
    expect((await command(page, id, 'pause')).ok()).toBe(true);
    // The reading that follows notes the pause (30 s at most, then the screen follows).
    await expect(page.getByTestId('move-time-pause').first()).toBeVisible({ timeout: 120_000 });
    // While it is paused, the end is suspended, not recalculated.
    await expect(page.getByTestId('move-job')).toHaveAttribute('data-state', 'paused');
    await expect(page.getByTestId('moves-end')).toContainText('fin suspendue');
    await expect(page.getByTestId('moves-end').locator('b')).toHaveText('—');
    expect((await command(page, id, 'resume')).ok()).toBe(true);
  });
});

test('a move that Koncierge did not start says so, and its end as soon as three readings give it', async ({ page }) => {
  await login(page);
  await page.goto('/c/flotte');
  await problems(page);
  const line = page.getByTestId('issue-op-reassignment');
  await expect(line).toContainText('Réassignation en cours : 1 partition');
  // Its speed is measured as that of a job of Koncierge: the end is said once known, « avancement et fin inconnus » until then.
  await expect(line.getByTestId('fleet-op-external')).toContainText(/lancée hors de Koncierge/);
  const ended = (await line.getByTestId('fleet-op-end').count()) > 0;
  if (ended) await expect(line.getByTestId('fleet-op-end')).toContainText(/fin estimée/);
  else await expect(line.getByTestId('fleet-op-external')).toContainText('avancement et fin inconnus');
});

// --- the preview, before the launch -----------------------------------------------------------------------------------------------

/** A plan of the API, as a rebalance of a family that stops at the ceiling would give it (posed: the cluster of the tests moves little). */
const plan = {
  kind: 'placement.rebalance',
  target: 'family:payments',
  destructive: true,
  reversible: true,
  confirm: 'atelier',
  blockers: [],
  warnings: [{ code: 'plan_partial', detail: '5000' }],
  fingerprint: 'x',
  after: {
    partitions: 1180,
    bytes: 4.1 * 1024 ** 4,
    rate: 50 * 1024 ** 2,
    seconds: 15_960,
    estimate: { low_s: 15_960, high_s: 20_460, broker: 7, direction: 'in', lots_s: 120, share: 0.78 },
    partial: { limit: 5000 },
    scope: { kind: 'family', name: 'payments', topic_count: 46, partitions: 1412, bytes: 5 * 1024 ** 4, cluster_partitions: 9412, cluster_bytes: 31 * 1024 ** 4, outside_rule: 3 },
    avoid: [12],
    brokers: [{ id: 1, replicas: 10, replicas_after: 12, leaders: 1, leaders_after: 1, bytes: 1, bytes_after: 2, in: 2, out: 0, bytes_in: 1, disk_percent_after: 70 }],
    criteria: [
      { name: 'disk', tolerance: 10, before: 38, after: 17 },
      { name: 'replicas', tolerance: 10, before: 22, after: 9 },
    ],
    moves: [{ topic: 'payments.ledger', partition: 0, from: [1, 2, 3], to: [4, 2, 3], bytes: 1024 }],
  },
};

test.describe('aperçu', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  });

  test('the preview says its estimated duration, the part it covers and that it stops at the ceiling', async ({ page }) => {
    await page.goto('/c/atelier');
    await page.getByTestId('cluster-rebalance-action').click();
    await page.getByTestId('action-preview-button').click();
    const preview = page.getByTestId('placement-preview');
    // The line of before stays, true and cautious; the estimate comes beside it, said as one.
    await expect(page.getByTestId('placement-summary')).toContainText('au moins 4 h 26 au throttle de 50 Mio/s');
    await expect(page.getByTestId('plan-estimate')).toContainText('ESTIMATION');
    await expect(page.getByTestId('plan-estimate-value')).toHaveText('Durée estimée : 4 h 26 à 5 h 41');
    await expect(page.getByTestId('plan-estimate-end')).toContainText(/^fin vers (?:le \d{2}\/\d{2} à )?\d{2}:\d{2} à \d{2}:\d{2} si lancé maintenant \(/);
    // The part: named, and how much of the cluster it is.
    const scope = page.getByTestId('plan-scope');
    await expect(scope).toContainText('Portée : famille payments');
    await expect(page.getByTestId('plan-scope-partitions')).toContainText('1 412 sur 9 412 partitions (15 %)');
    await expect(page.getByTestId('plan-scope-bytes')).toContainText('(16 %)');
    await expect(page.getByTestId('plan-scope-outside')).toContainText('3 partitions hors de la portée enfreignent la règle des racks');
    await expect(page.getByTestId('plan-avoid')).toContainText('Brokers écartés des destinations : 12');
    // The ceiling is seen: the banner, the warning, and the spreads left after the plan face their tolerance.
    await expect(page.getByTestId('plan-partial')).toContainText('Plan partiel : il s’arrête au plafond de 5 000 partitions, et il reste des déplacements utiles.');
    await expect(page.getByTestId('action-warning-plan_partial')).toContainText('5000 partitions');
    await expect(page.getByTestId('plan-criteria')).toContainText('17');
    await expect(preview).toBeVisible();
  });

  test('the names of a scope of topics are read in the page: the first ten, then how many more', async ({ page }) => {
    const names = Array.from({ length: 13 }, (_, i) => `payments.topic-${String(i + 1).padStart(2, '0')}`);
    const topics = { ...plan, after: { ...plan.after, scope: { kind: 'topics', topics: names, internal_left: ['__consumer_offsets'], topic_count: 13, partitions: 40, bytes: 1024 ** 3, cluster_partitions: 9412, cluster_bytes: 31 * 1024 ** 4 } } };
    await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: topics }));
    await page.goto('/c/atelier');
    await page.getByTestId('cluster-rebalance-action').click();
    await page.getByTestId('action-preview-button').click();
    const list = page.getByTestId('plan-scope-topics');
    await expect(list).toContainText('payments.topic-10');
    await expect(list).not.toContainText('payments.topic-11');
    await expect(page.getByTestId('plan-scope-topics-more')).toHaveText('+ 3');
    await expect(page.getByTestId('plan-scope-internal-left')).toContainText('topics internes laissés de côté : __consumer_offsets');
    await expect(page.getByTestId('plan-scope').locator('[title]')).toHaveCount(0);
  });

  test('two bounds that are equal are one figure', async ({ page }) => {
    const one = { ...plan, after: { ...plan.after, estimate: { ...plan.after.estimate, high_s: plan.after.estimate.low_s, share: 1 } } };
    await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: one }));
    await page.goto('/c/atelier');
    await page.getByTestId('cluster-rebalance-action').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-estimate-value')).toHaveText('Durée estimée : 4 h 26');
    await expect(page.getByTestId('plan-estimate-end')).toContainText(/^fin vers (?:le \d{2}\/\d{2} à )?\d{2}:\d{2} si lancé maintenant \(/);
    await expect(page.getByTestId('plan-estimate-end')).not.toContainText(' à ');
  });
});

// --- the approver reads the same preview -------------------------------------------------------------------------------------------

test.describe('approbateur', () => {
  const cluster = 'approvals';
  const aurl = `/api/v1/clusters/${cluster}`;

  test('the request of a rebalance of a part of the cluster names the part and how much of the cluster it is', async ({ page }) => {
    await login(page, 'auteur');
    const tight = [{ name: 'disk', tolerance: 0.01 }, { name: 'replicas', tolerance: 0.01 }];
    const whole = await (await actionCall(page, 'plan', { kind: 'placement.rebalance', criteria: tight }, cluster)).json();
    const named = (whole.after?.moves ?? []).map((m: { topic: string }) => m.topic).find((n: string) => !n.startsWith('__'));
    test.skip(!named, 'the cluster is balanced: no part to tell');
    const body = { kind: 'placement.rebalance', criteria: tight, within: { topics: [named] } };
    const p = await (await actionCall(page, 'plan', body, cluster)).json();
    expect(p.blockers).toEqual([]);
    const r = await actionCall(page, 'execute', { ...body, fingerprint: p.fingerprint, confirm: p.confirm }, cluster);
    expect(r.status(), await r.text()).toBe(202);
    const id = (await r.json()).approval.id;
    try {
      await page.context().clearCookies();
      await login(page, 'approbateur');
      await page.goto(`/c/${cluster}/approvals?approval=${id}`);
      // The preview of the request, and the one of now, say the part.
      for (const side of ['approval-asked', 'approval-now']) {
        await expect(page.getByTestId(side).getByTestId('plan-scope')).toContainText('Portée : 1 topic');
        // The approver reads the name of the topic, in the page and not in a bubble.
        await expect(page.getByTestId(side).getByTestId('plan-scope-topics')).toContainText(named);
      }
      await expect(page.getByTestId('approval-now').getByTestId('plan-scope-partitions')).toContainText(/ sur [\d  ]+ partitions \(\d+ %\)/);
    } finally {
      await page.context().clearCookies();
      await login(page, 'auteur');
      const { csrf } = await (await page.request.get('/api/v1/session')).json();
      await page.request.post(`${aurl}/approvals/${id}/withdraw`, { data: {}, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
    }
  });
});

// --- the part of the cluster, in the form -----------------------------------------------------------------------------------------

test.describe('portée', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a topic chosen is the part the preview names; the family is searched by its name', async ({ page }) => {
    await page.goto('/c/atelier');
    await page.getByTestId('cluster-rebalance-action').click();
    // Four blocks; the whole cluster is the one taken, and says what it is.
    await expect(page.getByTestId('scope-all')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('scope-internal')).toHaveCount(0);
    // A family is searched by its name, the counts beside it.
    await page.getByTestId('scope-family').click();
    await page.getByTestId('scope-family-search').fill('ord');
    const family = page.getByTestId('scope-family-orders');
    await expect(family).toContainText('topics');
    await family.click();
    await expect(page.getByTestId('scope-family-chosen')).toContainText('orders');
    await expect(page.getByTestId('scope-internal')).toBeChecked();
    // Nothing is named any more: no preview is possible, and none is asked.
    await page.getByTestId('scope-family-drop').click();
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
    // Topics: one is added, then the preview names it as the part.
    await page.getByTestId('scope-topics').click();
    await page.getByTestId('parts-add').click();
    await page.getByTestId('parts-add-search').fill('orders');
    await page.getByTestId('parts-add-orders').click();
    await expect(page.getByTestId('scope-topic-orders')).toBeVisible();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-scope')).toContainText('Portée : 1 topic');
    await expect(page.getByTestId('plan-scope-partitions')).toContainText('partitions');
  });

  test('a broker set aside receives nothing in the preview', async ({ page }) => {
    await page.goto('/c/atelier');
    await page.getByTestId('cluster-rebalance-action').click();
    await page.getByTestId('avoid-broker-1').click();
    await expect(page.getByTestId('avoid-picked')).toContainText('1 choisi');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-avoid')).toContainText('Brokers écartés des destinations : 1');
    await expect(page.getByTestId('placement-preview').locator('[data-testid="preview-in-1"]')).toHaveCount(0);
  });
});

// --- the entry « New reassignment » -----------------------------------------------------------------------------------------------

test.describe('entrée', () => {
  test('the five gestures open the form; the ones about a broker or a topic ask which first', async ({ page }) => {
    await login(page);
    await page.goto('/c/atelier/moves');
    // With no job on the cluster the five gestures are in the page; with one, a button opens them.
    const button = page.getByTestId('move-new-button');
    await expect(page.getByTestId('move-new').or(button).first()).toBeVisible();
    if (await button.count()) await button.click();
    for (const w of ['rebalance', 'drain', 'move', 'replication', 'leaders']) await expect(page.getByTestId(`new-move-${w}`)).toBeVisible();
    // A drain asks for the broker, in blocks, then opens its form.
    await page.getByTestId('new-move-drain').click();
    await page.getByTestId('new-broker-3').click();
    await expect(page.getByTestId('action-panel')).toContainText('Vider');
    // A move asks for the topic, by a search.
    await page.getByTestId('new-move-move').click();
    await page.getByTestId('parts-add').click();
    await page.getByTestId('parts-add-search').fill('orders');
    await page.getByTestId('parts-add-orders').click();
    await expect(page.getByTestId('action-panel')).toContainText('orders');
    // A rebalance opens at once, with its part.
    await page.getByTestId('new-move-rebalance').click();
    await expect(page.getByTestId('scope-all')).toBeVisible();
  });

  test('a reader has no entry, and is told why; a cluster closed to actions says it', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto('/c/atelier/moves');
    await expect(page.getByTestId('move-new-button')).toHaveCount(0);
    await page.context().clearCookies();
    await login(page);
    await page.goto('/c/demo/moves');
    await expect(page.getByTestId('move-new-button')).toBeDisabled();
  });
});

// --- the end of a job ----------------------------------------------------------------------------------------------------------------

/** A rebalance of a family that ended at the ceiling of a plan, as the API gives it (posed). */
function endedJob() {
  const created = Date.parse('2026-11-26T23:10:00');
  return {
    id: 7,
    cluster: 'atelier',
    kind: 'placement.rebalance',
    target: 'family:payments',
    actor: 'm.leroy',
    state: 'done',
    rate: 50 * 1024 ** 2,
    brokers: [1, 2, 3],
    created,
    updated: created + 7.2 * 3_600_000,
    ended: created + 7.2 * 3_600_000,
    counts: { done: 5000 },
    bytes: { done: 9.8 * 1024 ** 4 },
    partial: true,
    estimate_low_s: 24_000,
    estimate_high_s: 29_100,
    request: { within: { family: 'payments' }, criteria: [{ name: 'disk', tolerance: 0.1 }, { name: 'replicas', tolerance: 0.1 }], rate: 50 * 1024 ** 2 },
  };
}

async function poseEnded(page: Page, summary: object | undefined) {
  const job = endedJob();
  await page.route(/\/api\/v1\/clusters\/atelier\/moves$/, (r) => r.fulfill({ json: { items: [job] } }));
  await page.route(/\/api\/v1\/clusters\/atelier\/moves\/7(\?.*)?$/, (r) =>
    r.fulfill({ json: { job, items: [], progress: { copied: job.bytes.done, to_copy: job.bytes.done, bytes_known: true, throttle: job.rate, samples: [] }, summary } }),
  );
}

test.describe('bilan', () => {
  test('a job that is done says how it went against its estimate, and what is left to even out', async ({ page }) => {
    await login(page);
    await poseEnded(page, {
      duration_ms: 7.2 * 3_600_000,
      running_ms: 7.2 * 3_600_000,
      rate_per_receiver: 41 * 1024 ** 2,
      held_share: 0.82,
      criteria_at: Date.now() - 3_600_000,
      criteria: [
        { name: 'disk', tolerance: 10, spread: 17 },
        { name: 'replicas', tolerance: 10, spread: 9 },
      ],
    });
    await page.goto('/c/atelier/moves?job=7');
    const box = page.getByTestId('move-summary');
    await expect(page.getByTestId('move-summary-title')).toContainText('5 000 partitions');
    await expect(page.getByTestId('move-summary-title')).toContainText('en 7 h 12');
    await expect(box).toContainText('Estimé au lancement : 6 h 40 à 8 h 05.');
    await expect(page.getByTestId('move-summary-rate')).toHaveText('Débit réel moyen : 41 Mio/s par broker qui reçoit, pour 50 Mio/s.');
    // What is above its tolerance is said, what is within is not.
    await expect(page.getByTestId('move-summary-left')).toContainText('Le plan était partiel : l’écart de disque est à 17 % pour une tolérance de 10 %.');
    await expect(page.getByTestId('move-summary-left')).not.toContainText('réplicas');
    // The spreads are those of the end of the job, dated; the next plan is offered.
    await expect(page.getByTestId('move-summary-when')).toHaveAttribute('data-today', 'false');
    await expect(page.getByTestId('move-summary-when')).toContainText('Écarts mesurés à la fin du travail');
    await expect(page.getByTestId('move-next-plan')).toBeVisible();
    // A job over has no band of speed and end.
    await expect(page.getByTestId('move-band')).toHaveCount(0);
  });

  test('« Prepare the next plan » opens the form with the same part and the same criteria, and starts nothing', async ({ page }) => {
    await login(page);
    await poseEnded(page, { duration_ms: 3_600_000, running_ms: 3_600_000, criteria: [{ name: 'disk', tolerance: 10, spread: 17 }] });
    let runs = 0;
    await page.route(/\/actions\/execute$/, (r) => {
      runs++;
      return r.abort();
    });
    await page.goto('/c/atelier/moves?job=7');
    await expect(page.getByTestId('object-detail').getByRole('heading', { name: 'Rééquilibrer la famille payments' })).toBeVisible();
    await page.getByTestId('move-next-plan').click();
    await expect(page.getByTestId('scope-family-chosen')).toContainText('payments');
    await expect(page.getByTestId('scope-pick-family')).toBeVisible();
    // Nothing goes without a preview and a click: the button only asks for the preview.
    await expect(page.getByTestId('action-preview-button')).toBeVisible();
    expect(runs).toBe(0);
  });

  test('spreads of today are said so, and no next plan is offered once another job has run or what it covered is gone', async ({ page }) => {
    await login(page);
    await poseEnded(page, { duration_ms: 3_600_000, running_ms: 3_600_000, criteria_today: true, criteria_at: Date.now(), no_next: true, criteria: [{ name: 'disk', tolerance: 10, spread: 17 }] });
    await page.goto('/c/atelier/moves?job=7');
    await expect(page.getByTestId('move-summary-when')).toHaveAttribute('data-today', 'true');
    await expect(page.getByTestId('move-summary-when')).toContainText('Écarts d’aujourd’hui');
    await expect(page.getByTestId('move-summary-left')).toContainText('l’écart de disque est à 17 %');
    await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
  });

  test('a family that is gone is said, nothing is measured in its place', async ({ page }) => {
    await login(page);
    await poseEnded(page, { duration_ms: 3_600_000, running_ms: 3_600_000, gone: 'family', no_next: true });
    await page.goto('/c/atelier/moves?job=7');
    await expect(page.getByTestId('move-summary-gone')).toContainText('La famille payments n’existe plus sur ce cluster');
    await expect(page.getByTestId('move-summary-left')).toHaveCount(0);
    await expect(page.getByTestId('move-next-plan')).toHaveCount(0);
  });

  test('a job from before the readings has no summary to tell and no next plan', async ({ page }) => {
    await login(page);
    await poseEnded(page, undefined);
    await page.goto('/c/atelier/moves?job=7');
    await expect(page.getByTestId('move-job')).toBeVisible();
    await expect(page.getByTestId('move-summary')).toHaveCount(0);
  });
});

// --- the awkward states (the answers are posed) ------------------------------------------------------------------------------------

interface Posed {
  state?: string;
  reason?: string;
  target?: string;
  eta?: object;
  samples?: number;
  /** How many of the last readings found the job stopped. */
  stopped?: number;
  captureAgo?: number;
  items?: object[];
  receivers?: object[];
  bytesKnown?: boolean;
  estimateHigh?: number;
  request?: object;
  scope?: object;
}

/** A job that is running, as the API would give it in a given state of its estimate. */
async function poseRunning(page: Page, p: Posed) {
  const now = Date.now();
  const created = now - 3_600_000;
  const job = {
    id: 9,
    cluster: 'atelier',
    kind: 'placement.rebalance',
    target: p.target ?? 'family:payments',
    actor: 'm.leroy',
    state: p.state ?? 'running',
    reason: p.reason,
    rate: 50 * 1024 ** 2,
    brokers: [1, 2, 3],
    created,
    updated: now - 600_000,
    counts: { done: 498, moving: 18, pending: 664 },
    bytes: { done: 1.79 * 1024 ** 4, moving: 0.07 * 1024 ** 4, pending: 2.2 * 1024 ** 4 },
    estimate_low_s: 15_960,
    estimate_high_s: p.estimateHigh ?? 20_460,
    request: p.request,
  };
  const n = p.samples ?? 6;
  const at = now - (p.captureAgo ?? 30_000);
  const samples = Array.from({ length: n }, (_, i) => ({ at: at - (n - 1 - i) * 30_000, copied: i * 1024 ** 3, running: i < n - (p.stopped ?? 0), receivers: 6, rate: job.rate }));
  const progress = { copied: 1.86 * 1024 ** 4, to_copy: 4.1 * 1024 ** 4, bytes_known: p.bytesKnown ?? true, capture_at: at, sizes_at: at, throttle: job.rate, eta: p.eta, samples, receivers: p.receivers };
  await page.route(/\/api\/v1\/clusters\/atelier\/moves$/, (r) => r.fulfill({ json: { items: [job] } }));
  await page.route(/\/api\/v1\/clusters\/atelier\/moves\/9(\?.*)?$/, (r) => r.fulfill({ json: { job, items: p.items ?? [], progress, scope: p.scope } }));
  return { job, progress };
}

const eta = (state: string, more: object = {}) => ({ state, rate: 236 * 1024 ** 2, rate_per_receiver: 39 * 1024 ** 2, receivers: 6, window_s: 900, ...more });

const tile = (page: Page, id: string) => page.getByTestId(`moves-${id}`);
const figure = (page: Page, id: string) => tile(page, id).locator('b');
const head = (page: Page) => page.getByTestId('moves-indicators-verdict');

test.describe('états', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the first minutes: being measured, the end of the preview stands in', async ({ page }) => {
    await poseRunning(page, { samples: 2, eta: eta('measuring', { rate: 0, rate_per_receiver: 0 }) });
    await page.goto('/c/atelier/moves?job=9');
    await expect(head(page)).toContainText('Mesure du débit en cours');
    await expect(figure(page, 'rate')).toHaveText('—');
    await expect(tile(page, 'rate')).toHaveAttribute('aria-description', /2 relevés sur 3/);
    // No end of its own yet: the estimate of the launch is what the column gives.
    await expect(figure(page, 'end')).toHaveText('—');
    await expect(page.getByTestId('move-estimate')).toContainText('4 h 26');
    await expect(tile(page, 'end')).toContainText('fin estimée');
  });

  test('paused: the end is suspended, not recalculated', async ({ page }) => {
    // The pause is dated by the readings that found the job stopped.
    await poseRunning(page, { state: 'paused', reason: 'under_min_isr:12', eta: eta('paused'), stopped: 2 });
    await page.goto('/c/atelier/moves?job=9');
    await expect(tile(page, 'end')).toContainText('fin suspendue');
    await expect(figure(page, 'end')).toHaveText('—');
    await expect(tile(page, 'end')).toHaveAttribute('aria-description', /revue à la reprise, en pause depuis .*\d{2}:\d{2}/);
    await expect(page.getByTestId('move-reason')).toContainText('12');
  });

  test('a cluster not read for a while: the last figures, dated, said', async ({ page }) => {
    await poseRunning(page, { state: 'paused', reason: 'health_unknown', captureAgo: 7 * 60_000, eta: eta('paused') });
    await page.goto('/c/atelier/moves?job=9');
    await expect(page.getByTestId('move-silent')).toContainText('Plus de lecture du cluster depuis 7 min.');
    await expect(page.getByTestId('move-silent')).toContainText('la reprise attend un clic');
  });

  test('sizes unknown: no speed, the end follows the finished partitions and says it is less precise', async ({ page }) => {
    await poseRunning(page, { bytesKnown: false, eta: eta('bytes_unknown', { end_ms: Date.now() + 5 * 3_600_000 }) });
    await page.goto('/c/atelier/moves?job=9');
    await expect(figure(page, 'rate')).toHaveText('—');
    await expect(tile(page, 'rate')).toHaveAttribute('aria-description', /Tailles non lues \(droit Describe refusé ou lecture en échec\)/);
    // The link to the rights of Koncierge is for the super administrators only (v34 R34 A14); this account is not one.
    await expect(page.getByRole('link', { name: /Droits de Koncierge/ })).toHaveCount(0);
    await expect(tile(page, 'end')).toHaveAttribute('aria-description', /moins précise/);
    await expect(figure(page, 'end')).toContainText(/\d{2}:\d{2}/);
  });

  test('the band says the range of the last hour, and the foot the part, what it leaves out and the brokers set aside', async ({ page }) => {
    const MiB = 1024 ** 2;
    await poseRunning(page, {
      eta: eta('running', { end_ms: Date.now() + 3 * 3_600_000, hour_low: 34 * MiB, hour_high: 44 * MiB }),
      request: { within: { family: 'payments' }, avoid: [12], rate: 50 * MiB },
      scope: { topics: 46 },
    });
    await page.goto('/c/atelier/moves?job=9');
    await expect(tile(page, 'rate')).toHaveAttribute('aria-description', /sur la dernière heure\s: 34(,0)? Mio\/s à 44(,0)? Mio\/s/);
    await expect(page.getByTestId('move-scope')).toHaveText('Portée : famille payments, 46 topics, topics internes laissés de côté, brokers écartés : 12');
  });

  test('a family that is gone is said in the foot too', async ({ page }) => {
    await poseRunning(page, { eta: eta('measuring', { rate: 0, rate_per_receiver: 0 }), request: { within: { family: 'payments' }, internal: false, rate: 1 }, scope: { topics: 0, gone: 'family' } });
    await page.goto('/c/atelier/moves?job=9');
    await expect(page.getByTestId('move-scope')).toContainText('famille payments, n’existe plus');
  });

  test('the estimate of the launch is one figure when its two bounds are equal', async ({ page }) => {
    await poseRunning(page, { samples: 2, estimateHigh: 15_960, eta: eta('measuring', { rate: 0, rate_per_receiver: 0 }) });
    await page.goto('/c/atelier/moves?job=9');
    await expect(page.getByTestId('move-estimate')).toHaveText('4 h 26');
    await expect(page.getByTestId('move-estimate')).toHaveAttribute('aria-description', /soit (vers|around) .*\d{2}:\d{2}/);
  });

  test('no reading of the sizes for a while: no speed, no hour, the date of the last reading said', async ({ page }) => {
    // The cluster is read (else the screen says that first): only the sizes are not.
    await poseRunning(page, { eta: eta('interrupted', { rate: 0, rate_per_receiver: 0, sizes_at: Date.now() - 90 * 60_000 }) });
    await page.goto('/c/atelier/moves?job=9');
    await expect(head(page)).toContainText('Les tailles ne sont plus lues : aucune fin ne peut être dite');
    await expect(head(page)).toContainText(/dernière lecture à .*\d{2}:\d{2}/);
    await expect(tile(page, 'rate')).toHaveCount(0);
    await expect(figure(page, 'end')).toHaveText('—');
  });

  test('a receiver set aside: the measure is partial and names the broker, not a speed of zero', async ({ page }) => {
    await poseRunning(page, { eta: eta('partial', { rate: 0, rate_per_receiver: 0, muted: [7] }) });
    await page.goto('/c/atelier/moves?job=9');
    await expect(head(page)).toContainText('mesure partielle : broker 7 muet');
    await expect(figure(page, 'rate')).toHaveText('—');
    await expect(figure(page, 'end')).toHaveText('—');
    await expect(head(page)).not.toContainText('Les tailles ne sont plus lues');
  });

  test('nothing advances: no hour invented, and what the partitions in progress have in common is said without a cause', async ({ page }) => {
    const items = [0, 1, 2].map((partition) => ({ topic: 'payments.ledger', partition, before: [1, 2, 3], after: [7, 2, 3], bytes: 1024 ** 3, state: 'moving', copied: 0 }));
    const receivers = [{ broker: 7, host: 'h7', rack: 'a', partitions: 3, moving: 3, pending: 0, done: 0, failed: 0, total_bytes: 3 * 1024 ** 3, copied_bytes: 0, fresh: false, lost: false }];
    await poseRunning(page, { eta: eta('stalled', { rate: 0, rate_per_receiver: 0 }), items, receivers });
    await page.goto('/c/atelier/moves?job=9');
    await expect(figure(page, 'rate')).toHaveText(/^0 \S+\/s$/);
    await expect(figure(page, 'end')).toHaveText('—');
    await expect(page.getByTestId('side-todo')).toContainText('toutes les copies en route vont vers lui');
    await expect(page.getByTestId('side-todo')).toContainText('broker 7');
    await expect(page.getByTestId('side-todo')).not.toContainText('cause');
  });

  test('a reader sees everything but the commands, and a long name is cut in the middle with the whole of it in the bubble', async ({ page }) => {
    const long = 'family:payments.settlement.eu-west.reconciliation-v2-with-a-very-long-family-name';
    await poseRunning(page, { target: long, eta: eta('running', { end_ms: Date.now() + 3 * 3_600_000 }) });
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/atelier/moves?job=9');
    await expect(page.getByTestId('move-readonly')).toContainText('Lecture seule');
    await expect(page.getByTestId('move-pause')).toHaveCount(0);
    await expect(page.getByTestId('move-cancel')).toHaveCount(0);
    await expect(page.getByTestId('move-rate')).toHaveCount(0);
    await expect(page.getByTestId('move-throttle')).toContainText('50 Mio/s');
    const title = page.getByTestId('move-job').locator('h2').first();
    await expect(title).toContainText('…');
    await expect(title).toHaveAttribute('title', /reconciliation-v2-with-a-very-long-family-name$/);
  });
});
