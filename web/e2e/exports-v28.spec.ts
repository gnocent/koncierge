import { test, expect, type Page, type Route } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { actionCall, login } from './helpers';
import { jobView } from './physique-helpers';

// The exports of the lists that had none (v28, lot 6 bis, C22.7: the moves, the replays, the schemas, Connect, the streams) and the
// words of a balance of the leaders (T18.32), on `atelier` and `streams`. The jobs of moves and of replays are forced into the answers
// (no job is run for a test of words), the other lists are read as they are.
test.beforeEach(async ({ page }) => {
  await login(page);
});

async function download(page: Page) {
  await page.getByTestId('export-button').click();
  const [d] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  const text = readFileSync(await d.path(), 'utf8');
  return { name: d.suggestedFilename(), text, lines: text.trim().split('\r\n').filter((l) => !l.startsWith('#')) };
}

const now = Date.now();
const job = (state: string, reason?: string) => ({
  id: 7,
  cluster: 'atelier',
  kind: 'placement.leaders',
  target: 'orders',
  actor: 'admin',
  state,
  reason,
  rate: 0,
  brokers: [1, 2, 3],
  created: now - 600_000,
  updated: now - 1000,
  counts: { done: 2, pending: 1 },
  bytes: {},
});
const items = [
  { topic: 'orders', partition: 0, before: [1, 2, 3], after: [2, 1, 3], bytes: 0, state: 'done' },
  { topic: 'orders', partition: 1, before: [2, 3, 1], after: [3, 2, 1], bytes: 0, state: 'done' },
  { topic: 'orders', partition: 2, before: [3, 1, 2], after: [1, 3, 2], bytes: 0, state: 'pending' },
];

async function forceJob(page: Page, state: string, reason?: string) {
  await page.route(/\/api\/v1\/clusters\/atelier\/moves(\?.*)?$/, (route: Route) => route.fulfill({ json: { items: [job(state, reason)] } }));
  await page.route(/\/api\/v1\/clusters\/atelier\/moves\/7(\?.*)?$/, (route: Route) => route.fulfill({ json: { job: job(state, reason), items } }));
}

test('a balance of the leaders has no throttle to speak of in its pause, its end and its cancellation', async ({ page }) => {
  const reason = page.getByTestId('move-reason');
  await forceJob(page, 'paused', 'operator');
  await page.goto('/c/atelier/moves');
  await expect(reason).toContainText('En pause : demandée par un opérateur.');
  await expect(reason).toContainText('gardent leur nouvel ordre');
  await expect(reason).not.toContainText('throttle');
  await page.unroute(/\/api\/v1\/clusters\/atelier\/moves(\?.*)?$/);
  await page.unroute(/\/api\/v1\/clusters\/atelier\/moves\/7(\?.*)?$/);

  for (const [state, said] of [['finishing', 'Tout est réordonné'], ['cancelling', 'Annulation en cours'], ['cancelled', 'Annulée : les partitions déjà réordonnées']] as const) {
    await forceJob(page, state);
    await page.goto('/c/atelier/moves');
    await expect(reason).toContainText(said);
    await expect(reason).not.toContainText('throttle');
    await page.unroute(/\/api\/v1\/clusters\/atelier\/moves(\?.*)?$/);
    await page.unroute(/\/api\/v1\/clusters\/atelier\/moves\/7(\?.*)?$/);
  }
});

