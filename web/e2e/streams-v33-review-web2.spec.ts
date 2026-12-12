import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// E4 review web, second round. The real answers of the preset streams33 are completed, never written whole.

const listRoute = (page: Page, change: (app: any) => void) =>
  page.route(/\/api\/v1\/clusters\/streams33\/streams(\?.*)?$/, async (r) => {
    const res = await r.fetch();
    const body = await res.json();
    change(body.items.find((i: { name: string }) => i.name === 'orders-enricher'));
    await r.fulfill({ response: res, json: body });
  });

test('point 3: one instance is said in the singular, with and without a drop', async ({ page }) => {
  await login(page);
  await listRoute(page, (a) => {
    a.instances = { known: true, items: [{ id: 'a', host: '/10.0.0.1' }], before: { state: 'steady', now: 1, count: 1, drop_from: 0, drop_to: 0, red: false } };
  });
  await page.goto('/c/streams33/streams');
  const count = page.locator('[data-testid="stream-row"][data-app="orders-enricher"]').getByTestId('stream-count');
  await expect(count).toContainText('1 instance', { timeout: 120000 });
  await expect(count).not.toContainText('1 instances');
});

// The page of an application: the real answer, completed.
const appRoute = (page: Page, change: (body: any) => void) =>
  page.route(/\/api\/v1\/clusters\/streams33\/streams\/orders-enricher(\?.*)?$/, async (r) => {
    const res = await r.fetch();
    const body = await res.json();
    change(body);
    await r.fulfill({ response: res, json: body });
  });
const DAY = 86400000;

test('point 8, 10, 11: only the topics quiet since the change are counted, the gone are told, the axis starts with the history, the link has the date', async ({ page }) => {
  await login(page);
  await appRoute(page, (b) => {
    b.history_start = b.at - 3 * DAY;
    b.changes = [{ at: b.at - DAY, lo: b.at - DAY - 60000, appeared: [], disappeared: ['x-0000000001-repartition', 'y-0000000002-repartition'] }];
    // Quiet for longer than the history of the change: not an effect of the change.
    b.lives = b.lives.map((l: any) => ({ ...l, status: 'idle', last_write: b.at - 2 * DAY - 1000 }));
  });
  await page.goto('/c/streams33/streams/orders-enricher?view=activity');
  const say = page.getByTestId('stream-life-say');
  await expect(say).toContainText('0 topic interne apparu, 0 sans écriture depuis', { timeout: 120000 });
  await expect(say).toContainText('entre');
  await expect(say).toContainText('2 topics internes disparus');
  await expect(page.getByTestId('stream-life-axis')).toBeVisible();
  await expect(page.getByTestId('stream-life-events')).toHaveAttribute('href', /[?&]at=\d+/);
  await expect(page.locator('[data-testid="stream-life"] .chg').first()).toBeAttached();
});

test('point 9: a topic of unknown last write is not said written, and a history not read says nothing of the period', async ({ page }) => {
  await login(page);
  await appRoute(page, (b) => {
    b.changes = null;
    b.lives = b.lives.map((l: any) => ({ ...l, status: 'live', last_write: 0 }));
  });
  await page.goto('/c/streams33/streams/orders-enricher?view=activity');
  await expect(page.getByTestId('stream-life-say')).toContainText('Historique des changements non lu', { timeout: 120000 });
  await expect(page.getByTestId('stream-life-say')).not.toContainText('Tous les topics internes sont écrits');
  await expect(page.getByTestId('stream-life-status').first()).toContainText('dernière écriture inconnue');
});

test('point 9: no change since the start of the history says from when', async ({ page }) => {
  await login(page);
  await appRoute(page, (b) => {
    b.history_start = b.at - 2 * DAY;
    b.changes = [];
    b.lives = b.lives.map((l: any) => ({ ...l, status: 'live', last_write: b.at - 1000 }));
  });
  await page.goto('/c/streams33/streams/orders-enricher?view=activity');
  await expect(page.getByTestId('stream-life-start')).toContainText('début de l’historique', { timeout: 120000 });
});

test('point 12: a silent coordinator is not said to be a missing right', async ({ page }) => {
  await login(page);
  await listRoute(page, (a) => {
    a.instances = { known: false, items: null, why: 'coordinator_silent', before: { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false } };
  });
  await page.goto('/c/streams33/streams');
  const lock = page.locator('[data-testid="stream-row"][data-app="orders-enricher"]').getByTestId('stream-locked');
  await expect(lock).toContainText('le coordinateur du consumer group n’a pas répondu', { timeout: 120000 });
  await expect(lock).not.toContainText('Describe');
});

test('point 12 and 14: the size unknown says why, estimates not read are not no_restore, a total is shown without stores', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await appRoute(page, (b) => {
    b.kept_state = { complete: false, all_approx: false, total: null, why: 'broker_silent', stores: b.kept_state?.stores ?? [], by_instance: null };
    b.estimates = null;
  });
  await page.goto('/c/streams33/streams/orders-enricher?view=members');
  await expect(page.getByTestId('stream-state-total')).toContainText('un broker n’a pas répondu', { timeout: 120000 });
  await expect(page.getByTestId('stream-estimate')).toHaveAttribute('data-reason', 'not_read');
  await page.unroute(/.*/);
  await appRoute(page, (b) => {
    b.kept_state = { complete: true, all_approx: false, total: 5e9, stores: [], by_instance: null };
    b.estimates = [{ id: '', host: '', known: false, reason: 'stateless', range: false, others: [], excluded: {} }];
  });
  await page.goto('/c/streams33/streams/orders-enricher?view=members');
  await expect(page.getByTestId('stream-state-total')).toContainText('GiB', { timeout: 120000 });
  await expect(page.getByTestId('stream-estimate')).toHaveAttribute('data-reason', 'stateless');
  await expect(page.getByTestId('stream-estimate')).toContainText('Aucun état à restaurer');
});
