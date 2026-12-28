import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { baseURL } from './ports';
import { readFileSync } from 'node:fs';
import { topicAct } from './donnees-helpers';
import { brokerAct } from './physique-helpers';

// v33, lot F3a: the leaders taken away from a broker before it is restarted, then given back (cluster `demote`, open to actions; a demotion
// is not a destructive gesture, so no second operator is asked). The whole way, in one order: the answer « ready? » of a broker, the removal
// from that answer, the broker set aside on the band, the refusal of a second removal, the plan that goes stale, the way back.
const url = '/api/v1/clusters/demote';
const csrf = async (page: Page) => (await (await page.request.get('/api/v1/session')).json()).csrf ?? '';
type Away = { at?: number; demotions: { job: number; away: number[]; open: number; held?: number; state: string }[]; unknown?: string };
const away = async (page: Page): Promise<Away> => (await page.request.get(`${url}/leadership-away`)).json();

// The twelve brokers are not equal in front of the answer: one that is ready, and that leads something, is the one to take (never a number written
// in the test).
async function readyBroker(page: Page): Promise<number> {
  let found = 0;
  await expect
    .poll(
      async () => {
        for (let id = 1; id <= 12 && !found; id++) {
          const r = await (await page.request.get(`${url}/restart-ready?broker=${id}`)).json();
          if ((r.ready?.verdict === 'yes' || r.ready?.verdict === 'yes_but') && (r.ready.counts?.leaders ?? 0) > 0) found = id;
        }
        return found;
      },
      { timeout: 150_000, intervals: [3000] },
    )
    .toBeGreaterThan(0);
  return found;
}

const panel = (page: Page) => page.getByTestId('action-panel');

async function confirmDone(page: Page) {
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-done')).toBeVisible({ timeout: 60_000 });
}

