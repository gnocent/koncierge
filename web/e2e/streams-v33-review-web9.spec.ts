import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// E4, second review of the screen, W10, W12 a to g and the missing ceilings. The real answers of the preset streams33 are completed
// by `page.route` with the shape of the server.

const API = '/api/v1/clusters/streams33/streams';
const APP = 'orders-enricher';
const stable = { state: 'stable', now: 1, count: 1, drop_from: 0, drop_to: 0, hole_ms: 0, red: false };
const one = (i: number, partitions = 3) => ({ id: `a${i}`, host: `h${i}`, no_suffix: false, at_least: false, partitions, threads: [], assigned: [], received: null });
const known = (n: number, before: object = stable, partitions = (i: number) => 3 + (i % 3)) => ({ known: true, past: false, items: Array.from({ length: n }, (_, i) => one(i, partitions(i))), before, carried: null });

const app = (page: Page, change: (b: any) => void) =>
  page.route(new RegExp(`${API}/${APP}(\\?.*)?$`), async (r) => {
    const res = await r.fetch();
    const b = await res.json();
    change(b);
    await r.fulfill({ response: res, json: b });
  });
const list = (page: Page, change: (b: any) => void) =>
  page.route(new RegExp(`${API}(\\?.*)?$`), async (r) => {
    const res = await r.fetch();
    const b = await res.json();
    change(b);
    await r.fulfill({ response: res, json: b });
  });

test('W10: an application without store says nothing to restore, with no estimate', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.stores = [];
    b.kept_state = { complete: true, all_approx: false, total: 0, copies_min: 1, copies_max: 1, stores: [], by_instance: null };
    b.estimates = [];
    b.instances = known(2);
  });
  await page.goto(streamUrl('streams33', APP, 'members', { by: 'state' }));
  await expect(page.getByTestId('stream-kept')).toContainText('aucun état gardé, rien à reprendre', { timeout: 120000 });
  await expect(page.getByTestId('stream-ind-restore')).toHaveCount(0);
});

test('W10: at a past date the duration is not told', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const live = await (await page.request.get(API)).json();
  await page.goto(streamUrl('streams33', APP, 'members', { at: String(live.at - 2 * 60_000) }));
  await expect(page.getByTestId('stream-ind-instances')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-ind-restore')).toHaveCount(0);
});

test('W12 a, b, c: a stopped application is 0 / 2 in the table', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await list(page, (b) => {
    const mk = (n: string, c: any) => ({ ...b.items[0], name: n, checks: [], anomalies: [], lag_rising: false, lag: 0, lag_known: true, members: 1, ...c });
    b.items = [
      mk('drop', { instances: known(2, { ...stable, state: 'dropped', count: 3, drop_from: Date.UTC(2026, 10, 25, 14, 2), drop_to: Date.UTC(2026, 10, 25, 14, 2), red: true }), lag_rising: true }),
      mk('stop', { members: 0, instances: { ...known(0), items: [], before: { ...stable, state: 'absent', count: 2, drop_from: Date.UTC(2026, 10, 25, 8, 0), drop_to: Date.UTC(2026, 10, 25, 8, 0), red: true } } }),
      mk('bare', { members: 0, instances: { ...known(0), items: [], before: { ...stable, state: 'absent', count: 0 } } }),
      mk('big', { instances: known(2), subtopologies: 5 }),
    ];
  });
  await page.goto('/c/streams33/streams?as=table');
  await expect(page.locator('[data-testid="stream-table-row"][data-app="stop"]').getByTestId('stream-table-inst')).toHaveText(/^0\s+sur 2$/, { timeout: 120000 });
});

test('W12 d: after a drop the figure says the count, then the count of before', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.findings = [];
    b.instances = known(2, { ...stable, state: 'dropped', count: 3, drop_from: Date.UTC(2026, 10, 21, 10, 0), drop_to: Date.UTC(2026, 10, 21, 10, 0), red: true });
  });
  await page.goto(streamUrl('streams33', APP, 'members'));
  const figure = page.getByTestId('stream-ind-instances');
  await expect(figure).toContainText('2 instances', { timeout: 120000 });
  await expect(figure).toContainText('3 avant');
});

