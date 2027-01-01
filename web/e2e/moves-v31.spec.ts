import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { baseURL } from './ports';
import { jobView } from './physique-helpers';
import { view } from './frame-helpers';
import { openFilters } from './conso-helpers';

// v31, lot F1b: the objective of filling of the disks, the view by broker of a job, the pause explained, the journal that
// says who moved the partitions. One block per part; the answers that the simulator cannot give are set by the page.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The list of the clusters, as the server serves it, with the objective of filling that the test sets on some. */
async function objective(page: Page, targets: Record<string, number>) {
  await page.route('**/api/v1/clusters', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.items ?? []) if (targets[c.id]) c.disk_target = targets[c.id];
    return route.fulfill({ response: r, json: body });
  });
}

// --- objective, thresholds ---------------------------------------------------------------

for (const who of ['admin', 'supa'] as const) {
  // `supa` operates no cluster: the same operator, told to the page as a super administrator.
test(`objective, thresholds (${who}): the curve of a disk and the preview say the objective of the cluster`, async ({ browser }) => {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  await login(page);
  if (who === 'supa') {
    await page.route('**/api/v1/session', async (route) => {
      const r = await route.fetch();
      return route.fulfill({ response: r, json: { ...(await r.json()), super: true } });
    });
  }
  await objective(page, { agents: 80, atelier: 70 });
  // The curve of a broker draws the warning line at the objective; the severe one stays at 95 %.
  await page.goto('/c/agents/b/1?tab=health&view=curves&win=1h');
  const disk = page.getByTestId('curve-broker_disk_ratio');
  await expect(disk.getByTestId('curve-limit-warn')).toHaveText('80 %', { timeout: 90_000 });
  await expect(disk.getByTestId('curve-limit-warn')).toHaveAttribute('data-at', '0.8');
  await expect(disk.getByTestId('curve-limit-bad')).toHaveText('95 %');

  // The warning of a plan that leaves a disk over the objective, said with the broker, the share after and the objective.
  const brokers = [1, 2].map((id) => ({ id, replicas: 10, replicas_after: 11, leaders: 2, leaders_after: 2, bytes: 0, bytes_after: 0, in: 1, out: 0, bytes_in: 1, disk_percent_after: id === 2 ? 74 : 12 }));
  const plan = {
    kind: 'placement.rebalance',
    target: 'atelier',
    destructive: true,
    confirm: 'atelier',
    reversible: false,
    blockers: [],
    warnings: [{ code: 'disk_over_target', detail: '2:74:70' }],
    after: { partitions: 1, bytes: 1024, rate: 50 * 1024 ** 2, brokers, moves: [] },
    fingerprint: 'x',
  };
  await page.route('**/api/v1/clusters/atelier/actions/plan', (r) => r.fulfill({ json: plan }));
  await page.goto('/c/atelier');
  await page.getByTestId('cluster-rebalance-action').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-disk_over_target')).toContainText('Le broker 2 passerait à 74 % de disque, au-dessus de l’objectif de remplissage de ce cluster (70 %)');
  await expect(page.getByTestId('action-warning-disk_over_target')).toContainText('le refus est à 90 %');
  // The way to the setting is for those who can open it: the super administrators.
  if (who === 'supa') await expect(page.getByTestId('action-warning-objective-link')).toHaveAttribute('href', '/settings?section=alerts');
  else await expect(page.getByTestId('action-warning-objective-link')).toHaveCount(0);
  // The disks before and after are drawn with the line of the objective of the cluster and the one of the refusal.
  await expect(page.getByTestId('plan-disk-2')).toHaveAttribute('data-after', '74');
  await expect(page.getByTestId('plan-disks-key')).toContainText('objectif de remplissage de ce cluster : 70 %');
  await expect(page.getByTestId('plan-disks-key')).toContainText('refus du plan : 90 %');
  await expect(page.getByTestId('plan-disk-2').locator('.obj')).toHaveAttribute('style', /top: 30%/);
  // The disk of the broker over the objective is flagged on its tile.
  await expect(page.getByTestId('preview-disk-2')).toHaveClass(/warn/);
  await expect(page.getByTestId('preview-disk-1')).not.toHaveClass(/warn/);
  await context.close();
});
}