async function openAway(page: Page, id: number) {
  await page.goto(`/c/demote/b/${id}?tab=restarts`);
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^yes/, { timeout: 1000 });
  await page.getByTestId('restart-ready-away').click();
  await expect(page.getByTestId('leaders-mode-away')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`away-broker-${id}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('action-preview')).toBeVisible();
}

test.describe.serial('retirer les leaders, puis les rendre', () => {
  test.beforeEach(() => test.setTimeout(240_000));
  // The cluster `demote` replays 25 hours (sim_replay), and its leaders and ISR move until the replay has caught up with the clock. The wait is
  // on a state read from the API, not on a delay: the capture of the answer « leadership-away » is on the clock of the cluster, which is in the
  // past while it replays; a capture dated after the moment the wait started can only have been made once the clock had caught up.
  test.beforeAll(async ({ browser }) => {
    test.setTimeout(240_000);
    const page = await browser.newPage({ baseURL });
    await login(page);
    const since = Date.now();
    await expect.poll(async () => (await away(page)).at ?? 0, { timeout: 200_000, intervals: [2000] }).toBeGreaterThanOrEqual(since);
    await page.close();
  });
  let id = 0;
  let job = 0;

  test('from the answer « ready? », the leaders are taken away and the broker is set aside on the band', async ({ page }) => {
    await login(page);
    id = await readyBroker(page);
    await openAway(page, id);
    // No preview button: the preview of an election comes at once, and nothing is asked a second operator.
    await expect(page.getByTestId('action-preview-button')).toHaveCount(0);
    await expect(page.getByTestId('approval-note')).toHaveCount(0);
    await page.screenshot({ path: 'test-results/demote-v33/away-preview.png' });
    await confirmDone(page);
    // The band reads the last collection: it shows the broker set aside once the capture has come, on the work chosen in In progress.
    await expect.poll(async () => (await away(page)).demotions?.some((d) => d.away.includes(id)), { timeout: 120_000, intervals: [3000] }).toBe(true);
    job = (await away(page)).demotions.find((d) => d.away.includes(id))!.job;
    await page.goto(`/c/demote/operations?lu=job:${job}`);
    const band = page.getByTestId(`leadership-away-${job}`);
    await expect(band).toBeVisible({ timeout: 60_000 });
    await expect(band.locator(`[data-broker="${id}"]`)).toBeVisible();
    // Review 15 (changed on purpose): while the job works the band offers « Resume… », not the return; the return comes once it is done.
    await expect.poll(async () => (await away(page)).demotions?.find((d) => d.job === job)?.state, { timeout: 120_000, intervals: [3000] }).toBe('done');
    await expect(page.getByTestId('leadership-away-back').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('leadership-away-back-ready').first()).toBeVisible();
    await expect(page.getByTestId('leadership-away-resume')).toHaveCount(0);
    await expect(page.getByTestId('leadership-away-job')).toHaveAttribute('href', new RegExp(`/c/demote/moves\\?job=${job}$`));
    await page.screenshot({ path: 'test-results/demote-v33/band.png' });
  });

  test('a second removal of the same broker is refused while the first is open', async ({ page }) => {
    await login(page);
    // The answer may now say « wait » (the leaders are still held): the removal is opened by the gesture of the cluster.
    await page.goto('/c/demote');
    await page.getByTestId('cluster-leaders-action').click();
    // The overlap is judged on the capture that follows the end of the job: while it runs, the refusal is « a move is running », another one.
    await expect.poll(async () => (await away(page)).demotions?.find((d) => d.job === job)?.state, { timeout: 120_000, intervals: [3000] }).toBe('done');
    // The same broker has nothing left to give (the first removal took it all): the refusal comes for a broker whose removal would reorder
    // partitions that the open demotion laid down. The plan of the API says which one, never a number written here.
    let other = 0;
    for (let b = 1; b <= 12 && !other; b++) {
      if (b === id) continue;
      const plan = await (await actionCall(page, 'plan', { kind: 'placement.leaders', away: [b] }, 'demote')).json();
      if ((plan.blockers ?? []).some((n: { code: string }) => n.code === 'demotion_overlaps')) other = b;
    }
    expect(other, 'a broker whose removal overlaps the open demotion').toBeGreaterThan(0);
    await page.getByTestId('leaders-mode-away').click();
    await page.getByTestId(`away-broker-${other}`).click();
    await expect(page.getByTestId('action-blocker-demotion_overlaps')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('action-blocker-away-link')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
  });

  test('a plan that went stale is refused, nothing is written twice', async ({ page }) => {
    await login(page);
    // Give the first back through the API, then preview a second removal on the screen, and let another one pass first.
    await act(page, { kind: 'placement.undo', job }, 'demote');
    await expect.poll(async () => (await away(page)).demotions?.some((d) => d.job === job), { timeout: 120_000, intervals: [3000] }).toBe(false);
    await openAway(page, id).catch(async () => {
      // The answer may say « wait » while the first demotion's elections settle: take the cluster gesture instead.
      await page.goto('/c/demote');
      await page.getByTestId('cluster-leaders-action').click();
      await page.getByTestId('leaders-mode-away').click();
      await page.getByTestId(`away-broker-${id}`).click();
      await expect(page.getByTestId('action-preview')).toBeVisible();
    });
    const plan = await (await actionCall(page, 'plan', { kind: 'placement.leaders', away: [id] }, 'demote')).json();
    expect(plan.fingerprint).toBeTruthy();
    await act(page, { kind: 'placement.leaders', away: [id] }, 'demote');
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-stale')).toBeVisible({ timeout: 30_000 });
    await page.screenshot({ path: 'test-results/demote-v33/stale.png' });
  });

  // Review 3 and 15: the band counts from the ISR what can be given back; « give back everything » waits for all of it, « what is ready »
  // is offered only when something is, and a job that is not done offers « Resume… » instead of the return. The answer is the real one, with
  // the counts or the state of the job set.
  test('the band counts what is ready, offers the return by its state and says why not everything', async ({ page }) => {
    await login(page);
    // The removal started by the previous test runs for a few seconds (« running », nothing laid yet): the counts are read once it is done,
    // the real state, never a forced one.
    await expect.poll(async () => (await away(page)).demotions?.every((d) => d.state === 'done'), { timeout: 120_000, intervals: [3000] }).toBe(true);
    let patch: Record<string, unknown> = {};
    await page.route('**/clusters/demote/leadership-away', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      await route.fulfill({ response: r, json: { ...j, demotions: (j.demotions ?? []).map((d: Record<string, unknown>) => ({ ...d, ...patch })) } });
    });
    const real = (await away(page)).demotions.find((d) => d.away.includes(id)) as unknown as { job: number; open: number; ready: number; not_ready: number };
    await page.goto(`/c/demote/operations?lu=job:${real.job}`);
    const row = page.getByTestId(`leadership-away-${real.job}`);
    const back = row.getByTestId('leadership-away-back');
    const ready = row.getByTestId('leadership-away-back-ready');
    expect(real.ready + real.not_ready).toBe(real.open);
    if (real.ready > 0) await expect(ready).toContainText(String(real.ready), { timeout: 60_000 });
    else await expect(ready).toHaveCount(0, { timeout: 60_000 });
    if (real.not_ready === 0) await expect(back).toBeEnabled();
    patch = { open: 7, ready: 4, not_ready: 3 };
    await expect(ready).toContainText('4', { timeout: 60_000 });
    await expect(back).toBeDisabled();
    await expect(row.getByTestId('leadership-away-back-why')).toContainText('3');
    patch = { open: 3, ready: 0, not_ready: 3 };
    await expect(ready).toHaveCount(0, { timeout: 60_000 });
    await expect(back).toBeDisabled();
    patch = { state: 'paused' };
    await expect(row.getByTestId('leadership-away-resume')).toBeVisible({ timeout: 60_000 });
    await expect(row.getByTestId('leadership-away-back')).toHaveCount(0);
    await expect(row.getByTestId('leadership-away-back-ready')).toHaveCount(0);
  });

  test('the way back: the band gives the leaders back and goes away', async ({ page }) => {
    await login(page);
    await expect.poll(async () => (await away(page)).demotions?.some((d) => d.away.includes(id)), { timeout: 120_000, intervals: [3000] }).toBe(true);
    // The leaders are given back once the removal is done and captured: while its job runs, nothing of it is « on the cluster » yet.
    await expect
      .poll(async () => (await away(page)).demotions?.some((d) => d.away.includes(id) && d.state === 'done' && d.open > 0), { timeout: 120_000, intervals: [3000] })
      .toBe(true);
    await page.goto(`/c/demote/operations?lu=job:${(await away(page)).demotions.find((d) => d.away.includes(id))!.job}`);
    // Review 4: « give back what is ready » stays the whole work with ready_only even when a partition moved since (never a list of parts).
    const sent: Record<string, unknown>[] = [];
    page.on('request', (req) => {
      if (req.method() === 'POST' && req.url().endsWith('/actions/plan')) sent.push(req.postDataJSON());
    });
    await page.route('**/clusters/demote/moves/*/undoable', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      await route.fulfill({ response: r, json: { topics: [{ ...j.topics[0], moved: [j.topics[0].partitions[0]] }, ...j.topics.slice(1)] } });
    });
    await page.getByTestId('leadership-away-back-ready').first().click();
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect.poll(() => sent.at(-1)?.ready_only).toBe(true);
    expect(sent.at(-1)).not.toHaveProperty('parts');
    await page.unroute('**/clusters/demote/moves/*/undoable');
    await page.reload();
    await page.getByTestId('leadership-away-back').first().click();
    // Giving back is a partial undo of the job: its preview is read at once too, on the present state (no preview button).
    await expect(page.getByTestId('action-preview-button')).toHaveCount(0);
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await confirmDone(page);
    await expect.poll(async () => (await away(page)).demotions?.some((d) => d.away.includes(id)), { timeout: 120_000, intervals: [3000] }).toBe(false);
    await page.reload();
    await expect(page.getByTestId('leadership-away')).toHaveCount(0, { timeout: 60_000 });
  });

  // « Wait »: a copy of a partition is being moved onto the broker studied. The situation is made by the simulator, from a move that the API
  // launches (cause `reassigning`); the removal of the leaders is no longer offered, and the reason is said.
  test('a copy being moved onto the broker: the answer says wait, the removal is not offered and the reason is said', async ({ page }) => {
    await login(page);
    const map = (await (await page.request.get(`${url}/map`)).json()).racks as { machines: { brokers: { id: number; leaders: number }[] }[] }[];
    const all = map.flatMap((r) => r.machines.flatMap((m) => m.brokers));
    const brokers = all.map((b) => b.id);
    // The broker that receives the copy leads something: it is the one for which the removal of leaders would otherwise be offered.
    const leading = new Set(all.filter((b) => b.leaders > 0).map((b) => b.id));
    const topics = ((await (await page.request.get(`${url}/topics?limit=50`)).json()).items as { name: string }[]).map((x) => x.name).filter((n) => !n.startsWith('__'));
    expect(topics.length, 'a topic of the cluster').toBeGreaterThan(0);
    // A partition, a copy to leave and a broker to arrive at that the plan of the API accepts (some topics carry a rule that keeps their copies).
    let found: { topic: string; id: number; leaves: number; dest: number; body: Record<string, unknown> } | null = null;
    for (const topic of topics.slice(0, 8)) {
      const { partitions } = await (await page.request.get(`${url}/topics/${encodeURIComponent(topic)}`)).json();
      for (const part of (partitions as { id: number; replicas: number[] }[]).slice(0, 3)) {
        const leaves = part.replicas[part.replicas.length - 1];
        for (const dest of brokers.filter((b) => leading.has(b) && !part.replicas.includes(b))) {
          if (found) break;
          const body = { kind: 'placement.move', topic, partition: part.id, from: [leaves], brokers: [dest, ...part.replicas.filter((b) => b !== leaves)] };
          const plan = await (await actionCall(page, 'plan', body, 'demote')).json();
          if (!(plan.blockers ?? []).length && plan.fingerprint) found = { topic, id: part.id, leaves, dest, body };
        }
      }
      if (found) break;
    }
    expect(found, 'a move that the plan accepts').not.toBeNull();
    const { dest, body } = found!;
    // The panel is open on the destination before the move starts: the screen follows the answer as it changes.
    await page.goto(`/c/demote/b/${dest}?tab=restarts`);
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|wait|no|unknown)/);
    await act(page, body, 'demote');
    const ready = page.getByTestId('restart-ready');
    await expect(ready).toHaveAttribute('data-verdict', 'wait', { timeout: 120_000 });
    await expect(ready.locator('[data-fact="reassigning"]')).toContainText('en réassignation');
    // What it leads is at the head; the coordinators to move are among the checks; the application speaks to « vous ».
    await expect(page.getByTestId('broker-restarts-leaders')).toBeVisible();
    await expect(ready.locator('[data-check="coordinators"]')).toContainText('de consumer groups');
    await expect(page.getByTestId('broker-restarts-indicators')).toContainText(/Attendez|Attendre le broker \d+/);
    // The removal stays in place, shut, its reason in the bubble.
    await expect(page.getByTestId('restart-ready-away')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('restart-ready-away')).toHaveAttribute('title', /attendre/);
    for (const width of [1280, 1500]) {
      await page.setViewportSize({ width, height: 900 });
      await page.screenshot({ path: test.info().outputPath(`wait-${width}.png`) });
    }
  });
});

// The count of the removals is cut when more jobs exist than the journal is read for (server side: leadership_f3a_test.go); the screen says it.
// The real answer is read and only the flag is set, so that the sentence is what is tested.
test('a count that does not cover everything says so, in both languages', async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
  await page.route('**/clusters/demote/leadership-away', async (route) => {
    const r = await route.fetch();
    await route.fulfill({ response: r, json: { ...(await r.json()), partial: true } });
  });
  // No work of removal is needed: the column of In progress says it on its own.
  await page.goto('/c/demote/operations');
  await expect(page.getByTestId('leadership-away-partial')).toContainText('ne couvre pas tout', { timeout: 60_000 });
  // The language of the account wins over the one of the browser, and the account is shared with the other specs: only this page reads English.
  await page.route('**/api/v1/session', async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    await route.fulfill({ response: r, json: { ...j, prefs: { ...j.prefs, lang: 'en' } } });
  });
  await page.reload();
  await expect(page.getByTestId('leadership-away-partial')).toContainText('does not cover everything', { timeout: 60_000 });
});

// Review 8: the answer is for everyone, the removal only for who may act; nothing is offered on a date in the past.
test('a reader reads the answer without the removal, and the past offers nothing', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page, 'lecteur');
  await page.goto('/c/demote/b/1?tab=restarts');
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|yes_but|wait|no|unknown)$/, { timeout: 60_000 });
  // The step stays in place, shut, and says why.
  await expect(page.getByTestId('restart-ready-away')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('restart-ready-away')).toHaveAttribute('title', /opérateur/i);
  await page.goto(`/c/demote/b/1?tab=restarts&at=${Date.now() - 300_000}`);
  await expect(page.getByTestId('restart-ready-past')).toBeVisible();
  await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
});

// Review 2 and 7: a reading that fails after a first one does not leave the last answer in place, nor the cells green.
test('a reading that fails replaces the answer with « unknown »', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await page.goto('/c/demote/b/1?tab=restarts');
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^(yes|yes_but|wait|no)$/, { timeout: 60_000 });
  await page.route('**/clusters/demote/restart-ready*', (route) => route.fulfill({ status: 503, json: { error: { code: 'no_reading', message: 'no reading' } } }));
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', 'unknown', { timeout: 60_000 });
  await expect(page.getByTestId('restart-ready-failed')).toBeVisible();
  await expect(page.getByTestId('restart-ready-away')).toHaveCount(0);
  // No broker stays drawn as safe under an answer that is no longer read.
  await expect(page.getByTestId('restart-ready').locator('[data-row]')).toHaveCount(0);
});

// Review 11: another scope of the answer gives another form (the broker, then its machine), never the first one kept.
test('changing the scope of the answer changes the form of the removal', async ({ page }) => {
  test.setTimeout(300_000);
  await login(page);
  // A machine of two brokers or more, ready, that leads something: the broker is one of its brokers.
  let found: { machine: string; brokers: number[] } | null = null;
  await expect
    .poll(
      async () => {
        const map = (await (await page.request.get(`${url}/map`)).json()).racks as { machines: { name: string }[] }[];
        for (const m of map.flatMap((r) => r.machines)) {
          const r = await (await page.request.get(`${url}/restart-ready?machine=${encodeURIComponent(m.name)}`)).json();
          if ((r.ready?.verdict === 'yes' || r.ready?.verdict === 'yes_but') && (r.ready.counts?.leaders ?? 0) > 0 && r.brokers.length > 1) {
            const b = await (await page.request.get(`${url}/restart-ready?broker=${r.brokers[0]}`)).json();
            if ((b.ready?.verdict === 'yes' || b.ready?.verdict === 'yes_but') && (b.ready.counts?.leaders ?? 0) > 0) {
              found = { machine: m.name, brokers: r.brokers };
              return true;
            }
          }
        }
        return false;
      },
      { timeout: 150_000, intervals: [3000] },
    )
    .toBe(true);
  const { brokers } = found!;
  await page.goto(`/c/demote/b/${brokers[0]}?tab=restarts`);
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^yes/, { timeout: 60_000 });
  await page.getByTestId('restart-ready-away').click();
  await expect(page.getByTestId(`away-broker-${brokers[0]}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`away-broker-${brokers[1]}`)).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId('ready-scope-machine').click();
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-scope', 'machine');
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^yes/, { timeout: 60_000 });
  await page.getByTestId('restart-ready-away').click();
  await expect(page.getByTestId(`away-broker-${brokers[1]}`)).toHaveAttribute('aria-pressed', 'true');
});

