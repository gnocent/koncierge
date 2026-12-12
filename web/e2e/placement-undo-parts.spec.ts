import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { jobView } from './physique-helpers';

// Part of a job taken back (step 5c of the v10), on `atelier`, the cluster open to actions.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';

interface Job {
  id: number;
  state: string;
}
type Placement = Record<string, number[]>;

const jobs = async (page: Page): Promise<Job[]> => (await (await page.request.get(`${url}/moves`)).json()).items ?? [];
const running = async (page: Page) => (await jobs(page)).find((j) => j.state !== 'done' && j.state !== 'cancelled');

async function post(page: Page, path: string) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`${url}/${path}`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/** The plans serve the last reading of the cluster: read it again once a job is over. */
async function settled(page: Page, id?: number) {
  await expect
    .poll(async () => (await jobs(page)).find((j) => id === undefined || j.id === id)?.state, { timeout: 100_000, intervals: [500] })
    .toBe('done');
  expect((await post(page, 'refresh')).ok()).toBe(true);
}

test.beforeEach(async ({ page }) => {
  await login(page);
  // A job left by a test stopped half-way would block the next ones.
  const left = await running(page);
  if (left) await post(page, `moves/${left.id}/cancel`);
  await expect.poll(async () => (await running(page))?.id, { timeout: 30_000 }).toBeUndefined();
  expect((await post(page, 'refresh')).ok()).toBe(true);
});

const TOPICS = ['payments', 'orders'];

/** The replicas of every partition of the two topics, "topic/partition" to brokers. */
async function placement(page: Page): Promise<Placement> {
  const out: Placement = {};
  for (const name of TOPICS) {
    const { partitions } = await (await page.request.get(`${url}/topics/${name}`)).json();
    for (const p of partitions as { id: number; replicas: number[] }[]) out[`${name}/${p.id}`] = p.replicas;
  }
  return out;
}

const isPlan = (r: { url: () => string }) => r.url().endsWith('/actions/plan');