test('W12 e: every store is drawn, and an instance counts its restorations and says the last five', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  let n = 6;
  await app(page, (b) => {
    const st = Array.from({ length: n }, (_, i) => ({ name: `s${i}`, changelog: `${APP}-s${i}-changelog`, bytes: 1e6 * (i + 1), approx: false, subtopology: i % 2, copies: 1 }));
    b.stores = st.map((s) => ({ name: s.name, changelog: s.changelog, subtopology: s.subtopology, approx: false }));
    b.kept_state = { complete: true, all_approx: false, total: 1e8, copies_min: 1, copies_max: 1, stores: st, by_instance: null };
    b.instances = known(2);
    b.restores = Array.from({ length: 9 }, (_, i) => ({ receiver: 'a0@h0', from: b.at - (i + 1) * 3600_000, bytes: 1, partitions: 1, verdict: 'short' }));
  });
  const url = streamUrl('streams33', APP, 'members', { by: 'state', lu: 'instance:a0' });
  await page.goto(url);
  await expect(page.getByTestId('stream-kept-store')).toHaveCount(6, { timeout: 120000 });
  const panel = page.getByTestId('stream-node-panel');
  await expect(panel).toContainText(/Reprises vues\s*9/);
  await expect(panel.getByText('moins de 2 minutes')).toHaveCount(5);
  n = 14;
  await page.reload();
  await expect(page.getByTestId('stream-kept-store')).toHaveCount(14, { timeout: 120000 });
});

test('W12 g: the button of the gesture says the number of copies the server proposes', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.findings = [];
    for (const c of b.checks ?? []) if (c.check === 'one_copy') c.copies = 2;
  });
  await page.goto(streamUrl('streams33', APP, 'activity'));
  await expect(page.getByTestId('stream-check-prepare').first()).toContainText('Préparer 2 copies', { timeout: 120000 });
});

test('the remedies of the one copy are read once, not at each poll', async ({ page }) => {
  test.setTimeout(240_000);
  await page.clock.install();
  await login(page);
  let polls = 0;
  let remedies = 0;
  await page.route(new RegExp(`${API}/${APP}(\\?.*)?$`), async (r) => {
    polls++;
    // Nothing behind: the store on one copy is the object the column opens on.
    const res = await r.fetch();
    await r.fulfill({ response: res, json: { ...(await res.json()), findings: [] } });
  });
  await page.route(/\/clusters\/streams33\/remedies/, async (r) => {
    remedies++;
    await r.continue();
  });
  await page.goto(streamUrl('streams33', APP, 'activity'));
  await expect(page.getByTestId('stream-check-prepare').first()).toBeVisible({ timeout: 120000 });
  const p0 = polls;
  expect(remedies).toBe(1);
  await page.clock.runFor(10 * 60_000);
  await expect.poll(() => polls, { timeout: 60000 }).toBeGreaterThan(p0);
  expect(remedies).toBe(1);
  // A reading still under way when the page closes would fail the test after its end.
  await page.unrouteAll({ behavior: 'ignoreErrors' });
});

test('the ceilings of the life: six lines, the others counted in a block that opens', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.changes = null;
    b.lives = Array.from({ length: 8 }, (_, i) => ({ topic: `${APP}-t${i}`, repartition: false, status: 'silent', last_write: b.at - (i + 2) * 86400_000, appeared: b.at - 14 * 86400_000 }));
  });
  await page.goto(streamUrl('streams33', APP, 'activity'));
  await expect(page.getByTestId('stream-life-topic')).toHaveCount(6, { timeout: 120000 });
  await expect(page.getByTestId('stream-life-more')).toContainText('2 autres');
  await page.getByTestId('stream-life-more').click();
  await expect(page.getByTestId('stream-life-topic')).toHaveCount(8);
});

test('W10: the span of the rates of the retained restorations is said with the instance, the last one and 5 others at most', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const MIB = 1048576;
  await app(page, (b) => {
    b.instances = known(2);
    const ins = b.instances.items[0];
    b.estimates = [{ id: ins.id, host: ins.host, known: true, rate: 29 * MIB, min_ms: 18 * 60000, max_ms: 31 * 60000, range: true, others: [24, 33, 26, 30, 28, 99, 1].map((m) => m * MIB), excluded: {} }];
  });
  await page.goto(streamUrl('streams33', APP, 'members', { lu: 'instance:a0' }));
  await expect(page.getByTestId('stream-node-panel')).toContainText('de 24 Mio à 33 Mio par seconde', { timeout: 120000 });
});