// Review 17, 10, 18: brokers that do not follow one another are all said, the quorum phrase follows what the answer says of it, and the button
// of a machine on the map names it, says it is pressed, and leads the focus to the answer. The real answer is read, only these fields are set.
test('the answer of a machine names its brokers, says the quorum is not concerned and takes the focus', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const machine = ((await (await page.request.get(`${url}/map`)).json()).racks as { machines: { name: string }[] }[]).flatMap((r) => r.machines)[0]!.name;
  await page.route('**/clusters/demote/restart-ready*', async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    await route.fulfill({ response: r, json: { ...j, brokers: [1, 5, 9], ready: { ...j.ready, verdict: 'yes', reasons: [], quorum: 'not_applicable' } } });
  });
  await page.goto(`/c/demote?lu=machine:${encodeURIComponent(machine)}`);
  // The button is on the detail of the machine, which names it.
  await expect(page.getByTestId('board-chosen')).toContainText(machine);
  const button = page.getByTestId(`ready-machine-${machine}`);
  await button.click();
  const ready = page.getByTestId('restart-ready');
  await expect(ready).toContainText('1, 5, 9', { timeout: 60_000 });
  await expect(ready).toContainText('hors sujet');
  await expect(ready).not.toContainText('garde sa majorité');
  await expect(ready).toBeFocused();
  // It says it is pressed while its answer is open.
  await expect(button).toHaveAttribute('aria-pressed', 'true');
});

