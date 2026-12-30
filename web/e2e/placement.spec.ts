import { test, expect, type Browser, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { prefs, view } from './frame-helpers';
import { baseURL } from './ports';
import { topicAct } from './donnees-helpers';
import { brokerAct, tableView, jobView } from './physique-helpers';

// Moving replicas, on `atelier`, the one cluster open to actions. A cluster runs
// one job at a time and a copy lasts 30 s at least on the simulator: what needs a
// job that lasts asks for a throttle of 1 KiB/s, and only the tests about the end
// of a job wait for it.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';
const slow = '0.001';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

const panel = (page: Page) => page.getByTestId('action-panel');
const seeButton = (page: Page) => page.getByTestId('action-preview-button');
const preview = (page: Page) => page.getByTestId('placement-preview');
const summary = (page: Page) => page.getByTestId('placement-summary');
const confirm = (page: Page) => page.getByTestId('action-confirm');
const done = (page: Page) => page.getByTestId('action-done');
const job = (page: Page) => page.getByTestId('move-job');

interface Job {
  id: number;
  state: string;
  rate: number;
}

const jobs = async (page: Page): Promise<Job[]> => (await (await page.request.get(`${url}/moves`)).json()).items ?? [];
const running = async (page: Page) => (await jobs(page)).find((j) => j.state !== 'done' && j.state !== 'cancelled');

async function command(page: Page, id: number, what: string) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`${url}/moves/${id}/${what}`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/**
 * Reads the cluster again and waits for the reading. The pages and the plans serve the
 * last reading, taken every 30 s: one begun now holds what the jobs of the tests before did.
 */
async function reread(page: Page) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post(`${url}/refresh`, { headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  expect(r.ok(), await r.text()).toBe(true);
}

/**
 * A cluster the test can count on: no job running, and every leader the preferred one. The jobs of the tests before leave
 * their marks: one cancelled half-way keeps the replicas it had reordered (the old leader stays until it is elected), a
 * job still stopping is a `move_job_running` blocker for the plans that follow, and what they did is not in the last
 * reading, taken every 30 s. Waits for the reading that follows the election rather than trusting one.
 */
async function healthy(page: Page) {
  // A job left by a test stopped half-way would block the next ones.
  const left = await running(page);
  if (left) await command(page, left.id, 'cancel');
  await expect.poll(async () => (await running(page))?.id, { timeout: 30_000 }).toBeUndefined();
  // The election to make, as the plan of the API counts it from the last reading: nothing to elect says `no_change`, alone.
  await reread(page);
  await expect
    .poll(
      async () => {
        const plan = await (await actionCall(page, 'plan', { kind: 'placement.leaders' })).json();
        const codes = (plan.blockers ?? []).map((n: { code: string }) => n.code);
        if (!codes.length) {
          await act(page, { kind: 'placement.leaders' });
          await reread(page);
        }
        return codes.join();
      },
      { timeout: 60_000, intervals: [500] },
    )
    .toBe('no_change');
}

test.beforeEach(async ({ page }) => {
  await login(page);
  await healthy(page);
});

const topicOf = async (page: Page, name: string) => (await page.request.get(`${url}/topics/${name}`)).json();
const replicasOf = async (page: Page, name: string): Promise<number[][]> => (await topicOf(page, name)).partitions.map((p: { replicas: number[] }) => p.replicas);

/** One broker of each rack, outside the replicas of the first partition. */
async function targets(page: Page, name: string): Promise<number[]> {
  const map = await (await page.request.get(`${url}/map`)).json();
  const [first] = await replicasOf(page, name);
  return map.racks.map((d: { machines: { brokers: { id: number }[] }[] }) => d.machines.flatMap((m) => m.brokers).find((b) => !first.includes(b.id))?.id);
}

interface MapRack {
  name: string;
  machines: { name: string; brokers: { id: number; replicas: number; lost: boolean }[] }[];
}

/** The racks of the map of the cluster, with their hosts and brokers. */
const racksOf = async (page: Page): Promise<MapRack[]> => (await (await page.request.get(`${url}/map`)).json()).racks;
/** The brokers of a rack that are alive, in order. */
const aliveIn = (rack: MapRack): number[] => rack.machines.flatMap((m) => m.brokers.filter((b) => !b.lost).map((b) => b.id)).sort((x, y) => x - y);
const asc = (ids: number[]) => [...ids].sort((x, y) => x - y);
/** What a counter of the pickers says. */
const picked = (n: number) => `${n} ${n > 1 ? 'choisis' : 'choisi'}`;
const isPlan = (r: { url: () => string }) => r.url().endsWith('/actions/plan');

/** Everything onto the brokers given: the copies of every other broker that
 * holds the topic leave, and only those brokers may receive. */
async function moveTo(page: Page, to: number[]) {
  await expect(page.getByTestId('source-picker')).toBeVisible();
  const holders = page.locator('[data-testid^="from-broker-"]:not([disabled])');
  for (const id of await holders.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid') ?? ''))) {
    if (!to.includes(Number(id.replace('from-broker-', '')))) await page.getByTestId(id).click();
  }
  await page.getByTestId('pick-none').click();
  for (const id of to) await page.getByTestId(`pick-broker-${id}`).click();
}

/** A throttle off the notches, in MiB/s, typed behind the slider. */
async function throttle(page: Page, mib: string) {
  await page.getByTestId('action-rate-exact-open').click();
  await page.getByTestId('action-rate-exact').fill(mib);
}

/** Opens the reassignment of a topic and asks for its preview. */
async function reassign(page: Page, topic: string, to: number[], rate?: string) {
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await moveTo(page, to);
  if (rate) await throttle(page, rate);
  await seeButton(page).click();
}

/** Only this partition of the topic leaves. */
async function onlyPartition(page: Page, id: number) {
  await page.getByTestId('action-parts-none').click();
  await page.getByTestId(`action-parts-${id}`).click();
}

/** A job that lasts, followed on its screen. */
async function lasting(page: Page, topic = 'orders') {
  await reassign(page, topic, await targets(page, topic), slow);
  await confirm(page).click();
  await expect(page).toHaveURL(/\/moves\?job=\d+/);
  await expect(job(page)).toHaveAttribute('data-state', 'running');
}

import { problems as firstProblems } from './physique-helpers';

/** What a line of the journal did is told in the column: chooses the line, and returns that telling. */
async function firstSheet(page: Page, entry: ReturnType<Page['locator']>) {
  await entry.click();
  return page.getByTestId('audit-sheet-entry');
}

test('a reassignment is read on the map, broker by broker, then runs and is followed to its end', async ({ page }) => {
  test.setTimeout(120_000);
  const topic = 'payments';
  const before = await replicasOf(page, topic);
  const to = await targets(page, topic);

  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await expect(panel(page)).toContainText('Réassigner payments');
  await expect(page.getByTestId('action-rate')).toHaveAttribute('aria-valuenow', '50');
  // The boxes of the map: a box each, by rack and host, what leaves then
  // where it may go. Nothing leaves yet, and every broker may receive.
  await expect(page.getByTestId('source-picker')).toContainText('dc-a');
  await expect(page.getByTestId('broker-picker')).toContainText('kafka-b');
  await expect(page.getByTestId('broker-picked')).toHaveText('12 choisis');
  await expect(seeButton(page)).toBeDisabled();
  // A broker that holds nothing of the topic has nothing to send.
  const holders = [...new Set(before.flat())];
  const idle = [...Array(12).keys()].map((i) => i + 1).find((id) => !holders.includes(id));
  if (idle !== undefined) await expect(page.getByTestId(`from-broker-${idle}`)).toBeDisabled();
  await moveTo(page, to);
  await expect(page.getByTestId('broker-picked')).toHaveText('3 choisis');
  await expect(page.getByTestId(`pick-broker-${to[0]}`)).toHaveAttribute('aria-pressed', 'true');
  await seeButton(page).click();

  await expect(page.getByTestId('action-preview')).toContainText('rien n’est encore écrit');
  await expect(summary(page)).toContainText('3 partitions à déplacer');
  await expect(summary(page)).toContainText('à copier');
  await expect(summary(page)).toContainText('50 Mio/s');

  // Every broker, in its rack and on its host.
  await expect(preview(page).locator('[data-testid^="preview-broker-"]')).toHaveCount(12);
  await expect(page.getByTestId('preview-rack-dc-a').getByTestId('preview-machine-kafka-a')).toBeVisible();

  // What the API says of each broker is what its tile says.
  const from = holders.filter((id) => !to.includes(id)).sort((a, b) => a - b);
  const body = { kind: 'placement.move', topic, from, brokers: [...to].sort((a, b) => a - b), rate: 50 * 1024 * 1024 };
  const plan = await (await actionCall(page, 'plan', body)).json();
  expect(plan.after.partitions).toBe(3);
  for (const b of plan.after.brokers) {
    const tile = page.getByTestId(`preview-broker-${b.id}`);
    await expect(tile).toHaveAttribute('data-replicas', String(b.replicas));
    await expect(tile).toHaveAttribute('data-after', String(b.replicas_after));
    await expect(tile).toHaveAttribute('data-in', String(b.in));
    await expect(tile).toHaveAttribute('data-out', String(b.out));
    await expect(tile).toHaveAttribute('data-leaders-after', String(b.leaders_after));
    await expect(tile).toHaveAttribute('data-moved', String(b.in > 0 || b.out > 0 || b.leaders !== b.leaders_after));
  }
  // What comes from a leader in another rack, as the API counts it.
  if (plan.after.bytes_between_racks) await expect(page.getByTestId('plan-between-racks')).toContainText('depuis un autre rack');
  else await expect(page.getByTestId('plan-between-racks')).toHaveCount(0);
  const arrives = plan.after.brokers.find((b: { in: number }) => b.in > 0);
  await expect(page.getByTestId(`preview-in-${arrives.id}`)).toContainText(`+${arrives.in} arrivent`);
  await expect(page.getByTestId(`preview-disk-${arrives.id}`)).toContainText('disque');

  // The moves, folded, and each one says who leaves and who arrives.
  await expect(page.getByTestId('placement-move').first()).toBeHidden();
  await page.getByTestId('placement-moves').locator('summary').click();
  await expect(page.getByTestId('placement-move')).toHaveCount(3);
  await expect(page.getByTestId('placement-move').first()).toContainText('payments');
  expect(await replicasOf(page, topic)).toEqual(before);

  await expect(page.getByTestId('action-hint')).toContainText('Réassignations');
  await confirm(page).click();

  // The screen of the follow-up takes over.
  await expect(page).toHaveURL(/\/c\/atelier\/moves\?job=\d+/);
  await expect(done(page)).toContainText('Travail lancé : Réassignation de payments');
  await expect(page.getByTestId('tab-moves')).toHaveAttribute('aria-current', 'page');
  await expect(job(page)).toContainText('Réassignation de payments');
  await expect(page.getByTestId('move-state')).toHaveText('En cours');
  await expect(page.getByTestId('move-partitions')).toContainText('sur 3');
  await tableView(page, 'moves');
  await expect(page.getByTestId('move-item')).toHaveCount(3);
  await expect(page.getByTestId('move-rate')).toHaveValue('50');

  // Nobody reloads: the screen reads again as long as the job has something to do.
  await expect(job(page)).toHaveAttribute('data-state', 'done', { timeout: 90_000 });
  await expect(page.getByTestId('move-state')).toHaveText('Terminée');
  await expect(page.getByTestId('move-partitions')).toContainText('3 sur 3');
  await expect(page.getByTestId('move-bytes')).toContainText('sur');
  await expect(page.getByTestId('move-pause')).toHaveCount(0);
  await expect(page.getByTestId('move-cancel')).toHaveCount(0);
  await expect(page.getByTestId('move-throttle')).toContainText('50 Mio/s');
  await expect(page.locator('[data-testid="move-item"][data-state="done"]')).toHaveCount(3);

  // The oracle: what Kafka holds is what was picked.
  await expect.poll(async () => (await replicasOf(page, topic)).flat().every((id) => to.includes(id)), { timeout: 40_000 }).toBe(true);

  // Every step in the journal, in words.
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  const action = page.locator('[data-testid="journal-entry"][data-action="action.placement.move"]').first();
  await expect(action).toContainText('Réassignation');
  // What it planned is told in the column, once the line is chosen.
  const told = await firstSheet(page, action);
  await expect(told.getByTestId('placement-summary')).toContainText('3 partitions à déplacer');
  // The map of now is not the one of that day: the brokers touched, as a list.
  await expect(told.getByTestId('placement-apart')).toBeVisible();
  await expect(told.getByTestId('placement-map')).toHaveCount(0);
  await expect(told.getByTestId('plan-job')).toBeVisible();
  const started = page.locator('[data-testid="journal-entry"][data-action="move.started"]').first();
  await expect(started).toContainText('Réassignation lancée');
  await expect(await firstSheet(page, started)).toContainText('3 partitions · Throttle : 50 Mio/s');
  const ended = page.locator('[data-testid="journal-entry"][data-action="move.done"]').first();
  await expect(ended).toContainText('Réassignation terminée');
  await expect(await firstSheet(page, ended)).toContainText('3 déplacées');
  await (await firstSheet(page, action)).getByTestId('plan-job').click();
  await expect(job(page)).toHaveAttribute('data-state', 'done');
});

test('a job pauses and goes on, its throttle changes, and the problem panel says that it waits', async ({ page }) => {
  await lasting(page);
  const { id } = (await running(page)) as Job;

  // A job that runs is cancelled, not undone.
  await expect(page.getByTestId('move-undo')).toHaveCount(0);
  await page.getByTestId('move-pause').click();
  await expect(job(page)).toHaveAttribute('data-state', 'paused');
  await expect(page.getByTestId('move-state')).toHaveText('En pause');
  await expect(page.getByTestId('move-reason')).toContainText('demandée par un opérateur');
  await expect(page.getByTestId('move-reason')).toContainText('le throttle reste posé');
  await expect(page.getByTestId('move-pause')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/placement/pause-1440.png' });

  // A second job waits for this one.
  await page.goto(`${base}/t/payments?tab=placement`);
  await topicAct(page, 'topic-leaders-action');
  await expect(page.getByTestId('action-blocker-move_job_running')).toContainText('déjà en cours');
  await expect(confirm(page)).toBeDisabled();

  // In the problems, with the way to it.
  await page.goto(base);
  await firstProblems(page, 'move_paused');
  await expect(page.getByTestId('issue-move_paused')).toContainText('Réassignation en pause : demandée par un opérateur');
  await page.getByTestId('issue-move_paused').click();
  // The way to it is in what to do about the problem.
  await page.locator('[data-testid="issue-ask"][data-issue^="move_paused"]').click();
  await page.locator('[data-testid="remedy-link"][data-link="moves"]').first().click();
  await expect(page).toHaveURL(/\/moves/);

  await page.getByTestId('move-resume').click();
  await expect(job(page)).toHaveAttribute('data-state', 'running');
  await expect(page.getByTestId('move-reason')).toHaveCount(0);

  await page.getByTestId('move-rate').fill('2');
  await page.getByTestId('move-rate-apply').click();
  await expect.poll(async () => (await running(page))?.rate).toBe(2 * 1024 * 1024);
  await expect(page.getByTestId('move-rate')).toHaveValue('2');

  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  for (const [action, words] of [
    ['move.pause', 'Pause demandée'],
    ['move.resume', 'Reprise demandée'],
    ['move.rate', 'Throttle changé'],
  ]) {
    const entry = page.locator(`[data-testid="journal-entry"][data-action="${action}"]`).first();
    await expect(entry).toContainText(words);
    // The object of the line is the number of the job.
    await expect(entry).toHaveAttribute('data-target', String(id));
  }
});

test('a job is cancelled after a question: what moved comes back, the throttle goes', async ({ page }) => {
  const topic = 'orders';
  const before = await replicasOf(page, topic);
  await lasting(page, topic);

  await page.getByTestId('move-cancel').click();
  await expect(page.getByTestId('move-cancel-ask')).toContainText('Ce qui bouge revient à sa place');
  await page.getByTestId('move-cancel-no').click();
  await expect(page.getByTestId('move-cancel-ask')).toHaveCount(0);
  await expect(job(page)).toHaveAttribute('data-state', 'running');

  await page.getByTestId('move-cancel').click();
  await page.getByTestId('move-cancel-yes').click();
  await expect(job(page)).toHaveAttribute('data-state', 'cancelled', { timeout: 20_000 });
  await expect(page.getByTestId('move-state')).toHaveText('Annulée');
  await expect(page.getByTestId('move-reason')).toContainText('le throttle est retiré');
  await expect(page.getByTestId('move-cancel')).toHaveCount(0);
  await tableView(page, 'moves');
  await expect(page.locator('[data-testid="move-item"][data-state="cancelled"]')).toHaveCount(6);

  // The filter of the partitions stays in the address.
  await page.getByTestId('move-filter-cancelled').click();
  await expect(page).toHaveURL(/state=cancelled/);
  await expect(page.getByTestId('move-item')).toHaveCount(6);
  await expect(page.getByTestId('move-filter-done')).toBeDisabled();

  // The job is over: a reading begun now holds its end, where the page of the topic serves
  // the last one, up to 30 s old, taken while the copies were on their way.
  await reread(page);
  expect(await replicasOf(page, topic)).toEqual(before);
  const config = await (await page.request.get(`${url}/topics/${topic}/config`)).json();
  expect(config.items.filter((c: { key: string }) => c.key.includes('throttled'))).toEqual([]);

  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  await expect(page.locator('[data-testid="journal-entry"][data-action="move.cancel"]').first()).toContainText('Annulation demandée');
  await expect(await firstSheet(page, page.locator('[data-testid="journal-entry"][data-action="move.cancelled"]').first())).toContainText('6 annulées');
});

test('the leaders balance in a mode of their own: orders only, the plan of the API, then a job that copies nothing', async ({ page }) => {
  test.setTimeout(120_000);
  await page.goto(base);
  await page.getByTestId('cluster-leaders-action').click();
  // Three modes in blocks, the election first (the third takes the leaders away from brokers: demote-v33.spec.ts); no list to unfold.
  await expect(page.getByTestId('leaders-mode-away')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('leaders-mode-elect')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('leaders-mode-balance')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('leaders-mode-balance')).toContainText('Équilibrer les leaders (réordonner puis élire)');
  await expect(panel(page).locator('select')).toHaveCount(0);
  await expect(page.getByTestId('action-preview-button')).toHaveCount(0);
  await expect(page.getByTestId('action-preview')).toBeVisible();

  // The balance: its own title and help, and its preview at once.
  await page.getByTestId('leaders-mode-balance').click();
  await expect(panel(page)).toContainText('Équilibrer les leaders de tout le cluster');
  await expect(page.getByTestId('action-help')).toContainText('ni les ensembles de réplicas, ni les données, ni les racks ne changent');
  await expect(page.getByTestId('action-help')).toContainText('acks=1');
  await expect(summary(page)).toContainText('réordonnée');
  await expect(page.getByTestId('plan-no-copy')).toContainText('aucune donnée copiée');
  await expect(page.getByTestId('plan-spread')).toContainText('écart de leaders');
  await expect(page.getByTestId('plan-unchanged')).toContainText('Ne changent pas : les ensembles de réplicas, les données, les racks');
  await expect(page.getByTestId('action-hint')).toContainText('Réassignations');
  await page.screenshot({ path: 'test-results/placement/leaders-balance-1500.png' });

  // What the API plans is what the preview shows, broker by broker and move by move.
  const plan = await (await actionCall(page, 'plan', { kind: 'placement.leaders', balance: true })).json();
  expect(plan.blockers).toEqual([]);
  expect(plan.after.partitions).toBeGreaterThan(0);
  expect(plan.after.bytes).toBe(0);
  // Within 10 %, or a warning that the replicas do not allow it: what the
  // specs before leave on the cluster decides, a broker emptied leading nothing.
  const { before, after } = plan.after.leader_spread;
  expect(after).toBeLessThanOrEqual(before);
  const uneven = plan.warnings.some((n: { code: string }) => n.code === 'leaders_uneven');
  if (after > 10) expect(uneven).toBe(true);
  if (after < 10) expect(uneven).toBe(false);
  await expect(page.getByTestId('action-warning-leaders_uneven')).toHaveCount(uneven ? 1 : 0);
  await expect(page.getByTestId('plan-spread')).toHaveAttribute('data-before', String(plan.after.leader_spread.before));
  await expect(page.getByTestId('plan-spread')).toHaveAttribute('data-after', String(plan.after.leader_spread.after));
  for (const b of plan.after.brokers) {
    const tile = page.getByTestId(`preview-broker-${b.id}`);
    await expect(tile).toHaveAttribute('data-leaders', String(b.leaders));
    await expect(tile).toHaveAttribute('data-leaders-after', String(b.leaders_after));
    await expect(tile).toHaveAttribute('data-in', '0');
    await expect(tile).toHaveAttribute('data-out', '0');
  }
  await page.getByTestId('placement-moves').locator('summary').click();
  const shown = page.getByTestId('placement-move');
  await expect(shown).toHaveCount(plan.after.moves.length);
  for (const [i, m] of plan.after.moves.entries()) {
    expect([...m.to].sort()).toEqual([...m.from].sort());
    await expect(shown.nth(i)).toHaveAttribute('data-to', m.to.join(','));
  }

  // The job: orders only, then the election; the sets stay, each led by its first replica.
  await confirm(page).click();
  await expect(page).toHaveURL(/\/moves\?job=\d+/);
  await expect(done(page)).toContainText('Travail lancé : Équilibrage des leaders de atelier');
  await expect(job(page)).toContainText('Équilibrage des leaders de atelier');
  await expect(job(page)).toHaveAttribute('data-state', 'done', { timeout: 60_000 });
  // It copies nothing: no throttle to show.
  await expect(page.getByTestId('move-throttle')).toHaveCount(0);
  expect((await jobs(page))[0].rate).toBe(0);
  for (const m of plan.after.moves.slice(0, 10)) {
    await expect
      .poll(
        async () => {
          const p = (await topicOf(page, m.topic)).partitions.find((x: { id: number }) => x.id === m.partition);
          return [p.replicas.join(','), p.leader];
        },
        { timeout: 60_000 },
      )
      .toEqual([m.to.join(','), m.to[0]]);
  }
  // Nothing left to balance, and the journal names it.
  await expect.poll(async () => (await (await actionCall(page, 'plan', { kind: 'placement.leaders', balance: true })).json()).blockers.map((n: { code: string }) => n.code)).toContain('no_change');
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  const entry = page.locator('[data-testid="journal-entry"][data-action="action.placement.leaders"]').first();
  await expect(entry).toContainText('Équilibrage des leaders');
  await expect((await firstSheet(page, entry)).getByTestId('placement-summary')).toContainText('réordonnée');
});

test('a broker is drained by typing its number, and the end says it can be stopped', async ({ page }) => {
  // The broker is read, not assumed: a drain empties it for good, and what the tests and the passes before did leaves the
  // replicas where they are. The least loaded of those that hold more than one lot keeps the test short and its lots plural;
  // none is a failure to say, not a state to accommodate. Never the broker 1: the test after moves its replicas.
  const loaded = (await racksOf(page))
    .flatMap((r) => r.machines.flatMap((m) => m.brokers))
    .filter((b) => !b.lost && b.id !== 1 && b.replicas > 5)
    .sort((x, y) => x.replicas - y.replicas || x.id - y.id);
  expect(loaded.length, 'a broker holds more than five replicas').toBeGreaterThan(0);
  const { id, replicas: held } = loaded[0];
  // Five replicas at a time out of a broker, each lot in 30 s at least (45 s allowed): the time follows what the broker holds.
  const lots = Math.ceil(held / 5);
  test.setTimeout(120_000 + lots * 45_000);
  await page.goto(`${base}/b/${id}`);
  await brokerAct(page, 'broker-drain-action');
  await expect(panel(page)).toContainText(`Vider le broker ${id}`);
  await expect(page.getByTestId('placement-help')).toContainText('l’arrêter reste à vous');
  await seeButton(page).click();

  const tile = page.getByTestId(`preview-broker-${id}`);
  await expect(tile).toHaveAttribute('data-after', '0');
  await expect(tile).toHaveAttribute('data-moved', 'true');
  await expect(tile).toHaveAttribute('data-replicas', String(held));
  await expect(page.getByTestId(`preview-out-${id}`)).toContainText(`−${held} partent`);
  await expect(summary(page)).toContainText(`${held} partitions à déplacer`);
  await expect(page.getByTestId('action-preview')).toContainText('Aperçu');

  // The number typed again, as for a topic that goes.
  await expect(page.getByTestId('action-retype')).toContainText('Atelier');
  await expect(confirm(page)).toBeDisabled();
  // Another broker's number: the one that is not the broker drained.
  await page.getByTestId('action-typed').fill(String(id === 11 ? 10 : 11));
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill(String(id));
  await confirm(page).click();

  await expect(page).toHaveURL(/\/moves\?job=\d+/);
  await expect(job(page)).toContainText(`Décommission du broker ${id}`);
  await expect(page.getByTestId('move-drained')).toHaveCount(0);
  await expect(page.getByTestId('move-drained')).toContainText(`Le broker ${id} ne porte plus rien : vous pouvez l’arrêter`, { timeout: 60_000 + lots * 45_000 });

  await expect(job(page)).toHaveAttribute('data-state', 'done');
  const broker = await (await page.request.get(`${url}/brokers/${id}`)).json();
  expect(broker.replicas).toBe(0);
  await page.getByTestId('move-drained').getByRole('link').click();
  await expect(page).toHaveURL(new RegExp(`/b/${id}$`));
});

test('the replicas of a broker go to the boxes picked, itself switched off', async ({ page }) => {
  await page.goto(`${base}/b/1`);
  await brokerAct(page, 'broker-move-action');
  await expect(page.getByTestId('placement-from-broker')).toContainText('Toutes les copies du broker 1');
  // Alone it leaves: its box heads the sources, taken and switched off, and nothing else is.
  await expect(page.getByTestId('source-picker')).toBeVisible();
  await expect(page.getByTestId('from-broker-1')).toBeDisabled();
  await expect(page.getByTestId('from-broker-1')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('source-picked')).toHaveText('1 choisi');
  await expect(page.getByTestId('pick-broker-1')).toBeDisabled();
  await expect(page.getByTestId('broker-picked')).toHaveText('11 choisis');
  await page.getByTestId('pick-none').click();
  await expect(seeButton(page)).toBeDisabled();
  await page.getByTestId('pick-broker-2').click();
  await page.getByTestId('pick-broker-3').click();
  await seeButton(page).click();
  await expect(page.getByTestId('preview-broker-1')).toHaveAttribute('data-moved', 'true');
  await expect(panel(page)).toContainText('Déplacer les réplicas du broker 1');
  await page.getByTestId('action-cancel').click();
  await expect(panel(page)).toHaveCount(0);
});

test('a rack or a host is taken whole in one click, and its block says when only a part is taken', async ({ page }) => {
  const racks = await racksOf(page);
  const rack = (name: string) => racks.find((r) => r.name === name) as MapRack;
  const hostB = rack('dc-b').machines[0].name;
  // The broker 1 leaves: it cannot receive, so its rack counts one box less.
  const freeA = aliveIn(rack('dc-a')).filter((id) => id !== 1);
  const freeB = aliveIn(rack('dc-b'));
  const block = (kind: 'rack' | 'machine', name: string) => page.getByTestId(`pick-${kind}-${name}`);
  const box = (id: number) => page.getByTestId(`pick-broker-${id}`);

  await page.goto(`${base}/b/1`);
  await brokerAct(page, 'broker-move-action');
  // Every broker may receive: the blocks are full, whole racks of the map.
  await expect(block('rack', 'dc-b')).toHaveAttribute('aria-pressed', 'true');
  await expect(block('rack', 'dc-b')).toContainText(`${freeB.length}/${freeB.length}`);
  await expect(block('rack', 'dc-a')).toHaveAttribute('aria-pressed', 'true');
  await expect(block('rack', 'dc-a')).toContainText(`${freeA.length}/${freeA.length}`);

  // None, then a rack whole: its host and its boxes follow, the other racks stay as they were.
  await page.getByTestId('pick-none').click();
  await expect(block('rack', 'dc-b')).toHaveAttribute('aria-pressed', 'false');
  await expect(block('rack', 'dc-b')).toContainText(`0/${freeB.length}`);
  await block('rack', 'dc-b').click();
  await expect(block('rack', 'dc-b')).toHaveAttribute('aria-pressed', 'true');
  await expect(block('machine', hostB)).toHaveAttribute('aria-pressed', 'true');
  for (const id of freeB) await expect(box(id)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('broker-picked')).toHaveText(picked(freeB.length));
  await expect(block('rack', 'dc-c')).toHaveAttribute('aria-pressed', 'false');

  // One box left: only a part, said by the block of the rack and by that of its host.
  await box(freeB[0]).click();
  await expect(block('rack', 'dc-b')).toHaveAttribute('aria-pressed', 'mixed');
  await expect(block('machine', hostB)).toHaveAttribute('aria-pressed', 'mixed');
  await expect(block('rack', 'dc-b')).toContainText(`${freeB.length - 1}/${freeB.length}`);
  // A block in part takes all, a block taken whole leaves all.
  await block('machine', hostB).click();
  await expect(block('rack', 'dc-b')).toHaveAttribute('aria-pressed', 'true');
  await expect(box(freeB[0])).toHaveAttribute('aria-pressed', 'true');
  await block('machine', hostB).click();
  await expect(block('rack', 'dc-b')).toHaveAttribute('aria-pressed', 'false');
  for (const id of freeB) await expect(box(id)).toHaveAttribute('aria-pressed', 'false');

  // The rack of the broker that leaves: its other boxes only, that one staying off.
  await block('rack', 'dc-a').click();
  await expect(block('rack', 'dc-a')).toHaveAttribute('aria-pressed', 'true');
  for (const id of freeA) await expect(box(id)).toHaveAttribute('aria-pressed', 'true');
  await expect(box(1)).toBeDisabled();
  await expect(box(1)).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('broker-picked')).toHaveText(picked(freeA.length));

  // The request names those brokers, and no other.
  const asked = page.waitForRequest(isPlan);
  await seeButton(page).click();
  const sent = (await asked).postDataJSON();
  expect(sent).toMatchObject({ kind: 'placement.move', from: [1], brokers: asc(freeA) });
  expect(sent.topic).toBeUndefined();
});

test('several brokers leave at once: that of the page, and a rack or a host added beside it', async ({ page }) => {
  const racks = await racksOf(page);
  const rackC = racks.find((r) => r.name === 'dc-c') as MapRack;
  const hostC = rackC.machines[0].name;
  // Only a broker that holds copies has some to send.
  const holders = asc(rackC.machines.flatMap((m) => m.brokers).filter((b) => b.replicas > 0).map((b) => b.id));
  expect(holders.length).toBeGreaterThan(1);
  const leaving = asc([1, ...holders]);
  const receivers = asc(racks.flatMap(aliveIn).filter((id) => !leaving.includes(id)));
  const block = (kind: 'rack' | 'machine', name: string) => page.getByTestId(`from-${kind}-${name}`);
  const title = (n: number) => `Déplacer les réplicas de ${n} brokers`;

  await page.goto(`${base}/b/1`);
  await brokerAct(page, 'broker-move-action');
  await expect(panel(page)).toContainText('Déplacer les réplicas du broker 1');
  await expect(page.getByTestId('placement-help')).toContainText('celles des brokers que vous ajoutez');
  await expect(page.getByTestId('placement-from-broker')).toContainText('Toutes les copies du broker 1');
  await expect(block('machine', hostC)).toHaveAttribute('aria-pressed', 'false');
  await expect(block('machine', hostC)).toContainText(`0/${holders.length}`);

  // A host whole beside the broker: its rack, here the same boxes, reads the same.
  await block('machine', hostC).click();
  await expect(block('machine', hostC)).toHaveAttribute('aria-pressed', 'true');
  await expect(block('rack', 'dc-c')).toHaveAttribute('aria-pressed', 'true');
  for (const id of holders) await expect(page.getByTestId(`from-broker-${id}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('source-picked')).toHaveText(picked(leaving.length));
  await expect(panel(page)).toContainText(title(leaving.length));
  // They cannot receive any more, and the others still can.
  for (const id of leaving) await expect(page.getByTestId(`pick-broker-${id}`)).toBeDisabled();
  await expect(page.getByTestId('broker-picked')).toHaveText(picked(receivers.length));

  // One of them back: the blocks say that a part only leaves.
  await page.getByTestId(`from-broker-${holders[0]}`).click();
  await expect(block('machine', hostC)).toHaveAttribute('aria-pressed', 'mixed');
  await expect(block('rack', 'dc-c')).toHaveAttribute('aria-pressed', 'mixed');
  await expect(block('rack', 'dc-c')).toContainText(`${holders.length - 1}/${holders.length}`);
  await expect(page.getByTestId('source-picked')).toHaveText(picked(leaving.length - 1));
  await block('rack', 'dc-c').click();
  await expect(block('rack', 'dc-c')).toHaveAttribute('aria-pressed', 'true');

  // The host left again: the broker of the page alone, as before.
  await block('machine', hostC).click();
  await expect(block('machine', hostC)).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('source-picked')).toHaveText('1 choisi');
  await expect(panel(page)).toContainText('Déplacer les réplicas du broker 1');
  await expect(page.getByTestId('from-broker-1')).toHaveAttribute('aria-pressed', 'true');

  // The request carries every source, and the brokers left to receive.
  await block('machine', hostC).click();
  const asked = page.waitForRequest(isPlan);
  await seeButton(page).click();
  const sent = (await asked).postDataJSON();
  expect(sent).toMatchObject({ kind: 'placement.move', from: leaving, brokers: receivers });
  expect(sent.topic).toBeUndefined();
});

test('a rack leaves for the brokers of its own rack that held nothing, the preview naming no other', async ({ page }) => {
  const topic = unique('topic');
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  const rackA = (await racksOf(page)).find((r) => r.name === 'dc-a') as MapRack;
  const members = aliveIn(rackA);
  const held = asc([...new Set((await replicasOf(page, topic)).flat())].filter((id) => members.includes(id)));
  const free = members.filter((id) => !held.includes(id));
  expect(held.length).toBeGreaterThan(0);
  expect(free.length).toBeGreaterThan(0);

  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  // A rack whole as the sources: those of its brokers that hold the topic, the others staying off.
  await page.getByTestId('from-rack-dc-a').click();
  await expect(page.getByTestId('from-rack-dc-a')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('from-rack-dc-a')).toContainText(`${held.length}/${held.length}`);
  await expect(page.getByTestId('from-rack-dc-b')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('source-picked')).toHaveText(picked(held.length));
  for (const id of free) await expect(page.getByTestId(`from-broker-${id}`)).toBeDisabled();

  // The same rack whole as the destinations: the sources are off there, the others taken.
  await page.getByTestId('pick-none').click();
  await page.getByTestId('pick-rack-dc-a').click();
  await expect(page.getByTestId('pick-rack-dc-a')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('pick-rack-dc-a')).toContainText(`${free.length}/${free.length}`);
  for (const id of held) await expect(page.getByTestId(`pick-broker-${id}`)).toBeDisabled();
  for (const id of free) await expect(page.getByTestId(`pick-broker-${id}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('pick-rack-dc-b')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('broker-picked')).toHaveText(picked(free.length));

  const asked = page.waitForRequest(isPlan);
  await seeButton(page).click();
  expect((await asked).postDataJSON()).toMatchObject({ kind: 'placement.move', topic, from: held, brokers: free });
  // One copy of each partition leaves that rack, for a broker of the rack and no other.
  await expect(summary(page)).toContainText('3 partitions à déplacer');
  for (const id of held) await expect(page.getByTestId(`preview-broker-${id}`)).toHaveAttribute('data-moved', 'true');
  const arriving = await preview(page)
    .locator('[data-testid^="preview-broker-"][data-in]:not([data-in="0"])')
    .evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-testid')?.replace('preview-broker-', ''))));
  expect(arriving.length).toBeGreaterThan(0);
  for (const id of arriving) expect(free).toContain(id);
});

test('one partition is reassigned alone, and the factor of a topic changes with its preview', async ({ page }) => {
  const topic = unique('topic');
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  await page.goto(`${base}/t/${topic}?tab=placement`);

  await topicAct(page, 'topic-reassign-action');
  await onlyPartition(page, 1);
  await moveTo(page, await targets(page, topic));
  await seeButton(page).click();
  await expect(summary(page)).toContainText('partition à déplacer');
  await page.getByTestId('action-cancel').click();

  // The factor is a block: today's taken, under min.insync.replicas switched off.
  await topicAct(page, 'topic-replication-action');
  await expect(page.getByTestId('action-replication-3')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('action-replication-1')).toBeDisabled();
  await expect(page.getByTestId('action-replication-note')).toContainText('min.insync.replicas');

  await page.getByTestId('action-replication-2').click();
  await seeButton(page).click();
  await expect(page.getByTestId('action-warning-no_margin')).toContainText('une seule panne');

  await page.getByTestId('action-replication-4').click();
  await throttle(page, slow);
  await seeButton(page).click();
  await expect(summary(page)).toContainText('3 partitions à déplacer');
  // The preview draws its summary from the plan, then its tiles once it has read the map: wait for them.
  const arriving = preview(page).locator('[data-testid^="preview-broker-"][data-in]:not([data-in="0"])');
  await expect(arriving.first()).toBeVisible();
  expect(await arriving.count()).toBeGreaterThan(0);
  await confirm(page).click();
  await expect(job(page)).toContainText(`Facteur de réplication de ${topic}`);
  await expect(page.getByTestId('move-state')).toHaveText('En cours');
});

test('one copy leaves: anywhere it may, then to the one broker allowed, the others staying', async ({ page }) => {
  const topic = unique('topic');
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  const [first] = await replicasOf(page, topic);
  const leaving = first[1];
  const map = await (await page.request.get(`${url}/map`)).json();
  type Rack = { machines: { brokers: { id: number }[] }[] };
  const rack = (map.racks as Rack[]).find((d) => d.machines.some((m) => m.brokers.some((b) => b.id === leaving))) as Rack;
  const arriving = rack.machines.flatMap((m) => m.brokers).find((b) => !first.includes(b.id))?.id as number;

  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-reassign-action');
  await onlyPartition(page, 0);
  await expect(page.getByTestId('action-form')).toContainText('1. Ce qui part');
  await expect(page.getByTestId('action-form')).toContainText('2. Depuis où');
  await expect(page.getByTestId('action-form')).toContainText('3. Vers où');
  // Only the brokers of the partition have a copy to send.
  await expect(page.getByTestId(`from-broker-${arriving}`)).toBeDisabled();
  await page.getByTestId(`from-broker-${leaving}`).click();
  await expect(page.getByTestId('source-picked')).toHaveText('1 choisi');
  await expect(page.getByTestId(`pick-broker-${leaving}`)).toBeDisabled();
  await expect(page.getByTestId('broker-picked')).toHaveText('11 choisis');
  await seeButton(page).click();

  // Anywhere: Koncierge picks a broker of its rack, the rule asking for it.
  await expect(summary(page)).toContainText('1 partition à déplacer');
  await expect(page.getByTestId(`preview-broker-${leaving}`)).toHaveAttribute('data-out', '1');
  await expect(preview(page).locator('[data-testid^="preview-broker-"][data-in="1"]')).toHaveCount(1);

  // Then to the one broker allowed: the copy takes the place of the one it replaces.
  await page.getByTestId('pick-none').click();
  await page.getByTestId(`pick-broker-${arriving}`).click();
  await seeButton(page).click();
  await expect(page.getByTestId(`preview-broker-${arriving}`)).toHaveAttribute('data-in', '1');
  const to = first.map((id) => (id === leaving ? arriving : id));
  const plan = await (await actionCall(page, 'plan', { kind: 'placement.move', topic, partition: 0, from: [leaving], brokers: [arriving], rate: 50 * 1024 * 1024 })).json();
  expect(plan.blockers).toEqual([]);
  expect(plan.after.moves.map((m: { to: number[] }) => m.to)).toEqual([to]);
});

test('a job over is undone after its preview: what it moved goes back, in a job of its own', async ({ page }) => {
  test.setTimeout(180_000);
  const topic = unique('topic');
  await act(page, { kind: 'topic.create', topic, partitions: 2, replication: 3 });
  const before = await replicasOf(page, topic);
  const [leaving] = before[0];
  // The other partition may hold that broker too: where a topic is created depends on the load the tests before left.
  const held = before.filter((r) => r.includes(leaving)).length;
  await act(page, { kind: 'placement.move', topic, from: [leaving], brokers: (await targets(page, topic)).filter(Boolean) });
  const moved = (await running(page)) as Job;
  await expect.poll(async () => (await jobs(page)).find((j) => j.id === moved.id)?.state, { timeout: 90_000 }).toBe('done');
  expect(await replicasOf(page, topic)).not.toEqual(before);
  // The form tells what moved since from the last reading of the cluster: the job is in it.
  await reread(page);

  await page.goto(`${base}/moves?job=${moved.id}`);
  await page.getByTestId('move-undo').click();
  await expect(panel(page)).toContainText(`Défaire la réassignation n° ${moved.id}`);
  await expect(page.getByTestId('placement-help')).toContainText('Les données sont recopiées');
  // The form lists the partitions of the job, all checked: the preview of the whole undo comes by itself.
  await expect(summary(page)).toContainText('à déplacer');
  await confirm(page).click();

  await expect(page).toHaveURL(new RegExp(`/moves\\?job=(?!${moved.id}\\b)\\d+`));
  await expect(job(page)).toContainText(`Retour de la réassignation n° ${moved.id}`);
  await expect(job(page)).toHaveAttribute('data-state', 'done', { timeout: 90_000 });
  await expect.poll(() => replicasOf(page, topic), { timeout: 30_000 }).toEqual(before);

  // Taken back already: its partitions are marked as moved since and left unchecked; checked, nothing is left to do, and why.
  await reread(page);
  await page.goto(`${base}/moves?job=${moved.id}`);
  await page.getByTestId('move-undo').click();
  await expect(page.getByTestId('undo-count')).toContainText(`0 choisie sur ${held}`);
  await expect(page.getByTestId('action-preview')).toHaveCount(0);
  await page.getByTestId(`undo-${topic}-all`).click();
  await expect(page.getByTestId('action-blocker-no_change')).toBeVisible();
});

test('a rebalance names the cluster, and starts from its overview', async ({ page }) => {
  await page.goto(base);
  await page.getByTestId('cluster-rebalance-action').click();
  await expect(panel(page)).toContainText('Rééquilibrer le cluster');
  await throttle(page, slow);
  await seeButton(page).click();
  await expect(preview(page)).toBeVisible();
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill('atelier');
  await confirm(page).click();
  await expect(job(page)).toContainText('Rééquilibrage du cluster');
  await page.getByTestId('move-cancel').click();
  await page.getByTestId('move-cancel-yes').click();
  await expect(job(page)).toHaveAttribute('data-state', 'cancelled', { timeout: 20_000 });
});

test('a rebalance takes its criteria in order, each with its tolerance, and its preview gives each spread before and after', async ({ page }) => {
  let sent: Record<string, unknown> = {};
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) sent = r.postDataJSON();
  });
  await page.goto(base);
  await page.getByTestId('cluster-rebalance-action').click();
  const row = (name: string) => page.getByTestId(`criteria-${name}`);
  // The default of the server: disk, replicas, leaders; the rates off, in between.
  for (const [name, rank] of [['disk', '1'], ['replicas', '2'], ['produced', '0'], ['read', '0'], ['leaders', '3']]) await expect(row(name)).toHaveAttribute('data-rank', rank);
  await expect(page.getByTestId('criteria-disk-tolerance')).toHaveAttribute('aria-valuenow', '10');
  await expect(page.getByTestId('criteria-produced-tolerance')).toHaveCount(0);
  await expect(page.getByTestId('criteria-rates')).toHaveCount(0);
  await seeButton(page).click();
  await expect(page.getByTestId('plan-criteria').locator('li')).toHaveCount(3);
  expect(sent.criteria).toBeUndefined();
  await expect(page.getByTestId('plan-criterion-disk')).toHaveAttribute('data-tolerance', '10');

  // The produced rate on, brought first, at 20 %: the preview goes, the request changes.
  await page.getByTestId('criteria-produced-toggle').click();
  await expect(page.getByTestId('action-preview')).toHaveCount(0);
  await expect(row('produced')).toHaveAttribute('data-rank', '3');
  await page.getByTestId('criteria-produced-up').click();
  await page.getByTestId('criteria-produced-up').click();
  await expect(page.getByTestId('criteria-produced-up')).toBeDisabled();
  for (const [name, rank] of [['produced', '1'], ['disk', '2'], ['replicas', '3'], ['leaders', '4']]) await expect(row(name)).toHaveAttribute('data-rank', rank);
  await page.getByTestId('criteria-produced-tolerance-mark-20').click();
  await expect(page.getByTestId('criteria-produced-tolerance-words')).toHaveText('écart toléré 20 %');
  await expect(page.getByTestId('criteria-rates')).toContainText('95e centile');
  await expect(page.getByTestId('criteria-rates')).toContainText('compactés');
  // Replicas down twice: past the read rate, off, then below the leaders.
  await page.getByTestId('criteria-replicas-down').click();
  await page.getByTestId('criteria-replicas-down').click();
  for (const [name, rank] of [['produced', '1'], ['disk', '2'], ['leaders', '3'], ['replicas', '4']]) await expect(row(name)).toHaveAttribute('data-rank', rank);
  await panel(page).screenshot({ path: 'test-results/multicritere/criteres.png' });

  const answered = page.waitForResponse((r) => r.url().endsWith('/actions/plan'));
  await seeButton(page).click();
  const plan = await (await answered).json();
  expect(sent.criteria).toEqual([
    { name: 'produced', tolerance: 0.2 },
    { name: 'disk', tolerance: 0.1 },
    { name: 'leaders', tolerance: 0.1 },
    { name: 'replicas', tolerance: 0.1 },
  ]);
  // The preview is the plan of the API, criterion by criterion, in its order.
  const items = page.getByTestId('plan-criteria').locator('li');
  await expect(items).toHaveCount(4);
  const shown = await items.evaluateAll((els) => els.map((e) => [e.getAttribute('data-testid'), Number(e.getAttribute('data-tolerance')), Number(e.getAttribute('data-before')), Number(e.getAttribute('data-after'))]));
  expect(shown).toEqual(plan.after.criteria.map((c: { name: string; tolerance: number; before: number; after: number }) => [`plan-criterion-${c.name}`, c.tolerance, c.before, c.after]));
  expect(shown.map((s) => s[1])).toEqual([20, 10, 10, 10]);
  await expect(page.getByTestId('plan-criterion-produced')).toContainText('Débit produit');
  if (plan.after.moves.length) {
    await page.getByTestId('placement-moves').locator('summary').click();
    // The list is drawn once the details have told that they are open: evaluateAll does not wait for it.
    await expect(page.getByTestId('placement-move')).toHaveCount(plan.after.moves.length);
    const moves = await page.getByTestId('placement-move').evaluateAll((els) => els.map((e) => e.getAttribute('data-to')));
    expect(moves).toEqual(plan.after.moves.map((m: { to: number[] }) => m.to.join(',')));
  }
  // The same request to the API: the same criteria, the same rates before, give
  // or take what the traffic changed of the sizes in between.
  const again = await (await actionCall(page, 'plan', sent)).json();
  expect(again.after.criteria.map((c: { name: string; tolerance: number }) => [c.name, c.tolerance])).toEqual(plan.after.criteria.map((c: { name: string; tolerance: number }) => [c.name, c.tolerance]));
  expect(Math.abs(again.after.criteria[0].before - plan.after.criteria[0].before)).toBeLessThanOrEqual(1);
  await preview(page).screenshot({ path: 'test-results/multicritere/apercu.png' });

  // Back to the default: nothing sent, as before the criteria.
  await page.getByTestId('criteria-produced-toggle').click();
  await page.getByTestId('criteria-replicas-up').click();
  await seeButton(page).click();
  await expect(page.getByTestId('plan-criteria').locator('li')).toHaveCount(3);
  expect(sent.criteria).toBeUndefined();
});

