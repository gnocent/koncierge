import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// E4, second review of the screen, W9, W10, W12 a to g and the missing ceilings. The real answers of the preset streams33 are completed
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
const open = async (page: Page) => {
  await page.goto(streamUrl('streams33', APP, 'members'));
  await page.getByTestId('stream-band-toggle').click({ timeout: 120000 });
};

test('W9: the sentence of a count of before unknown says its cause, short history only when it is the cause', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  let why = 'short_history';
  await app(page, (b) => (b.instances = known(2, { ...stable, state: 'unknown', count: 0, why })));
  await open(page);
  const line = page.getByTestId('stream-no-habit');
  await expect(line).toHaveText('2 instances. Moins de 24 h d’historique : Koncierge ne dit pas combien il y en a d’habitude.', { timeout: 120000 });
  for (const [w, text] of [
    ['too_many', /^2 instances\. Le consumer group a changé plus souvent que l’historique ne le garde/],
    ['unreadable', /^2 instances\. Le dernier relevé des membres est refusé ou manque/],
    ['unknown', /^2 instances\. Aucun relevé des membres exploitable/],
  ] as const) {
    why = w;
    await page.reload();
    await page.getByTestId('stream-band-toggle').click({ timeout: 120000 });
    await expect(line).toHaveText(text, { timeout: 120000 });
    await expect(line).not.toContainText('24 h');
  }
});

test('W10: an application without store says nothing to restore, with no state of 0 and no estimate', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.stores = [];
    b.kept_state = { complete: true, all_approx: false, total: 0, copies_min: 1, copies_max: 1, stores: [], by_instance: null };
    b.estimates = [];
    b.instances = known(2);
  });
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-restore-none')).toContainText('Aucun changelog : rien à restaurer.', { timeout: 120000 });
  await expect(page.getByTestId('stream-state-total')).toHaveCount(0);
  await expect(page.getByTestId('stream-estimates')).toHaveCount(0);
});

test('W10: at a past date the duration is not judged', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => (b.instances = { ...known(2), past: true }));
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-rest-past')).toContainText('Non jugé à une date passée', { timeout: 120000 });
  await expect(page.getByTestId('stream-estimate')).toHaveCount(0);
});

test('W12 a, b, c: a stopped application is 0 / 2 in the table, the card says the drop with its hour and the rise, the stop with its date, and + 2 past 3 steps', async ({ page }) => {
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
  const card = (n: string) => page.locator(`[data-testid="stream-row"][data-app="${n}"]`);
  await page.goto('/c/streams33/streams');
  await expect(card('drop').getByTestId('stream-say')).toHaveText(/^2 instances, 3 avant \S+.* ; le retard monte\.$/, { timeout: 120000 });
  await expect(card('stop').getByTestId('stream-say')).toHaveText(/^Arrêtée depuis le \S+ : aucune instance, 2 avant\.$/);
  await expect(card('bare').getByTestId('stream-say')).toHaveText('Arrêtée : aucune instance.');
  await expect(card('big').getByTestId('stream-mini')).toContainText('+ 2');
  await expect(card('big').getByTestId('stream-mini')).not.toContainText('≥');
  await page.goto('/c/streams33/streams?as=table');
  await expect(page.locator('[data-testid="stream-table-row"][data-app="stop"]').getByTestId('stream-table-inst')).toHaveText('0 / 2', { timeout: 120000 });
});

test('W12 d: the band says the count since the date of the drop, then the count of before', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => (b.instances = known(2, { ...stable, state: 'dropped', count: 3, drop_from: Date.UTC(2026, 10, 21, 10, 0), drop_to: Date.UTC(2026, 10, 21, 10, 0), red: true })));
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-band-count')).toHaveText(/^2 instances depuis le \d\d\/\d\d(\/\d{4})?, 3 avant\.$/, { timeout: 120000 });
});

test('W12 e, f: the counted blocks of the state and of the restorations open on click, in the singular and the plural', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  let n = 5;
  let r = 7;
  await app(page, (b) => {
    const st = Array.from({ length: n }, (_, i) => ({ name: `s${i}`, changelog: `${APP}-s${i}-changelog`, bytes: 1e6 * (i + 1), approx: false, subtopology: 0 }));
    b.kept_state = { complete: true, all_approx: false, total: 1e7, copies_min: 1, copies_max: 1, stores: st, by_instance: null };
    b.instances = known(2);
    b.restores = Array.from({ length: r }, (_, i) => ({ receiver: 'a0@h0', from: b.at - (i + 1) * 3600_000, bytes: 1, partitions: 1, verdict: 'short' }));
  });
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-state-store')).toHaveCount(4, { timeout: 120000 });
  await expect(page.getByTestId('stream-state-more')).toHaveText('+ 1 autre store ▾');
  await expect(page.getByTestId('stream-skipped-one')).toHaveCount(6);
  await expect(page.getByTestId('stream-skipped-more')).toHaveText('+ 1 autre reprise ▾');
  await page.getByTestId('stream-state-more').click();
  await page.getByTestId('stream-skipped-more').click();
  await expect(page.getByTestId('stream-state-store')).toHaveCount(5);
  await expect(page.getByTestId('stream-skipped-one')).toHaveCount(7);
  n = 6;
  r = 9;
  await page.reload();
  await expect(page.getByTestId('stream-state-more')).toHaveText('+ 2 autres stores ▾', { timeout: 120000 });
  await expect(page.getByTestId('stream-skipped-more')).toHaveText('+ 3 autres reprises ▾');
});