// Review 14: a reading of the band that fails is said, with the hour, even at the very first one (no band at all hid it).
test('the band says it when its reading fails', async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
  await page.route('**/clusters/demote/leadership-away', (route) => route.fulfill({ status: 503, json: { error: { code: 'no_reading', message: 'no reading' } } }));
  await page.goto('/c/demote/operations');
  await expect(page.getByTestId('leadership-away-failed')).toBeVisible({ timeout: 60_000 });
});

// What the notes and the tiles of a preview look like on the screen (rendered, not read from the sources).
test('a counted note that only has the forms « one » and « other » is said, not given as a technical code', async ({ page }) => {
  await login(page);
  const empty = { replicas: 10, replicas_after: 10, bytes: 0, bytes_after: 0, in: 0, out: 0, bytes_in: 0, disk_percent_after: 12 };
  const after = { partitions: 2, bytes: 0, brokers: [{ ...empty, id: 1, leaders: 5, leaders_after: 3 }], moves: [] };
  const plan = { kind: 'placement.leaders', target: 'orders', destructive: false, reversible: false, blockers: [], warnings: [{ code: 'undo_claimed', detail: '3' }], after, fingerprint: 'x' };
  await page.route('**/clusters/atelier/actions/plan', (r) => r.fulfill({ json: plan }));
  await page.goto('/c/atelier/t/orders');
  await topicAct(page, 'topic-leaders-action');
  const note = page.getByTestId('action-warning-undo_claimed');
  await expect(note).toContainText('3 partitions sont tenues par un retrait plus récent');
  await expect(note).not.toContainText('code technique');
});