test('the spreads of a rebalance read in words, one past its tolerance tinted, and a rate known wrong is said', async ({ page }) => {
  const brokers = [1, 2].map((id) => ({ id, replicas: 10, replicas_after: 10, leaders: 2, leaders_after: 2, bytes: 0, bytes_after: 0, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 }));
  const after = {
    partitions: 3,
    bytes: 3 * 1024 ** 2,
    rate: 50 * 1024 ** 2,
    brokers,
    moves: [],
    criteria: [
      { name: 'produced', tolerance: 10, before: 137.3, after: 40.7 },
      { name: 'disk', tolerance: 20, before: 20.8, after: 20 },
      { name: 'read', tolerance: 50, before: 80, after: 12 },
    ],
  };
  const plan = { kind: 'placement.rebalance', target: 'atelier', destructive: true, confirm: 'atelier', reversible: false, blockers: [], warnings: [{ code: 'throughput_compacted', detail: '2' }], after, fingerprint: 'x' };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await page.goto(base);
  await page.getByTestId('cluster-rebalance-action').click();
  await seeButton(page).click();
  await expect(page.getByTestId('plan-criterion-produced')).toContainText('Débit produit');
  await expect(page.getByTestId('plan-criterion-produced')).toContainText('137 % → 41 %');
  await expect(page.getByTestId('plan-criterion-produced')).toContainText('tolérance 10 %');
  await expect(page.getByTestId('plan-criterion-produced')).toHaveClass(/over/);
  await expect(page.getByTestId('plan-criterion-disk')).not.toHaveClass(/over/);
  await expect(page.getByTestId('plan-criterion-read')).toContainText('Débit lu');
  await expect(page.getByTestId('action-warning-throughput_compacted')).toContainText('2 topic(s) compacté(s)');
  await expect(summary(page)).toContainText('3 partitions à déplacer');
});

