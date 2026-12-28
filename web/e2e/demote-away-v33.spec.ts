import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { baseURL } from './ports';
import { tableView } from './physique-helpers';

// v33, lot F3a, review 2 (cluster `upgrade`, open to actions; independent of demote-v33): what the answer « ready? » offers follows the
// answer it is read on (the scope, the date, a reading that fails), never the one of before.
const url = '/api/v1/clusters/upgrade';

// A broker that is ready and leads something is the one to take: read from the API, never a number written here.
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

async function ask(page: Page, id: number) {
  await page.goto(`/c/upgrade/b/${id}?tab=restarts`);
  await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', /^yes/, { timeout: 60_000 });
}

test.describe('prêt à redémarrer ?', () => {
  test.beforeEach(() => test.setTimeout(240_000));

  test('the form of the removal closes when the scope changes, the verdict staying the same', async ({ page }) => {
    await login(page);
    // The answer of every scope is completed to « yes, with leaders »: only the change of scope can close the form.
    await page.route('**/api/v1/clusters/upgrade/restart-ready*', async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      j.ready = { ...j.ready, verdict: 'yes', reasons: [], counts: { ...j.ready?.counts, leaders: 2 } };
      await route.fulfill({ response: r, json: j });
    });
    await page.goto('/c/upgrade/b/1?tab=restarts');
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-verdict', 'yes', { timeout: 60_000 });
    await page.getByTestId('restart-ready-away').click();
    await expect(page.getByTestId('leaders-mode-away')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('ready-scope-machine').click();
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-scope', 'machine');
    await expect(page.getByTestId('restart-ready-away')).toBeVisible();
    await expect(page.getByTestId('leaders-mode-away')).toHaveCount(0);
  });

  test('a drawing that cannot be read again is dashed under the new verdict', async ({ page }) => {
    await login(page);
    const id = await readyBroker(page);
    await ask(page, id);
    const rows = page.getByTestId('restart-ready').locator('[data-row]');
    await expect(rows.first()).toBeVisible();
    // Only the map fails (the answer itself is read): the old drawing is not kept under the new verdict.
    await page.route('**/api/v1/clusters/upgrade/map*', (r) => r.abort());
    await page.getByTestId('ready-scope-machine').click();
    await expect(page.getByTestId('restart-ready')).toHaveAttribute('data-scope', 'machine');
    await expect(page.getByTestId('restart-ready-nomap')).toBeVisible({ timeout: 60_000 });
    await expect(rows).toHaveCount(0);
  });

  test('read at a date, the map does not ask whether a machine is ready', async ({ page }) => {
    await login(page);
    // The question of a machine is asked on its detail, chosen on the map.
    const map = (await (await page.request.get(`${url}/map`)).json()).racks as { machines: { name: string }[] }[];
    const machine = map.flatMap((r) => r.machines)[0]!.name;
    await page.goto(`/c/upgrade?lu=machine:${encodeURIComponent(machine)}`);
    await expect(page.getByTestId(`ready-machine-${machine}`)).toBeVisible({ timeout: 60_000 });
    await page.goto(`/c/upgrade?lu=machine:${encodeURIComponent(machine)}&at=${Date.now() - 600_000}`);
    await expect(page.getByTestId('board-chosen')).toContainText(machine, { timeout: 60_000 });
    await expect(page.locator('[data-testid^="ready-machine-"]')).toHaveCount(0);
  });
});

// What the band « Leaders retirés », the approvals and the jobs say of a removal: a real answer, completed with the removal that the
// cluster has not made (the gestures themselves are those of demote-v33).
const NOW = () => Date.now();
type Demo = { job: number; away: number[]; open: number; ready: number; not_ready: number; held: number; failed: number; state: string; created: number };
const demo = (o: Partial<Demo>): Demo => ({ job: 9001, away: [3], open: 3, ready: 3, not_ready: 0, held: 0, failed: 0, state: 'done', created: NOW(), ...o });
async function band(page: Page, d: Demo, failAfterFirst = false) {
  let n = 0;
  await page.route('**/api/v1/clusters/upgrade/leadership-away*', async (route) => {
    if (failAfterFirst && n++ > 0) return route.abort();
    const r = await route.fetch();
    const j = await r.json();
    j.demotions = [...(j.demotions ?? []), d];
    j.leaders = { ...j.leaders, '3': 2 };
    await route.fulfill({ response: r, json: j });
  });
  await page.goto('/c/upgrade/b/3?tab=restarts');
  await expect(page.getByTestId('leadership-away-9001')).toBeVisible({ timeout: 60_000 });
}