test('part of a job goes back, the partition moved by hand since is marked and unchecked', async ({ page }) => {
  test.setTimeout(300_000);
  const brokers = ((await (await page.request.get(`${url}/map`)).json()).racks as { machines: { brokers: { id: number }[] }[] }[]).flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
  const start = await placement(page);

  // The broker that holds the most partitions of the two topics, some of each: a job of three at least.
  const held = (b: number) => Object.entries(start).filter(([, r]) => r.includes(b)).map(([k]) => k);
  const holder = brokers.filter((b) => TOPICS.every((n) => held(b).some((k) => k.startsWith(`${n}/`)))).sort((a, b) => held(b).length - held(a).length)[0];
  expect(holder, 'a broker holds a partition of each topic').toBeDefined();
  const items = held(holder);
  expect(items.length).toBeGreaterThanOrEqual(3);
  const byTopic = (name: string) => items.filter((k) => k.startsWith(`${name}/`)).map((k) => Number(k.split('/')[1]));

  // The job: the copies of those partitions leave that broker, in one job.
  const jobsBefore = (await jobs(page)).length;
  await act(page, {
    kind: 'placement.move',
    from: [holder],
    brokers: brokers.filter((b) => b !== holder),
    parts: TOPICS.map((topic) => ({ topic, partitions: byTopic(topic) })),
  });
  const job = (await jobs(page))[0];
  expect((await jobs(page)).length).toBe(jobsBefore + 1);
  await settled(page, job.id);
  const afterJob = await placement(page);
  for (const k of items) expect(afterJob[k], k).not.toContain(holder);

  // One of them is moved again by hand: it is where the job left it no more.
  const crowded = TOPICS.find((n) => byTopic(n).length > 1)!;
  const hand = `${crowded}/${byTopic(crowded)[0]}`;
  const leaves = afterJob[hand].at(-1)!;
  await act(page, {
    kind: 'placement.move',
    topic: crowded,
    partition: byTopic(crowded)[0],
    from: [leaves],
    brokers: brokers.filter((b) => b !== holder && b !== leaves),
  });
  await settled(page);
  const byHand = await placement(page);
  expect(byHand[hand]).not.toEqual(afterJob[hand]);
  expect(byHand[hand]).not.toEqual(start[hand]);

  // The form: the grids of the job's two topics, only the partitions of the job, the moved one marked and unchecked.
  await page.goto(`${base}/moves?job=${job.id}`);
  await page.getByTestId('move-undo').click();
  await expect(page.getByTestId('action-panel')).toContainText(`Défaire une partie du travail n° ${job.id}`);
  for (const topic of TOPICS) {
    await expect(page.getByTestId(`undo-${topic}`)).toBeVisible();
    await expect(page.getByTestId(`undo-${topic}`).locator('button.part')).toHaveCount(byTopic(topic).length);
  }
  const [handTopic, handId] = hand.split('/');
  const moved = page.getByTestId(`undo-${handTopic}-${handId}`);
  await expect(moved).toHaveAttribute('data-marked', 'true');
  await expect(moved).toHaveAttribute('aria-pressed', 'false');
  for (const k of items.filter((k) => k !== hand)) {
    const [topic, id] = k.split('/');
    await expect(page.getByTestId(`undo-${topic}-${id}`)).toHaveAttribute('aria-pressed', 'true');
  }
  await expect(page.getByTestId('undo-count')).toContainText(`${items.length - 1} choisies sur ${items.length}`);
  // The preview comes with the form, read on the present state: only the partitions checked.
  await expect(page.getByTestId('undo-table')).toBeVisible();
  await expect(page.getByTestId('undo-row')).toHaveCount(items.length - 1);
  await expect(page.getByTestId('undo-since')).toHaveCount(0);

  // Checked all the same, it is said: it moved since, and goes back to before the job.
  await moved.click();
  await expect(page.getByTestId('undo-row')).toHaveCount(items.length);
  await expect(page.getByTestId('undo-since')).toHaveCount(1);
  await expect(page.getByTestId('undo-row').filter({ has: page.getByTestId('undo-since') })).toHaveAttribute('data-partition', `${handTopic}-${handId}`);
  await expect(page.getByTestId('action-warning-undo_moved_since')).toContainText('1 partition(s) ont bougé depuis ce travail');
  const since = page.getByTestId('undo-row').filter({ has: page.getByTestId('undo-since') });
  await expect(since).toContainText(byHand[hand].join(' '));
  await expect(since).toContainText(start[hand].join(' '));
  await moved.click();
  await expect(page.getByTestId('undo-since')).toHaveCount(0);

  // One partition per topic goes back; the request carries `parts`.
  const [firstTopic, secondTopic] = [...TOPICS].sort();
  const chosen = Object.fromEntries(TOPICS.map((topic) => [topic, byTopic(topic).find((id) => `${topic}/${id}` !== hand)!]));
  for (const topic of TOPICS) await page.getByTestId(`undo-${topic}-none`).click();
  const wanted = [firstTopic, secondTopic].map((topic) => ({ topic, partitions: [chosen[topic]] }));
  const planned = page.waitForRequest((r) => isPlan(r) && JSON.stringify(r.postDataJSON().parts) === JSON.stringify(wanted));
  for (const topic of TOPICS) await page.getByTestId(`undo-${topic}-${chosen[topic]}`).click();
  const sent = (await planned).postDataJSON();
  expect(sent.kind).toBe('placement.undo');
  expect(sent.job).toBe(job.id);
  await expect(page.getByTestId('undo-row')).toHaveCount(2);
  await expect(page.getByTestId('undo-since')).toHaveCount(0);
  await expect(page.getByTestId('undo-count')).toContainText(`2 choisies sur ${items.length}`);
  await expect(page.getByTestId('action-confirm')).toContainText('Défaire ces 2 partitions');

  await page.getByTestId('action-confirm').click();
  // The job of the way back, followed at once.
  await expect.poll(() => new URL(page.url()).searchParams.get('job')).not.toBe(String(job.id));
  const back = Number(new URL(page.url()).searchParams.get('job'));
  expect(back).toBeGreaterThan(job.id);
  await expect(page.getByTestId('move-job')).toContainText(`Retour partiel de la réassignation n° ${job.id}`);
  await jobView(page, 'items');
  await expect(page.getByTestId('move-item')).toHaveCount(2);
  await settled(page, back);

  // The oracle, by the topology: the two partitions chosen are where they were before the job, and no other moved.
  const end = await placement(page);
  for (const topic of TOPICS) expect(end[`${topic}/${chosen[topic]}`], `${topic}/${chosen[topic]}`).toEqual(start[`${topic}/${chosen[topic]}`]);
  const backKeys = TOPICS.map((topic) => `${topic}/${chosen[topic]}`);
  for (const k of Object.keys(end).filter((k) => !backKeys.includes(k))) expect(end[k], k).toEqual(byHand[k]);
});