test('the action on the leaders is named for both its modes', async ({ page }) => {
  await page.goto(base);
  await expect(page.getByTestId('cluster-leaders-action')).toHaveText('Élire les leaders');
  await page.goto(`${base}/t/orders?tab=placement`);
  await expect(page.getByTestId('topic-leaders-action')).toHaveText('Leaders');
  await topicAct(page, 'topic-leaders-action');
  await expect(page.getByTestId('leaders-mode-elect')).toBeVisible();
  await expect(page.getByTestId('leaders-mode-balance')).toBeVisible();
});

test('the election of the leaders shows who leads what, and needs no job', async ({ page }) => {
  // A job cancelled half-way (the rebalance of the test before) leaves replicas reordered under the
  // old leader: the cluster is not healthy until they are elected. Do it, whatever the tests before left.
  const left = await (await actionCall(page, 'plan', { kind: 'placement.leaders' })).json();
  if (!left.blockers.length) await act(page, { kind: 'placement.leaders' });
  await reread(page);
  const idle = await (await actionCall(page, 'plan', { kind: 'placement.leaders' })).json();
  expect(idle.blockers.map((n: { code: string }) => n.code)).toEqual(['no_change']);

  // Nothing to elect on a healthy cluster: said, not attempted.
  await page.goto(base);
  await page.getByTestId('cluster-leaders-action').click();
  await expect(panel(page)).toContainText('Élire les leaders préférés de tout le cluster');
  await expect(page.getByTestId('action-blocker-no_change')).toContainText('Rien à changer');
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-cancel').click();

  const empty = { replicas: 10, replicas_after: 10, bytes: 0, bytes_after: 0, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 };
  const after = {
    partitions: 2,
    bytes: 0,
    brokers: [
      { ...empty, id: 1, leaders: 5, leaders_after: 3 },
      { ...empty, id: 5, leaders: 1, leaders_after: 3 },
      { ...empty, id: 9, leaders: 2, leaders_after: 2 },
    ],
    moves: [],
  };
  const plan = { kind: 'placement.leaders', target: 'orders', destructive: false, reversible: false, blockers: [], warnings: [{ code: 'preferred_out_of_isr', detail: '4' }], after, fingerprint: 'x' };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await page.route(`**${url}/actions/execute`, (r) => r.fulfill({ json: { result: { elected: 2, failed: 1 } } }));

  await page.goto(`${base}/t/orders?tab=placement`);
  await topicAct(page, 'topic-leaders-action');
  await expect(panel(page)).toContainText('Élire les leaders préférés de orders');
  await expect(summary(page)).toContainText('2 partitions changent de leader');
  await expect(page.getByTestId('action-warning-preferred_out_of_isr')).toContainText('4 partition(s)');
  await expect(page.getByTestId('preview-broker-1')).toContainText('5 → 3 leaders');
  await expect(page.getByTestId('preview-broker-5')).toHaveAttribute('data-moved', 'true');
  await expect(page.getByTestId('preview-broker-9')).toHaveAttribute('data-moved', 'false');
  await confirm(page).click();
  await expect(done(page)).toContainText('2 partitions ont retrouvé leur leader préféré. 1 partition refusée par Kafka.');
  await expect(page).toHaveURL(/\/t\/orders/);
});