test('the partitions of a real job are exported by the server, page by page, at the filter of the screen', async ({ page }) => {
  test.setTimeout(90_000);
  // A topic of its own, moved to one broker of each rack outside the replicas of its first partition (as placement.spec.ts does).
  const topic = `e2e-moves28-${Date.now().toString(36)}`;
  const made = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const creation = await (await actionCall(page, 'plan', made)).json();
  expect((await actionCall(page, 'execute', { ...made, fingerprint: creation.fingerprint })).ok()).toBe(true);
  const replicas = async (): Promise<number[][]> => (await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}`)).json()).partitions.map((p: { replicas: number[] }) => p.replicas);
  const before = await replicas();
  const map = await (await page.request.get('/api/v1/clusters/atelier/map')).json();
  const to: number[] = map.racks
    .map((d: { machines: { brokers: { id: number }[] }[] }) => d.machines.flatMap((m) => m.brokers).find((b) => !before[0].includes(b.id))?.id)
    .filter((id: number | undefined) => id !== undefined)
    .sort((a: number, b: number) => a - b);
  const from = [...new Set(before.flat())].filter((id) => !to.includes(id)).sort((a, b) => a - b);
  const body = { kind: 'placement.move', topic, from, brokers: to, rate: 50 * 1024 * 1024 };
  const plan = await (await actionCall(page, 'plan', body)).json();
  expect(plan.blockers, JSON.stringify(plan.blockers)).toEqual([]);
  const run = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm });
  expect(run.ok(), await run.text()).toBe(true);
  const jobs = async () => ((await (await page.request.get('/api/v1/clusters/atelier/moves')).json()).items ?? []) as { id: number; state: string; target: string }[];
  await expect.poll(async () => (await jobs()).find((j) => j.target === topic)?.state, { timeout: 60_000, intervals: [500] }).toBe('done');
  const job = (await jobs()).find((j) => j.target === topic)!;

  // The pages that the file reads are asked of the server, with the filter of the screen.
  const asked: string[] = [];
  page.on('request', (r) => {
    if (new URL(r.url()).pathname === `/api/v1/clusters/atelier/moves/${job.id}`) asked.push(new URL(r.url()).search);
  });
  await page.goto(`/c/atelier/moves?job=${job.id}&state=done`);
  await jobView(page, 'items');
  await expect(page.getByTestId('move-item').first()).toBeVisible();
  asked.length = 0;
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-atelier-moves-.*\.csv$/);
  expect(asked.some((q) => q.includes('limit=500') && q.includes('offset=0') && q.includes('state=done'))).toBe(true);
  expect(file.text).toContain('# filters={"job":' + job.id + ',"state":"done"}');
  expect(file.lines[0]).toBe('topic,partition,before,after,bytes,state');
  const rows = file.lines.slice(1);
  expect(rows).toHaveLength(3);
  for (const [i, row] of rows.entries()) expect(row).toMatch(new RegExp(`^${topic},${i},[\\d ]+,[\\d ]+,\\d+,done$`));
});

test('the partitions of a job are exported, whole (a job forced into the answers)', async ({ page }) => {
  await forceJob(page, 'paused', 'operator');
  await page.goto('/c/atelier/moves');
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-atelier-moves-.*\.csv$/);
  expect(file.lines[0]).toBe('topic,partition,before,after,bytes,state');
  expect(file.lines.slice(1)).toEqual(['orders,0,1 2 3,2 1 3,0,done', 'orders,1,2 3 1,3 2 1,0,done', 'orders,2,3 1 2,1 3 2,0,pending']);
});

test('the partitions of a replay are exported', async ({ page }) => {
  const replay = {
    id: 3, cluster: 'atelier', actor: 'admin', source: 'orders', target: 'orders-copy', spec: { keep_partitions: true }, state: 'paused', reason: 'operator',
    created: now - 600_000, updated: now - 1000, partitions: 2, partitions_done: 1, messages: 100, bytes: 5000, done_messages: 50, done_bytes: 2500, lost: 0,
  };
  const parts = [
    { partition: 0, from: 0, until: 50, next: 50, messages: 50, bytes: 2500, done_messages: 50, done_bytes: 2500 },
    { partition: 1, from: 0, until: 50, next: 10, messages: 50, bytes: 2500, done_messages: 10, done_bytes: 500 },
  ];
  await page.route(/\/api\/v1\/clusters\/atelier\/replays(\?.*)?$/, (route: Route) => route.fulfill({ json: { items: [replay] } }));
  await page.route(/\/api\/v1\/clusters\/atelier\/replays\/3(\?.*)?$/, (route: Route) => route.fulfill({ json: { job: replay, items: parts } }));
  await page.goto('/c/atelier/replays?as=table');
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-atelier-replays-.*\.csv$/);
  expect(file.lines[0]).toBe('partition,from,until,next,messages,bytes,done_messages,done_bytes');
  expect(file.lines).toHaveLength(3);
});

test('the subjects of the registry are exported, all of them', async ({ page }) => {
  const total = (await (await page.request.get('/api/v1/clusters/atelier/schemas?limit=1')).json()).total as number;
  expect(total).toBeGreaterThan(0);
  await page.goto('/c/atelier/schemas');
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-atelier-schemas-.*\.csv$/);
  expect(file.lines[0]).toMatch(/^subject,type,version,id,level/);
  expect(file.lines.length - 1).toBe(total);
});

test('the connectors are exported at the filters of the screen', async ({ page }) => {
  const total = (await (await page.request.get('/api/v1/clusters/atelier/connect?limit=1')).json()).total as number;
  expect(total).toBeGreaterThan(0);
  await page.goto('/c/atelier/connect');
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-atelier-connectors-.*\.csv$/);
  expect(file.lines[0]).toMatch(/^connect,name,type,class,state,health,task_states,topics/);
  expect(file.lines.length - 1).toBe(total);
});

test('the streams applications shown are exported', async ({ page }) => {
  await page.goto('/c/streams/streams');
  const rows = page.getByTestId('stream-row');
  await expect(rows.first()).toBeVisible();
  const shown = await rows.count();
  const file = await download(page);
  expect(file.name).toMatch(/^koncierge-streams-streams-.*\.csv$/);
  expect(file.lines[0]).toMatch(/^name,/);
  expect(file.lines.length - 1).toBe(shown);
  // An application with an anomaly: the cell holds the JSON of its anomalies, not "[object Object]".
  expect(file.text).not.toContain('[object Object]');
  const header = file.lines[0].split(',');
  const row = file.lines.find((l) => l.startsWith('orders-enricher,'))!;
  expect(row).toBeTruthy();
  expect(header).toContain('anomalies');
  expect(row).toMatch(/\[\{""topic"":"".+-repartition"",""group"":""[^"]+"",""lag"":\d+\}\]/);
});