test('W12 f: more than 12 instances are silhouettes and a count, the groups say machine in the singular', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  let ins: object = known(13);
  await app(page, (b) => (b.instances = ins));
  await open(page);
  await expect(page.getByTestId('stream-silhouette')).toHaveCount(8, { timeout: 120000 });
  await expect(page.getByTestId('stream-sil-more')).toHaveText('… 5 autres');
  await expect(page.getByTestId('stream-instance')).toHaveCount(0);
  await expect(page.getByTestId('stream-group-line')).toHaveText('13 machines à 3 à 5 partitions');
  ins = known(9, { ...stable, state: 'dropped', count: 13, drop_from: 0, drop_to: 0, red: true });
  await page.reload();
  await page.getByTestId('stream-band-toggle').click({ timeout: 120000 });
  await expect(page.getByTestId('stream-sil-more')).toHaveText('… 1 autre', { timeout: 120000 });
  await expect(page.getByTestId('stream-silhouette-absent')).toHaveCount(3);
  ins = known(1, { ...stable, state: 'dropped', count: 14, drop_from: 0, drop_to: 0, red: true }, () => 3);
  await page.reload();
  await page.getByTestId('stream-band-toggle').click({ timeout: 120000 });
  await expect(page.getByTestId('stream-silhouettes')).toHaveAttribute('aria-label', '1 machine présente, 13 absentes', { timeout: 120000 });
  await expect(page.getByTestId('stream-group-line')).toHaveText('1 machine à 3 partitions');
});

test('W12 g: the button of the gesture says the number of copies the server proposes', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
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
    await r.continue();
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

test('the ceiling of four stores by step: 14 stores are four drawn and a block that opens on click', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.kept_state = { complete: true, all_approx: false, total: 1e8, copies_min: 1, copies_max: 1, stores: Array.from({ length: 14 }, (_, i) => ({ name: `s${i}`, changelog: `c${i}`, bytes: 1e6, approx: false, subtopology: i % 2 })), by_instance: null };
    b.instances = known(2);
  });
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-state-store')).toHaveCount(8, { timeout: 120000 });
  await expect(page.getByTestId('stream-state-more')).toHaveText('+ 6 autres stores ▾');
  await page.getByTestId('stream-state-more').click();
  await expect(page.getByTestId('stream-state-store')).toHaveCount(14);
});

test('W10: the rates of the other retained restorations open on click, drawn beside the last one, 5 at most', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const MIB = 1048576;
  await app(page, (b) => {
    b.instances = known(2);
    const ins = b.instances.items[0];
    b.kept_state = { complete: true, all_approx: false, total: 1e9, copies_min: 1, copies_max: 1, stores: [{ name: 's0', changelog: `${APP}-s0-changelog`, bytes: 1e9, approx: false, subtopology: 0 }], by_instance: [{ id: ins.id, host: ins.host, floor: 5e8, ceil: 6e8 }] };
    b.estimates = [{ id: ins.id, host: ins.host, known: true, rate: 29 * MIB, min_ms: 18 * 60000, max_ms: 31 * 60000, range: true, others: [24, 33, 26, 30, 28, 27, 25].map((m) => m * MIB), excluded: {} }];
  });
  await page.goto(streamUrl('streams33', APP, 'members'));
  const toggle = page.getByTestId('stream-others-toggle');
  await expect(toggle).toHaveText('Les 6 reprises retenues : de 24 MiB à 33 MiB par seconde. ▾', { timeout: 120000 });
  await expect(page.getByTestId('stream-others')).toHaveCount(0);
  await toggle.click();
  const bars = page.getByTestId('stream-other-bar');
  await expect(bars).toHaveCount(6);
  await expect(bars.first()).toHaveAttribute('data-last', 'true');
  await expect(bars.first()).toHaveAttribute('data-rate', String(29 * MIB));
  await expect(bars.nth(1)).toHaveAttribute('data-rate', String(24 * MIB));
  const widths = await bars.evaluateAll((els) => els.map((e) => Number(e.getAttribute('width'))));
  expect(widths[2]).toBeGreaterThan(widths[1]);
  await toggle.click();
  await expect(page.getByTestId('stream-others')).toHaveCount(0);
});