test('an election that Kafka refused in part says why, and what it does not know', async ({ page }) => {
  const empty = { replicas: 10, replicas_after: 10, bytes: 0, bytes_after: 0, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 };
  const after = {
    partitions: 6,
    bytes: 0,
    brokers: [
      { ...empty, id: 1, leaders: 5, leaders_after: 3 },
      { ...empty, id: 5, leaders: 1, leaders_after: 3 },
    ],
    moves: [],
  };
  const plan = { kind: 'placement.leaders', target: 'orders', destructive: false, reversible: false, blockers: [], warnings: [], after, fingerprint: 'x' };
  const refused = [{ code: 'PREFERRED_LEADER_NOT_AVAILABLE', text: '', n: 2, objects: ['orders/3', 'orders/4'] }];
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await page.route(`**${url}/actions/execute`, (r) => r.fulfill({ json: { result: { status: 'unknown', elected: 2, failed: 2, refused, unknown: 1, not_sent: 1 } } }));

  await page.goto(`${base}/t/orders?tab=placement`);
  await topicAct(page, 'topic-leaders-action');
  await confirm(page).click();
  const said = done(page);
  await expect(said).toContainText('2 partitions ont retrouvé leur leader préféré.');
  await expect(said).toContainText('2 partitions refusées par Kafka (orders/3, orders/4) : Le leader préféré n’est pas disponible ou pas synchronisé');
  await expect(said).toContainText('1 partition sans réponse de Kafka : elle a peut-être changé de leader.');
  await expect(said).toContainText('1 partition non envoyée.');
  await expect(said).toContainText('Ouvrir le Journal');
});