// The button says what the plan takes back, not what is checked: a partition already back is checked and left out.
test('the button of a partial undo counts the partitions of the plan, and says those left out', async ({ page }) => {
  test.setTimeout(300_000);
  const brokers = ((await (await page.request.get(`${url}/map`)).json()).racks as { machines: { brokers: { id: number }[] }[] }[]).flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
  const start = await placement(page);
  const held = (b: number) => Object.entries(start).filter(([, r]) => r.includes(b)).map(([k]) => k);
  const holder = brokers.filter((b) => TOPICS.every((n) => held(b).some((k) => k.startsWith(`${n}/`)))).sort((a, b) => held(b).length - held(a).length)[0];
  expect(holder, 'a broker holds a partition of each topic').toBeDefined();
  const items = held(holder);
  expect(items.length).toBeGreaterThanOrEqual(3);
  const byTopic = (name: string) => items.filter((k) => k.startsWith(`${name}/`)).map((k) => Number(k.split('/')[1]));

  await act(page, {
    kind: 'placement.move',
    from: [holder],
    brokers: brokers.filter((b) => b !== holder),
    parts: TOPICS.map((topic) => ({ topic, partitions: byTopic(topic) })),
  });
  const job = (await jobs(page))[0];
  await settled(page, job.id);

  // One of them goes back by a first partial undo: it is where it was before the job, so a second one leaves it out.
  const back = items[0];
  const [backTopic, backId] = back.split('/');
  await act(page, { kind: 'placement.undo', job: job.id, parts: [{ topic: backTopic, partitions: [Number(backId)] }] });
  await settled(page);

  await page.goto(`${base}/moves?job=${job.id}`);
  await page.getByTestId('move-undo').click();
  await expect(page.getByTestId('action-panel')).toContainText(`Défaire une partie du travail n° ${job.id}`);
  // It is marked (it is not where the job left it) and unchecked: check it, with all the others.
  const returned = page.getByTestId(`undo-${backTopic}-${backId}`);
  await expect(returned).toHaveAttribute('data-marked', 'true');
  await expect(returned).toHaveAttribute('aria-pressed', 'false');
  await returned.click();
  await expect(page.getByTestId('undo-count')).toContainText(`${items.length} choisies sur ${items.length}`);
  // The plan takes back all but that one.
  await expect(page.getByTestId('undo-row')).toHaveCount(items.length - 1);
  await expect(page.getByTestId('action-confirm')).toHaveText(`Défaire ces ${items.length - 1} partitions`);
  await expect(page.getByTestId('action-said')).toContainText('1 partition cochée est écartée');
  await expect(page.getByTestId('action-said')).toContainText('déjà revenue');

  // Unchecked again, nothing is left out, and nothing is said.
  await returned.click();
  await expect(page.getByTestId('action-confirm')).toHaveText(`Défaire ces ${items.length - 1} partitions`);
  await expect(page.getByTestId('action-said')).toHaveCount(0);
});