test.describe('la bande des leaders retirés', () => {
  test.beforeEach(() => test.setTimeout(90_000));

  test('« give back what is ready » is the whole work: the grids are neither read nor drawn', async ({ page }) => {
    await login(page);
    const undoable: string[] = [];
    const plans: string[] = [];
    page.on('request', (q) => {
      if (/\/moves\/9001\/undoable/.test(q.url())) undoable.push(q.url());
      if (/actions\/plan/.test(q.url())) plans.push(q.postData() ?? '');
    });
    await band(page, demo({}));
    await page.getByTestId('leadership-away-back-ready').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await expect.poll(() => plans.some((b) => b.includes('"ready_only":true'))).toBe(true);
    await expect(page.getByTestId('undo-count')).toHaveCount(0);
    await expect(page.getByTestId('undo-none')).toHaveCount(0);
    expect(undoable).toEqual([]);
  });

  test('nothing is ready: it is said, and no button gives back what is not', async ({ page }) => {
    await login(page);
    await band(page, demo({ ready: 0, not_ready: 2, held: 2 }));
    // The reason is in the bubble of the way back, which stays in place, shut.
    await expect(page.getByTestId('leadership-away-back')).toHaveAttribute('title', /Rien n.est prêt/);
    await expect(page.getByTestId('leadership-away-back')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('leadership-away-back-ready')).toHaveCount(0);
  });

  test('« resume » is for a paused work only', async ({ page }) => {
    await login(page);
    await band(page, demo({ state: 'running' }));
    await expect(page.getByTestId('leadership-away-resume')).toHaveCount(0);
    // The third step keeps its way back in place: shut while the removal works.
    await expect(page.getByTestId('leadership-away-back')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('leadership-away-back-ready')).toHaveCount(0);
  });

  test('a paused work offers « resume »', async ({ page }) => {
    await login(page);
    await band(page, demo({ state: 'paused' }));
    await expect(page.getByTestId('leadership-away-resume')).toHaveCount(1);
  });

  test('a reading that fails gives no gesture and no count', async ({ page }) => {
    await login(page);
    await band(page, demo({}), true);
    await expect(page.getByTestId('leadership-away-failed')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('leadership-away-9001')).toHaveCount(0);
    await expect(page.getByTestId('leadership-away-back')).toHaveAttribute('aria-disabled', 'true');
    await expect(page.getByTestId('leadership-away-back-ready')).toHaveCount(0);
  });
});

test.describe('un retrait de leaders porte son nom', () => {
  test.beforeEach(() => test.setTimeout(240_000));

  test('in the list of approvals', async ({ page }) => {
    await login(page);
    await page.route(/\/api\/v1\/clusters\/upgrade\/approvals\?/, async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      const item = { id: 9001, cluster: 'upgrade', kind: 'placement.leaders', target: 'upgrade', destructive: false, author: 'someone', state: 'pending', created: NOW(), expires: NOW() + 3_600_000, can_decide: false, away: [3] };
      await route.fulfill({ response: r, json: { ...j, items: [item, ...(j.items ?? [])] } });
    });
    await page.goto('/c/upgrade/approvals?as=table');
    const row = page.locator('tr', { hasText: 'Retirer les leaders de brokers' });
    await expect(row).toHaveCount(1, { timeout: 60_000 });
    await expect(page.getByText('Élire les leaders préférés')).toHaveCount(0);
  });

  test('in the list of jobs', async ({ page }) => {
    await login(page);
    await page.route(/\/api\/v1\/clusters\/upgrade\/moves(\?.*)?$/, async (route) => {
      const r = await route.fetch();
      const j = await r.json();
      const job = { id: 9001, cluster: 'upgrade', kind: 'placement.leaders', target: 'upgrade', actor: 'someone', state: 'done', rate: 0, brokers: [], created: NOW() - 60_000, updated: NOW(), ended: NOW(), counts: {}, bytes: {}, per_broker: 5, request: { away: [3] } };
      await route.fulfill({ response: r, json: { ...j, items: [job, ...(j.items ?? [])] } });
    });
    // The page opens the first job of the list: its detail is the job completed here, as the list gave it.
    await page.route(/\/api\/v1\/clusters\/upgrade\/moves\/9001(\?.*)?$/, async (route) => {
      await route.fulfill({ json: { job: { id: 9001, cluster: 'upgrade', kind: 'placement.leaders', target: 'upgrade', actor: 'someone', state: 'done', rate: 0, brokers: [], created: NOW() - 60_000, updated: NOW(), ended: NOW(), counts: {}, bytes: {}, per_broker: 5, request: { away: [3] } }, items: [] } });
    });
    await page.goto('/c/upgrade/moves');
    await tableView(page, 'moves');
    await expect(page.getByTestId('move-row-9001')).toContainText('Retrait des leaders des brokers 3', { timeout: 60_000 });
    await expect(page.getByText('Retrait des leaders des brokers 3').first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByText('Équilibrage des leaders de upgrade')).toHaveCount(0);
  });
});