test('the election of the leaders says what it does, and lists the partitions whose leader changes', async ({ page }) => {
  // The order of the assignment, not that of the ISR, and no balance.
  await page.goto(base);
  await page.getByTestId('cluster-leaders-action').click();
  const help = page.getByTestId('action-help');
  await expect(help).toContainText('premier broker de sa liste de réplicas');
  await expect(help).toContainText('pas celui de l’ISR');
  await expect(help).toContainText('rien n’est équilibré');
  await page.getByTestId('action-cancel').click();

  const brokers = [1, 5, 9].map((id) => ({ id, replicas: 10, replicas_after: 10, leaders: 2, leaders_after: 2, bytes: 0, bytes_after: 0, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 }));
  const elections = [
    { topic: 'orders', partition: 3, from: 1, to: 5 },
    { topic: 'orders', partition: 4, from: -1, to: 9 },
  ];
  const after = { partitions: 2, bytes: 0, brokers, moves: [], elections };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: { kind: 'placement.leaders', target: 'orders', destructive: false, reversible: false, blockers: [], warnings: [], after, fingerprint: 'x' } }));
  await page.goto(`${base}/t/orders?tab=placement`);
  await topicAct(page, 'topic-leaders-action');
  await expect(page.getByTestId('action-help')).toBeVisible();
  const list = page.getByTestId('placement-elections');
  await expect(list).toContainText('Voir les 2 partitions qui changent de leader');
  await list.locator('summary').click();
  const lines = page.getByTestId('placement-election');
  await expect(lines).toHaveCount(2);
  await expect(lines.first()).toContainText('orders partition 3');
  await expect(lines.first()).toContainText('leader 1 → 5');
  await expect(lines.last()).toContainText('leader aucun → 9');
});