// One button on a job over (the maquette): its form lists the partitions of the job, all checked at first. All checked,
// none moved since, is the whole undo as before the grids; fewer, a partial one that carries `parts` and its bytes.
test('a job over has one "Défaire…" button: all checked is the whole undo, fewer is a partial one', async ({ page }) => {
  test.setTimeout(300_000);
  const brokers = ((await (await page.request.get(`${url}/map`)).json()).racks as { machines: { brokers: { id: number }[] }[] }[]).flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => b.id)));
  const start = await placement(page);
  const held = (b: number) => Object.entries(start).filter(([, r]) => r.includes(b)).map(([k]) => k);
  const holder = brokers.filter((b) => TOPICS.every((n) => held(b).some((k) => k.startsWith(`${n}/`)))).sort((a, b) => held(b).length - held(a).length)[0];
  expect(holder, 'a broker holds a partition of each topic').toBeDefined();
  const items = held(holder);
  expect(items.length).toBeGreaterThanOrEqual(3);
  const byTopic = (name: string) => items.filter((k) => k.startsWith(`${name}/`)).map((k) => Number(k.split('/')[1]));
  await act(page, { kind: 'placement.move', from: [holder], brokers: brokers.filter((b) => b !== holder), parts: TOPICS.map((topic) => ({ topic, partitions: byTopic(topic) })) });
  const job = (await jobs(page))[0];
  await settled(page, job.id);

  const asked: Record<string, unknown>[] = [];
  page.on('request', (r) => {
    if (isPlan(r)) asked.push(r.postDataJSON());
  });
  await page.goto(`${base}/moves?job=${job.id}`);
  // A single button, "Défaire…", and no second one for a part.
  await expect(page.getByTestId('move-undo')).toHaveCount(1);
  await expect(page.getByTestId('move-undo-part')).toHaveCount(0);
  await expect(page.getByTestId('move-undo')).toContainText('Défaire…');
  await page.getByTestId('move-undo').click();

  // Everything checked: the whole undo of before, its words and its request without `parts`.
  await expect(page.getByTestId('undo-count')).toContainText(`${items.length} choisies sur ${items.length}`);
  await expect(page.getByTestId('action-panel')).toContainText(`Défaire la réassignation n° ${job.id}`);
  await expect(page.getByTestId('placement-help')).toContainText('Les données sont recopiées');
  await expect(page.getByTestId('placement-summary')).toContainText('à déplacer');
  await expect(page.getByTestId('action-confirm')).toHaveText('Lancer le retour');
  expect(asked.at(-1)).toMatchObject({ kind: 'placement.undo', job: job.id });
  expect(asked.at(-1)).not.toHaveProperty('parts');

  // One left out: a partial undo, its words, its `parts`, and the bytes in its sum.
  const [topic, id] = items[0].split('/');
  const plan = page.waitForResponse((r) => isPlan(r.request()) && r.request().postDataJSON().parts !== undefined);
  await page.getByTestId(`undo-${topic}-${id}`).click();
  const planned = await (await plan).json();
  await expect(page.getByTestId('action-panel')).toContainText(`Défaire une partie du travail n° ${job.id}`);
  await expect(page.getByTestId('action-confirm')).toHaveText(`Défaire ces ${items.length - 1} partitions`);
  expect(planned.after.bytes, 'the simulator topics hold data').toBeGreaterThan(0);
  await expect(page.getByTestId('undo-sum')).toContainText('à copier');
  expect(asked.at(-1)).toHaveProperty('parts');

  // Checked again, it is the whole undo once more.
  await page.getByTestId(`undo-${topic}-${id}`).click();
  await expect(page.getByTestId('action-confirm')).toHaveText('Lancer le retour');
  expect(asked.at(-1)).not.toHaveProperty('parts');
});