// --- objective, setting ------------------------------------------------------------------

async function call(page: Page, method: 'GET' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

test('objective: a super administrator sets it per cluster after seeing the brokers already over it, a reader reads it', async ({ browser }) => {
  test.setTimeout(240_000);
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  await login(page, 'supa');
  const baseline = (await (await call(page, 'GET', '/settings')).json()).saved as number;
  try {
    // Brokers have a disk reading on `agents`: the broker of the file system at 92 % is over any objective up to 90.
    await expect
      .poll(async () => ((await (await page.request.get('/api/v1/clusters')).json()).items as { id: string; disk_percents?: unknown[] }[]).find((c) => c.id === 'agents')?.disk_percents?.length ?? 0, { timeout: 90_000 })
      .toBeGreaterThan(0);
    await page.goto('/settings?section=alerts&edit=1');
    await expect(page.getByTestId('settings-form')).toBeVisible();
    await page.getByTestId('settings-target-add').click();
    await page.getByTestId('settings-target-add:agents').click();
    const row = page.getByTestId('settings-target:agents');
    await row.getByTestId('settings-toggle:disk_target.clusters:90').click();
    const above = page.getByTestId('settings-target-above:agents');
    await expect(above).toContainText('déjà au-dessus de 90 %');
    await expect(above).toContainText('disque presque plein');
    const at90 = Number(await above.getAttribute('data-count'));
    // A lower objective can only count more brokers.
    await row.getByTestId('settings-toggle:disk_target.clusters:60').click();
    expect(Number(await page.getByTestId('settings-target-above:agents').getAttribute('data-count'))).toBeGreaterThanOrEqual(at90);
    await row.getByTestId('settings-toggle:disk_target.clusters:80').click();

    await page.getByTestId('settings-form-diff').click();
    await expect(page.getByTestId('settings-valid')).toBeVisible();
    await page.getByLabel('Commentaire').fill('e2e: objective of agents');
    await page.getByRole('button', { name: `Enregistrer la version ${baseline + 1}` }).click();
    await expect(page.getByTestId('settings-saved')).toContainText(`Version ${baseline + 1} enregistrée`);

    // Put in force at once; a reader reads it from the list of the clusters.
    const reader = await browser.newContext({ baseURL, locale: 'fr-FR' });
    const rp = await reader.newPage();
    await login(rp, 'lecteur');
    const list = (await (await rp.request.get('/api/v1/clusters')).json()).items as { id: string; disk_target: number }[];
    expect(list.find((c) => c.id === 'agents')?.disk_target).toBe(80);
    expect(list.filter((c) => c.id !== 'agents').every((c) => c.disk_target === 85)).toBe(true);
    await reader.close();
  } finally {
    const now = (await (await call(page, 'GET', '/settings')).json()).saved as number;
    if (now !== baseline) {
      const path = `/settings/versions/${baseline}/rollback`;
      const shown = await (await call(page, 'POST', path, { base_version: now, dry_run: true })).json();
      const r = await call(page, 'POST', path, { base_version: now, comment: 'e2e: back to the version found', confirm_weaker: true, confirmed: shown.weaker ?? [] });
      expect(r.status(), await r.text()).toBe(200);
    }
    await context.close();
  }
});

// --- by broker -------------------------------------------------------------------------------

const url = '/api/v1/clusters/atelier';
const slow = 1024;

interface Job {
  id: number;
  state: string;
  per_broker?: number;
}

const jobs = async (page: Page): Promise<Job[]> => (await (await page.request.get(`${url}/moves`)).json()).items ?? [];
const running = async (page: Page) => (await jobs(page)).find((j) => j.state !== 'done' && j.state !== 'cancelled');

async function command(page: Page, id: number, what: string) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`${url}/moves/${id}/${what}`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/** No job left running by a test before; the one the block started is cancelled at its end. */
async function clear(page: Page) {
  const left = await running(page);
  if (left) await command(page, left.id, 'cancel');
  await expect.poll(async () => (await running(page))?.id, { timeout: 60_000 }).toBeUndefined();
}

/** A copy of one partition of clickstream that lasts: 1 KiB/s. */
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

test.describe.serial('by broker', () => {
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

  test('by broker: the zone says which brokers receive and give, and the moves at once are set and audited', async ({ page }) => {
    await page.goto(`/c/atelier/moves?job=${id}`);
    await jobView(page, 'brokers');
    const zone = page.getByTestId('move-brokers');
    await expect(zone).toBeVisible();
    // The copy of the partition is on its way: one broker receives, one gives, and the leader has bytes to send.
    const rows = zone.getByTestId('move-broker-row');
    const cell = (col: string, text: RegExp) => rows.locator(`td[data-col="${col}"]`).filter({ hasText: text });
    // The places read out of 5 until it is changed.
    await expect(cell('receiving', /^1 sur 5$/)).toHaveCount(1, { timeout: 60_000 });
    await expect(cell('giving', /^1 sur 5$/)).toHaveCount(1);
    await expect(cell('receiving', /^0 sur 5$/)).toHaveCount((await rows.count()) - 1);
    await expect(cell('receive', /^(?!0 o$).*\d/)).toHaveCount(1);
    await expect(cell('send', /^(?!0 o$).*\d/)).not.toHaveCount(0);

    // 2 at once: the next lots only; the job goes on, the places read out of 2.
    await expect(page.getByTestId('move-conc-5')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('move-conc-2').click();
    await expect(page.getByTestId('move-conc-2')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('move-conc-apply').click();
    await expect.poll(async () => (await running(page))?.per_broker).toBe(2);
    await expect(cell('receiving', /^1 sur 2$/)).toHaveCount(1, { timeout: 20_000 });
    await expect(page.getByTestId('move-job')).toHaveAttribute('data-state', 'running');

    // A number that is not one of the five is refused.
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const bad = await page.request.post(`${url}/moves/${id}/concurrency`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' }, data: { per_broker: 7 } });
    expect(bad.status()).toBe(400);

    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    const entry = page.locator('[data-testid="journal-entry"][data-action="move.concurrency"]').first();
    await expect(entry).toContainText('Déplacements simultanés changés');
    // The table has no room for them: the values and the job are on the right, once the line is chosen.
    await entry.click();
    const column = page.getByTestId('object-detail');
    await expect(column).toContainText('5 → 2');
    await expect(column.getByTestId('audit-picked-job')).toContainText(`Réassignation n° ${id}`);
  });

  test('by broker: a reader (alice) sees the zone and the figure, without the blocks', async ({ browser }) => {
    const page = await browser.newPage();
    await login(page, 'alice');
    await page.goto(`/c/atelier/moves?job=${id}`);
    await jobView(page, 'brokers');
    await expect(page.getByTestId('move-brokers')).toBeVisible();
    await expect(page.getByTestId('move-conc-apply')).toHaveCount(0);
    await expect(page.getByTestId('move-conc-value')).toContainText('2 simultanés par broker');
    await page.close();
  });
});

// --- pause ---------------------------------------------------------------------------------

/** A job in pause as the page reads it; the answers of the cluster that the simulator cannot give are set by the page. */
async function pausedJob(page: Page, reason: string, pause: Record<string, unknown> | undefined, counts: Record<string, number> = { pending: 60, done: 60 }) {
  const job = {
    id: 7,
    cluster: 'atelier',
    kind: 'placement.rebalance',
    target: 'atelier',
    actor: 'admin',
    state: 'paused',
    reason,
    rate: 1048576,
    per_broker: 5,
    brokers: [],
    created: Date.now() - 3_600_000,
    updated: Date.now() - 600_000,
    counts,
    bytes: { done: 1024 },
  };
  const resumed: string[] = [];
  await page.route(/\/api\/v1\/clusters\/atelier\/moves(\?|$)/, (r) => r.fulfill({ json: { items: [job] } }));
  await page.route('**/api/v1/clusters/atelier/moves/7/resume', (r) => {
    resumed.push(r.request().method());
    return r.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/clusters/atelier/moves/7?*', (r) =>
    r.fulfill({ json: { job, items: [], progress: { copied: 0, to_copy: 0, bytes_known: false, throttle: 1048576, samples: [], ...(pause ? { pause } : {}) } } }),
  );
  return resumed;
}

const partition = (topic: string, p: number, isr: number[], under: boolean) => ({ topic, partition: p, known: true, replicas: [5, ...isr].filter((v, i, a) => a.indexOf(v) === i), isr, min: 2, under });

test('pause: the partitions that caused it, what they are now, what they have in common, and no click is taken for the user', async ({ page }) => {
  const resumed = await pausedJob(page, 'under_min_isr:3', {
    now: 'under_min_isr',
    total: 3,
    still_under: 2,
    common: [5],
    read_at: Date.now() - 60_000,
    partitions: [partition('payments.ledger.entries', 14, [7, 9], false), partition('payments.card-authorizations.v3', 2, [9], true), partition('payments.refunds.dlq', 0, [11], true)],
  });
  await page.goto('/c/atelier/moves?job=7');
  // The sentence of the pause is unchanged.
  await expect(page.getByTestId('move-reason')).toContainText('En pause : 3 partitions passées sous min.insync.replicas');
  const list = page.getByTestId('move-pause-partition');
  await expect(list).toHaveCount(3);
  await expect(list.nth(0)).toHaveAttribute('data-state', 'back');
  await expect(list.nth(0)).toContainText('revenue au-dessus du minimum');
  await expect(list.nth(1)).toHaveAttribute('data-state', 'still');
  await expect(list.nth(1)).toContainText('toujours sous le minimum');
  await expect(list.nth(1)).toContainText('minimum 2');
  // Their point in common is said without a cause, with the way to the broker.
  const common = page.getByTestId('move-pause-common');
  await expect(common).toContainText('les 2 ont une réplica sur le broker 5, sortie de l’ISR');
  await expect(common.getByRole('link', { name: /Broker 5/ })).toHaveAttribute('href', /\/b\/5/);
  // Health is not back: the page says so, and offers nothing beyond the usual button.
  await expect(page.getByTestId('move-not-healthy')).toContainText('Santé pas encore revenue');
  await expect(page.getByTestId('move-not-healthy')).toContainText('2 partitions sont encore sous leur minimum');
  await expect(page.getByTestId('move-healthy')).toHaveCount(0);
  expect(resumed).toEqual([]);
});

test('pause: health back for 10 minutes is said, with « Reprendre », which calls resume; nothing resumes by itself', async ({ page }) => {
  const resumed = await pausedJob(page, 'under_min_isr:1', {
    total: 1,
    still_under: 0,
    read_at: Date.now(),
    healthy_since: Date.now() - 11 * 60_000,
    partitions: [partition('payments.ledger.entries', 14, [7, 9], false)],
  });
  await page.goto('/c/atelier/moves?job=7');
  const box = page.getByTestId('move-healthy');
  await expect(box).toContainText('Santé revenue depuis 11 min');
  await expect(page.getByTestId('move-not-healthy')).toHaveCount(0);
  expect(resumed).toEqual([]);
  await box.getByTestId('move-healthy-resume').click();
  await expect.poll(() => resumed).toEqual(['POST']);
});

test('pause: a lost broker says how many partitions of the job name it, by state, and waits for a click', async ({ page }) => {
  await pausedJob(page, 'broker_lost:5', { now: 'broker_lost', total: 41, named: { pending: 12, moving: 3, done: 26 } });
  await page.goto('/c/atelier/moves?job=7');
  const lost = page.getByTestId('move-pause-lost');
  await expect(lost).toContainText('41 partitions du travail le nomment (12 en attente, 3 en cours, 26 terminées)');
  await expect(lost.getByRole('link', { name: /Broker 5/ })).toBeVisible();
  await expect(page.getByTestId('move-pause-detail')).toContainText('Elle attend un clic');
  // What the page says of the wait is the broker still missing, not "nothing holds the job".
  await expect(page.getByTestId('move-not-healthy')).toContainText('Un broker du travail manque encore');
  await expect(page.getByTestId('move-pause-partition')).toHaveCount(0);
});

test('pause: 50 partitions are listed, the rest is counted and sent to the problem of the overview; a long name is cut, whole in the bubble; one that is gone says so', async ({ page }) => {
  const long = 'payments.settlement.eu-west.reconciliation-v2.retry-after-failure';
  const many = Array.from({ length: 50 }, (_, i) => partition(i === 0 ? long : `t${i}`, i, [4], true));
  many[1] = { topic: 'gone', partition: 3, known: false } as ReturnType<typeof partition>;
  await pausedJob(page, 'under_min_isr:262', { now: 'under_min_isr', total: 262, still_under: 49, common: [8], partitions: many });
  await page.goto('/c/atelier/moves?job=7');
  await expect(page.getByTestId('move-pause-partition')).toHaveCount(50);
  const first = page.getByTestId('move-pause-partition').first().locator('a.who');
  await expect(first).toHaveAttribute('title', `${long} partition 0`);
  await expect(first).toContainText('…');
  await expect(page.getByTestId('move-pause-partition').nth(1)).toContainText('partition disparue du cluster');
  const rest = page.getByTestId('move-pause-rest');
  await expect(rest).toContainText('et 212 autres partitions sous leur minimum, sur 262');
  await expect(rest.getByRole('link', { name: /Problème «\ssous min.insync.replicas\s»/ })).toHaveAttribute('href', '/c/atelier?focus=under_min_isr');
  // 49 of the 50 kept are still under and 212 are not listed: the wait is not counted from the 50.
  await expect(page.getByTestId('move-not-healthy')).toContainText('Des partitions sont encore sous leur minimum');
});

test('pause: the page says what holds the job now, not what held it when the pause began (nothing listed under while others are, or no reading of the cluster)', async ({ page }) => {
  // The 50 kept are all back, 12 others are not: still not healthy, and said so.
  await pausedJob(page, 'under_min_isr:62', { now: 'under_min_isr', total: 62, still_under: 0, partitions: Array.from({ length: 50 }, (_, i) => partition(`t${i}`, i, [1, 2], false)) });
  await page.goto('/c/atelier/moves?job=7');
  await expect(page.getByTestId('move-not-healthy')).toContainText('Des partitions sont encore sous leur minimum');
  await expect(page.getByTestId('move-not-healthy')).not.toContainText('Rien ne retient plus');
  // The cluster no longer answers: it cannot be said back, whatever the pause was.
  await pausedJob(page, 'under_min_isr:1', { now: 'health_unknown', total: 1, still_under: 0, partitions: [partition('a', 0, [1, 2], false)] });
  await page.goto('/c/atelier/moves?job=7');
  await expect(page.getByTestId('move-not-healthy')).toContainText('ne lit plus le cluster');
  await expect(page.getByTestId('move-healthy')).toHaveCount(0);
});

test('pause: a pause of the operator, or after a restart, says nothing more than its sentence; a reader sees the health but has no button', async ({ browser }) => {
  const page = await browser.newPage();
  await login(page, 'alice');
  await pausedJob(page, 'restart', undefined);
  await page.goto('/c/atelier/moves?job=7');
  await expect(page.getByTestId('move-reason')).toContainText('Koncierge a redémarré');
  await expect(page.getByTestId('move-pause-detail')).toHaveCount(0);
  await page.close();

  const reader = await browser.newPage();
  await login(reader, 'alice');
  await pausedJob(reader, 'under_min_isr:1', { total: 1, still_under: 0, healthy_since: Date.now() - 12 * 60_000, partitions: [partition('a', 0, [1, 2], false)] });
  await reader.goto('/c/atelier/moves?job=7');
  await expect(reader.getByTestId('move-healthy')).toContainText('Santé revenue depuis 12 min');
  await expect(reader.getByTestId('move-healthy-resume')).toHaveCount(0);
  await reader.close();
});

// --- journal ---------------------------------------------------------------------------------

/** A change of replicas as the journal serves it: the job that sent the partition, when one did. */
function replicasLine(n: number, ts: number, over: { topic?: string; job?: number; kind?: string; target?: string; actor?: string; cluster?: string }) {
  const partition = n % 21;
  return {
    id: 0,
    ts,
    actor: '',
    action: 'change.replicas_changed',
    target: `${over.cluster ?? 'atelier'}/${over.topic ?? 'payments.ledger.entries'}/${partition}`,
    details: { from: [4, 7, 9], to: [4, 7, 9, 12] },
    nature: 'change',
    family: 'moves',
    change_id: `${over.cluster ?? 'atelier'}/w/${ts}-${n}`,
    cursor: `${ts}/${n}/atelier`,
    ...(over.job ? { job: over.job, job_kind: over.kind, job_target: over.target, job_actor: over.actor } : {}),
  };
}

test('journal: the changes of a job fold into one line that links to it, those outside Koncierge into another, and each unfolds', async ({ page }) => {
  const now = Date.now();
  const mine = { job: 48, kind: 'placement.rebalance', target: 'family:payments', actor: 'm.leroy' };
  const lines = [
    ...Array.from({ length: 34 }, (_, i) => replicasLine(i, now - 60_000 - i * 1000, mine)),
    {
      id: 5,
      ts: now - 3_600_000,
      actor: 's.diallo',
      action: 'action.topic.config',
      target: 'atelier/payments.ledger.entries',
      details: {},
      nature: 'gesture',
      family: 'topics',
    },
    ...Array.from({ length: 14 }, (_, i) => replicasLine(100 + i, now - 7_200_000 - i * 1000, { topic: 'orders.events' })),
    replicasLine(300, now - 9_000_000, { topic: 'orders.events', job: 49, kind: 'placement.move', target: 'orders.events/3', actor: 'a.martin' }),
  ];
  await page.route('**/api/v1/audit*', (route) => (route.request().url().includes('/audit/mine') ? route.continue() : route.fulfill({ json: lines })));
  await page.goto('/c/atelier/journal?show=changes&period=all');
  await view(page, 'audit-view-table');
  const folds = page.getByTestId('audit-fold');
  await expect(folds).toHaveCount(2);
  const job = folds.nth(0);
  await expect(job).toContainText('Réassignation n° 48 : Rééquilibrer la famille payments');
  await expect(job).toContainText('lancée par m.leroy');
  await expect(job).toContainText('34 changements de réplicas sur cette page (21 partitions)');
  await expect(job.getByTestId('audit-fold-link')).toHaveAttribute('href', /\/c\/atelier\/moves\?job=48/);
  const outside = folds.nth(1);
  await expect(outside).toContainText('Réassignation hors de Koncierge');
  await expect(outside).toContainText('14 changements de réplicas');
  // The line of the series says who on the right, once chosen.
  const column = page.getByTestId('object-detail');
  await outside.click();
  await expect(column).toContainText('Kafka ne dit pas qui');
  // Nothing says "author unknown" for a change of replicas; a single one reads on its own line, with its job on the right.
  await expect(page.getByTestId('audit-change-unknown')).toHaveCount(0);
  const changes = (topic: string) => page.locator(`[data-testid="journal-entry"][data-action="change.replicas_changed"][data-target^="${topic}/"]`);
  await expect(changes('orders.events')).toHaveCount(1);
  await changes('orders.events').click();
  await expect(column.getByTestId('audit-change-job')).toHaveText('Réassignation n° 49 ↗');
  await expect(column.getByTestId('audit-picked-job')).toHaveAttribute('href', /\/c\/atelier\/moves\?job=49/);
  // Unfolding shows the changes under the line, and folding hides them.
  await expect(changes('payments.ledger.entries')).toHaveCount(0);
  await job.getByTestId('audit-fold-toggle').click();
  await expect(changes('payments.ledger.entries')).toHaveCount(34);
  await job.getByTestId('audit-fold-toggle').click();
  await expect(changes('payments.ledger.entries')).toHaveCount(0);
  await outside.getByTestId('audit-fold-toggle').click();
  await expect(changes('orders.events').filter({ hasText: 'hors de Koncierge' })).toHaveCount(14);
});

test.describe.serial('journal, a real job', () => {
  test.beforeAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await clear(page);
    await page.close();
  });

  test('journal: a topic moved by a job of Koncierge reads "Réassignation n° N" in the changes, and the filter « Réassignations » takes it off', async ({ page }) => {
    test.setTimeout(240_000);
    const topic = await (await page.request.get(`${url}/topics/clickstream`)).json();
    const { replicas } = topic.partitions[1] as { replicas: number[] };
    const map = await (await page.request.get(`${url}/map`)).json();
    const all: number[] = map.racks.flatMap((r: { machines: { brokers: { id: number }[] }[] }) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
    await act(page, { kind: 'placement.move', topic: 'clickstream', partition: 1, from: [replicas[0]], brokers: all.filter((id) => !replicas.includes(id)), rate: 50 * 1024 * 1024 });
    const id = (await running(page))!.id;
    await expect.poll(async () => (await jobs(page)).find((j) => j.id === id)?.state, { timeout: 150_000, intervals: [3000] }).toBe('done');
    // The changes of replicas fold with the limits that the job set and took off, under a line with its link; a change left alone by
    // the filters is a line of its own.
    const ofJob = page.getByTestId('audit-fold').filter({ has: page.locator(`a[href*="/moves?job=${id}"]`) });
    const alone = page.locator('[data-testid="journal-entry"][data-action="change.replicas_changed"][data-target="clickstream/1"]');
    const line = ofJob.filter({ hasText: /changements? de réplicas/ }).or(alone).first();
    await expect(async () => {
      await page.goto('/c/atelier/journal?show=changes&period=all');
      await view(page, 'audit-view-table');
      await expect(line).toBeVisible({ timeout: 3000 });
    }).toPass({ timeout: 120_000 });
    // Said once, whichever way the page shows it (a line or a series of two), with the link to the job.
    await line.click({ position: { x: 5, y: 5 } });
    await expect(page.locator(`a[href*="/moves?job=${id}"]`).first()).toHaveText(`Réassignation n° ${id} ↗`);
    await expect(page.getByText('auteur inconnu').filter({ hasText: /réplicas/ })).toHaveCount(0);
    // The page is opened again: nothing is chosen on the right for what follows.
    await page.goto('/c/atelier/journal?show=changes&period=all');
    await view(page, 'audit-view-table');
    // The family of the reassignments is a block of the filter « Type d’action »: chosen, the changes of replicas stay; another kind
    // chosen in its place (« Réassignations et rejeux » no longer lit), none is left on the page, folded or not.
    await openFilters(page);
    await page.getByTestId('audit-kind-moves').click();
    await expect(line).toBeVisible();
    await page.getByTestId('audit-kind-moves').click();
    await page.getByTestId('audit-kind-topics').click();
    await expect(page.getByTestId('audit-kind-moves')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.locator('[data-action="change.replicas_changed"]')).toHaveCount(0);
    // Its limits are settings of the topic: they stay among those, and only they.
    await expect(page.getByTestId('audit-fold').filter({ hasText: /de réplicas/ })).toHaveCount(0);
    for (const fold of await ofJob.all()) await expect(fold).toContainText(/changements? de limite/);
  });
});