test('a balance of the leaders says what it reorders, what it elects, and when it cannot reach 10 %', async ({ page }) => {
  const empty = { replicas: 10, replicas_after: 10, bytes: 0, bytes_after: 0, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 };
  const after = {
    partitions: 2,
    elected: 1,
    bytes: 0,
    leader_spread: { before: 46.2, after: 12 },
    brokers: [
      { ...empty, id: 1, leaders: 5, leaders_after: 3 },
      { ...empty, id: 5, leaders: 1, leaders_after: 2 },
      { ...empty, id: 9, leaders: 2, leaders_after: 2 },
    ],
    moves: [
      { topic: 'orders', partition: 0, from: [1, 5, 9], to: [5, 1, 9], bytes: 0 },
      { topic: 'orders', partition: 3, from: [1, 9, 5], to: [9, 1, 5], bytes: 0 },
    ],
    elections: [{ topic: 'orders', partition: 4, from: 9, to: 1 }],
  };
  const plan = { kind: 'placement.leaders', target: 'orders', destructive: false, reversible: false, blockers: [], warnings: [{ code: 'leaders_uneven', detail: '12' }], after, fingerprint: 'x' };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await page.goto(`${base}/t/orders?tab=placement`);
  await topicAct(page, 'topic-leaders-action');
  await page.getByTestId('leaders-mode-balance').click();
  await expect(panel(page)).toContainText('Équilibrer les leaders de orders');
  await expect(summary(page)).toContainText('2 partitions réordonnées');
  await expect(summary(page)).toContainText('1 élue sans changer d’ordre');
  await expect(page.getByTestId('plan-spread')).toContainText('écart de leaders 46 % → 12 %');
  await expect(page.getByTestId('action-warning-leaders_uneven')).toContainText('L’écart de leaders reste de 12 %');
  await expect(page.getByTestId('preview-broker-1')).toContainText('5 → 3 leaders');
  await expect(page.getByTestId('preview-broker-9')).toHaveAttribute('data-moved', 'false');
  await expect(confirm(page)).toContainText('Lancer l’équilibrage');
  // Back to the election: the request changes, and so does the preview.
  await page.unroute(`**${url}/actions/plan`);
  await page.getByTestId('leaders-mode-elect').click();
  await expect(panel(page)).toContainText('Élire les leaders préférés de orders');
  await expect(page.getByTestId('plan-spread')).toHaveCount(0);
  await expect(confirm(page)).toContainText('Élire les leaders');
});