test('a tile of a lost broker keeps its red border in the preview', async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
  const brokers = ((await (await page.request.get('/api/v1/clusters/atelier/map')).json()).racks as { machines: { brokers: { id: number; lost: boolean; replicas: number }[] }[] }[]).flatMap((r) => r.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost && b.replicas > 0);
  expect(brokers.length).toBeGreaterThan(2);
  const [drained, lost] = [brokers[0]!.id, brokers[1]!.id];
  // The map says the second broker is lost (the page reads it to tell which tiles are lost); the plan is the server's.
  await page.route('**/clusters/atelier/map', async (route) => {
    const r = await route.fetch();
    const m = await r.json();
    for (const rk of m.racks) for (const mc of rk.machines) for (const b of mc.brokers) if (b.id === lost) b.lost = true;
    await route.fulfill({ response: r, json: m });
  });
  await page.goto(`/c/atelier/b/${drained}`);
  await brokerAct(page, 'broker-drain-action');
  await page.getByTestId('action-preview-button').click();
  const tile = page.getByTestId(`preview-broker-${lost}`);
  await expect(tile).toHaveClass(/\blost\b/, { timeout: 60_000 });
  const [border, bad] = await tile.evaluate((el) => {
    const probe = document.createElement('i');
    probe.style.color = 'var(--bad)';
    document.body.append(probe);
    const bad = getComputedStyle(probe).color;
    probe.remove();
    return [getComputedStyle(el).borderTopColor, bad];
  });
  expect(border).toBe(bad);
});

// Sentences of the notes of a removal of leaders, read from the sources (the screens import the runes: no server needed).
test.describe('les phrases du retrait, lues dans les sources', () => {
  const src = (f: string) => readFileSync(new URL(`../src/${f}`, import.meta.url), 'utf8');
  test('the note of a partition not ready says what Kafka does, the answer speaks to « vous », and the coordinators are « de coordination »', () => {
    const placement = src('lib/i18n/placement.ts');
    expect(placement).toContain('Kafka refuserait de le remettre en tête');
    expect(placement).not.toContain('le rendre maintenant la mettrait hors ligne');
    const ops = src('lib/i18n/operations.ts');
    expect(ops).toContain("'ready.word.wait': 'Attendez'");
    expect(ops).not.toMatch(/'(ready|operation\.advice|operation\.strip)[^']*': '[Aa]ttends/);
    expect(ops).toContain("'ready.r.hopeless.other': 'partitions sans copie, ou sous leur minimum pour de bon'");
    expect(ops).toContain("'ready.r.out_of_isr.other': 'partitions avec un réplica hors de l’ISR'");
  });
});