test('a plan that cannot hold the rule is refused, with the reason in words', async ({ page }) => {
  const topic = 'orders';
  const [first] = await targets(page, topic);
  await reassign(page, topic, [first]);
  const refusal = page.getByTestId('action-blocker-plan_refused');
  await expect(refusal).toContainText('Plan refusé : 6 partitions n’ont pas de place, dont orders/');
  await expect(refusal).toContainText('Les copies d’une partition restent aussi réparties entre racks et machines que Kafka les placerait');
  await expect(refusal).not.toContainText('no_broker_keeps_the_rule');
  await expect(confirm(page)).toBeDisabled();
  await expect(page.getByTestId('action-hint')).toContainText('Bloqué');
  // The pickers stay: every broker allowed again, and the preview is asked again.
  await page.getByTestId('pick-all').click();
  await expect(page.getByTestId('action-preview')).toHaveCount(0);
});

test('what the API refuses by code reads in words too', async ({ page }) => {
  const plan = {
    kind: 'placement.move',
    target: 'orders',
    destructive: false,
    reversible: false,
    blockers: [
      { code: 'disk_would_fill', detail: '4' },
      { code: 'broker_unknown', detail: '99' },
      { code: 'throttle_in_use', detail: 'orders' },
      { code: 'partitions_moving', detail: '2' },
    ],
    warnings: [{ code: 'crosses_racks' }, { code: 'sizes_unknown' }, { code: 'disk_unknown', detail: '4, 5' }, { code: 'broker_is_voter', detail: '1' }],
    after: {
      partitions: 1234,
      bytes: 3 * 1024 ** 3,
      rate: 50 * 1024 ** 2,
      seconds: 61,
      brokers: [{ id: 4, replicas: 10, replicas_after: 40, leaders: 1, leaders_after: 1, bytes: 1, bytes_after: 2, in: 30, out: 0, bytes_in: 1, disk_percent_after: 93 }],
      moves: Array.from({ length: 200 }, (_, partition) => ({ topic: 'orders', partition, from: [1, 2, 3], to: [4, 2, 3], bytes: 1024 })),
    },
    fingerprint: 'x',
  };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: plan }));
  await reassign(page, 'orders', [4]);
  await expect(page.getByTestId('action-blocker-disk_would_fill')).toContainText('Le disque du broker 4 dépasserait 90 %');
  await expect(page.getByTestId('action-blocker-broker_unknown')).toContainText('Le broker 99');
  await expect(page.getByTestId('action-blocker-throttle_in_use')).toContainText('throttle');
  await expect(page.getByTestId('action-warning-crosses_racks')).toContainText('changent de rack');
  await expect(page.getByTestId('action-warning-sizes_unknown')).toContainText('sous-estimés');
  await expect(page.getByTestId('action-blocker-partitions_moving')).toContainText('2 partition(s)');
  await expect(page.getByTestId('action-warning-disk_unknown')).toContainText('4, 5');
  await expect(page.getByTestId('action-warning-broker_is_voter')).toContainText('quorum');
  await expect(summary(page)).toContainText('1 234 partitions à déplacer');
  await expect(summary(page)).toContainText('au moins 1 min au throttle de 50 Mio/s');
  await expect(page.getByTestId('preview-disk-4')).toHaveClass(/bad/);
  // 100,000 partitions fold the same way: the 200 of the plan, and how many there are.
  await expect(page.getByTestId('placement-moves').locator('summary')).toHaveText('Voir les 200 premiers mouvements, sur 1 234');
  await expect(page.getByTestId('placement-move')).toHaveCount(0);
  await page.getByTestId('placement-moves').locator('summary').click();
  await expect(page.getByTestId('placement-move')).toHaveCount(200);
});

test('a preview of a large cluster lists the brokers a plan touches and counts the others by rack', async ({ page }) => {
  const held = { replicas: 10, replicas_after: 10, leaders: 2, leaders_after: 2, bytes: 1024, bytes_after: 1024, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 };
  const after = {
    partitions: 10,
    bytes: 10240,
    brokers: [
      { ...held, id: 1, replicas_after: 0, bytes_after: 0, out: 10 },
      { ...held, id: 5, replicas_after: 20, bytes_after: 11264, in: 10, bytes_in: 10240 },
    ],
    untouched: [
      { rack: 'dc-a', brokers: 3 },
      { rack: 'dc-b', brokers: 3 },
      { rack: 'dc-c', brokers: 4 },
    ],
    moves: [],
  };
  await page.route(`**${url}/actions/plan`, (r) => r.fulfill({ json: { kind: 'placement.move', target: 'orders', destructive: false, reversible: false, blockers: [], warnings: [], after, fingerprint: 'x' } }));
  await reassign(page, 'orders', [4]);
  // The two brokers listed are drawn, in their place on the map, and the rest is one line.
  await expect(preview(page).locator('[data-testid^="preview-broker-"]')).toHaveCount(2);
  await expect(page.getByTestId('preview-rack-dc-a').getByTestId('preview-broker-1')).toHaveAttribute('data-moved', 'true');
  await expect(page.getByTestId('preview-out-1')).toContainText('−10 partent');
  await expect(page.getByTestId('preview-in-5')).toContainText('+10 arrivent');
  const rest = page.getByTestId('placement-untouched');
  await expect(rest).toContainText('10 brokers inchangés');
  await expect(rest).toContainText('dc-a 3 · dc-b 3 · dc-c 4');
});

/** The partitions of the job shown: the Table view of the screen (the drawing, or the orders of a balance of the leaders, hold no page, filter or error). */
async function secondItems(page: Page) {
  const table = page.getByTestId('moves-view-table');
  await table.click();
  await expect(table).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('move-table')).toBeVisible();
}

test('a job says why it stopped, a page of partitions at a time', async ({ page }) => {
  const of = (state: string, reason: string, counts: Record<string, number>) => ({
    id: 7,
    cluster: 'atelier',
    kind: 'placement.drain',
    target: 'broker:4',
    actor: 'admin',
    state,
    reason,
    rate: 1048576,
    brokers: [],
    created: Date.now(),
    updated: Date.now(),
    counts,
    bytes: { done: 1024 },
  });
  const item = (partition: number) => ({ topic: 'orders', partition, before: [1, 2, 3], after: [4, 2, 3], bytes: 1024, state: 'pending' });
  let shown = of('paused', 'broker_lost:5', { pending: 60, done: 60 });
  let asked = '';
  await page.route(new RegExp(`${url}/moves(\\?|$)`), (r) => r.fulfill({ json: { items: [shown] } }));
  await page.route(`**${url}/moves/7*`, (r) => {
    asked = r.request().url();
    const offset = Number(new URL(asked).searchParams.get('offset') ?? 0);
    r.fulfill({ json: { job: shown, items: Array.from({ length: offset ? 10 : 50 }, (_, i) => item(offset + i)) } });
  });

  await page.goto(`${base}/moves`);
  await expect(page.getByTestId('move-reason')).toContainText('En pause : le broker 5 est perdu');
  await secondItems(page);
  await expect(page.getByTestId('move-range')).toHaveText('1 à 50 sur 120');
  await expect(page.getByTestId('move-item')).toHaveCount(50);
  await expect(page.getByTestId('move-prev')).toBeDisabled();
  await page.getByTestId('move-next').click();
  await expect(page.getByTestId('move-range')).toHaveText('51 à 60 sur 120');
  await expect(page).toHaveURL(/offset=50/);
  expect(asked).toContain('limit=50');

  shown = of('paused', 'under_min_isr:12', { pending: 60, done: 60 });
  await page.reload();
  await expect(page.getByTestId('move-reason')).toContainText('12 partitions passées sous min.insync.replicas');
  shown = of('paused', 'restart', { pending: 60, done: 60 });
  await page.reload();
  await expect(page.getByTestId('move-reason')).toContainText('Koncierge a redémarré');
  shown = of('running', 'kafka says no', { pending: 60, done: 60 });
  await page.reload();
  await expect(page.getByTestId('move-reason')).toContainText('Dernière erreur');
  await expect(page.getByTestId('move-reason')).toContainText('kafka says no');
  shown = of('done', '', { done: 110, failed: 10 });
  await page.reload();
  await expect(page.getByTestId('move-drained-failed')).toContainText('10 partitions en échec : ne l’arrêtez pas');
  await expect(page.getByTestId('move-drained')).toHaveCount(0);

  // The end of a drain stands on what the broker holds, read again on the map of the cluster.
  await page.route(`**${url}/map*`, async (r) => {
    const res = await r.fetch();
    const map = await res.json();
    for (const rack of map.racks) for (const machine of rack.machines) for (const b of machine.brokers) if (b.id === 4) b.replicas = 2;
    await r.fulfill({ response: res, json: map });
  });
  shown = of('done', '', { done: 120 });
  await page.reload();
  await expect(page.getByTestId('move-drained-left')).toContainText('porte encore 2 réplicas');
  await expect(page.getByTestId('move-drained')).toHaveCount(0);
});

test('a balance of the leaders shows no throttle, says what its cancel leaves, and why a stale partition failed', async ({ page }) => {
  const shown = {
    id: 8,
    cluster: 'atelier',
    kind: 'placement.leaders',
    target: 'atelier',
    actor: 'admin',
    state: 'running',
    reason: '',
    rate: 0,
    brokers: [],
    created: Date.now(),
    updated: Date.now(),
    counts: { pending: 1, failed: 1 },
    bytes: {},
  };
  const items = [
    { topic: 'orders', partition: 0, before: [1, 2, 3], after: [2, 1, 3], bytes: 0, state: 'failed', error: 'replicas_differ' },
    { topic: 'orders', partition: 1, before: [2, 3, 1], after: [3, 2, 1], bytes: 0, state: 'pending' },
  ];
  await page.route(new RegExp(`${url}/moves(\\?|$)`), (r) => r.fulfill({ json: { items: [shown] } }));
  await page.route(`**${url}/moves/8*`, (r) => r.fulfill({ json: { job: shown, items } }));

  await page.goto(`${base}/moves`);
  await expect(job(page)).toHaveAttribute('data-state', 'running');
  await expect(page.getByTestId('move-rate')).toHaveCount(0);
  await expect(page.getByTestId('move-throttle')).toHaveCount(0);
  await secondItems(page);
  await expect(page.locator('[data-testid="move-item"][data-state="failed"]').getByTestId('move-item-error')).toHaveText('Les réplicas ne sont pas ceux du plan.');
  await page.getByTestId('move-cancel').click();
  await expect(page.getByTestId('move-cancel-ask')).toContainText('déjà réordonnées gardent leur nouvel ordre');
  await expect(page.getByTestId('move-cancel-ask')).toContainText('auto.leader.rebalance.enable');
  await prefs(page).lang('en');
  await expect(page.getByTestId('move-cancel-ask')).toContainText('already reordered keep their new order');
  await prefs(page).lang('fr');
});

test('a job that does not exist is said', async ({ page }) => {
  await page.goto(`${base}/moves?job=99999`);
  await expect(page.getByTestId('move-unknown')).toContainText('99999');
});

test('a closed cluster and a reader see the jobs, and nothing to act on', async ({ page }) => {
  const reachable = await actionCall(page, 'plan', { kind: 'placement.rebalance' }, 'banc');
  expect(reachable.status()).toBe(403);

  await page.goto('/c/banc');
  await expect(page.getByTestId('cluster-readonly')).toBeVisible();
  await expect(page.getByTestId('board-plan')).toBeVisible();
  await expect(page.getByTestId('board-plan').locator('[data-testid^="board-broker-"]').first()).toBeVisible();
  await expect(page.getByTestId('cluster-rebalance-action')).toHaveCount(0);
  await expect(page.getByTestId('cluster-leaders-action')).toHaveCount(0);
  await page.goto('/c/banc/t/orders');
  await expect(page.getByTestId('topic-live')).toBeVisible();
  await expect(page.getByTestId('topic-reassign-action')).toHaveCount(0);
  await expect(page.getByTestId('topic-replication-action')).toHaveCount(0);
  await expect(page.getByTestId('topic-leaders-action')).toHaveCount(0);
  await page.goto('/c/banc/b/1?tab=health&view=curves');
  await expect(page.getByTestId('broker-curves')).toBeVisible();
  await expect(page.getByTestId('broker-drain-action')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('broker-move-action')).toHaveAttribute('aria-disabled', 'true');
  await page.goto('/c/banc/moves');
  await expect(page.getByTestId('moves-empty')).toContainText('Aucune partition ne se déplace');

  // At a past date, the gestures wait for the present.
  await page.goto(`${base}?at=${Date.now() - 60_000}`);
  await expect(page.getByTestId('actions-past')).toBeVisible();
  await expect(page.getByTestId('cluster-rebalance-action')).toHaveCount(0);

  await page.context().clearCookies();
  await login(page, 'lecteur');
  await page.goto(`${base}/moves`);
  await tableView(page, 'moves');
  await expect(page.getByTestId('moves-list')).toBeVisible();
  // A job that copied, opened by its address: the last one may be a balance of the leaders, which has no throttle to read.
  const copy = ((await jobs(page)) as (Job & { kind: string })[]).find((j) => j.kind !== 'placement.leaders')!;
  await page.goto(`${base}/moves?job=${copy.id}`);
  await expect(page.getByTestId('move-state')).toBeVisible();
  await expect(page.getByTestId('move-pause')).toHaveCount(0);
  await expect(page.getByTestId('move-cancel')).toHaveCount(0);
  await expect(page.getByTestId('move-rate')).toHaveCount(0);
  await expect(page.getByTestId('move-throttle')).toBeVisible();
  await page.goto(`${base}/t/orders`);
  await expect(page.getByTestId('topic-live')).toBeVisible();
  await expect(page.getByTestId('topic-reassign-action')).toHaveCount(0);
});

test('the screen of the jobs speaks English too', async ({ page }) => {
  await page.goto(`${base}/moves`);
  await expect(page.getByTestId('tab-moves')).toContainText('Réassignations');
  await prefs(page).lang('en');
  await expect(page.getByTestId('tab-moves')).toContainText('Reassignments');
  await tableView(page, 'moves');
  await expect(page.getByTestId('moves-list')).toContainText('Rebalance of the cluster');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('tab-moves')).toContainText('Réassignations');
});

async function themed(browser: Browser, theme: 'light' | 'dark'): Promise<Page> {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'fr-FR', baseURL, colorScheme: theme });
  const page = await context.newPage();
  await login(page);
  return page;
}

test('the preview reads in both themes', async ({ browser }) => {
  test.setTimeout(90_000);
  const seen: Record<string, { tile: string; text: string; bar: string }> = {};
  for (const theme of ['light', 'dark'] as const) {
    const page = await themed(browser, theme);
    await reassign(page, 'orders', await targets(page, 'orders'));
    await expect(preview(page)).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await page.getByTestId('placement-moves').locator('summary').click();
    await page.waitForTimeout(600);
    await page.evaluate(() => scrollTo(0, 0));
    await page.screenshot({ path: `test-results/placement/apercu-1440-${theme}.png`, fullPage: true });
    const moved = page.locator('[data-testid^="preview-broker-"][data-moved="true"]').first();
    seen[theme] = await moved.evaluate((el) => ({
      tile: getComputedStyle(el).backgroundColor,
      text: getComputedStyle(el).color,
      bar: getComputedStyle(el.querySelector('.bar .kept') as Element).backgroundColor,
    }));
    await page.goto(`${base}/moves`);
    await tableView(page, 'moves');
    await expect(page.getByTestId('moves-list')).toBeVisible();
    await page.waitForTimeout(600);
    await page.screenshot({ path: `test-results/placement/suivi-1440-${theme}.png`, fullPage: true });
    await page.goto(`${base}/journal`);
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-table')).toBeVisible();
    await expect(page.locator('[data-testid="journal-entry"]').first()).toBeVisible();
    await page.waitForTimeout(600);
    await page.screenshot({ path: `test-results/placement/journal-1440-${theme}.png` });
    await page.context().close();
  }
  expect(seen.dark.tile).not.toBe(seen.light.tile);
  expect(seen.dark.text).not.toBe(seen.light.text);
  expect(seen.dark.bar).not.toBe(seen.light.bar);
});
