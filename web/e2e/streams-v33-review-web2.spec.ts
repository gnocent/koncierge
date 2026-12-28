import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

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
  await page.goto('/c/streams33/streams?q=orders-enricher');
  const card = page.getByTestId('streams-cards');
  await expect(card).toContainText('1 instance', { timeout: 120000 });
  // « 1 instance » runs into « sur 1 machine » in the text of the drawing: « 1 instancesur » is not a plural.
  await expect(card).not.toContainText(/(^|\D)1 instances(?!ur)/);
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

test('point 8, 10, 11: the gone topics are told, the axis starts with the history, the link has the date', async ({ page }) => {
  await login(page);
  await appRoute(page, (b) => {
    b.history_start = b.at - 3 * DAY;
    b.changes = [{ at: b.at - DAY, lo: b.at - DAY - 60000, appeared: [], disappeared: ['x-0000000001-repartition'] }];
    b.lives = [{ topic: 'x-0000000001-repartition', repartition: true, status: 'abandoned', last_write: b.at - DAY, appeared: b.at - 14 * DAY }];
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity'));
  const life = page.getByTestId('stream-life');
  await expect(page.getByTestId('stream-life-status').first()).toContainText('laissé, plus écrit', { timeout: 120000 });
  await expect(life).toContainText('collecté');
  await expect(page.getByTestId('stream-life-events').first()).toHaveAttribute('href', /[?&]at=\d+/);
});

test('point 9: a topic of unknown last write is not said written, and a history of changes not read is said', async ({ page }) => {
  await login(page);
  await appRoute(page, (b) => {
    b.changes = null;
    b.lives = [{ topic: 'x-changelog', repartition: false, status: 'live', last_write: 0, appeared: b.at - DAY }];
  });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity'));
  await expect(page.getByTestId('stream-life')).toContainText('changements non lus', { timeout: 120000 });
  await expect(page.getByTestId('stream-life-status').first()).toHaveText('pas relevé');
});

test('point 12: a silent coordinator is not said to be a missing right', async ({ page }) => {
  await login(page);
  await listRoute(page, (a) => {
    a.instances = { known: false, items: null, why: 'coordinator_silent', before: { state: 'unknown', now: 0, count: 0, drop_from: 0, drop_to: 0, red: false } };
  });
  await page.goto('/c/streams33/streams?q=orders-enricher');
  const card = page.getByTestId('streams-cards');
  await expect(card).toContainText('le coordinateur du consumer group n’a pas répondu', { timeout: 120000 });
  await expect(card).not.toContainText('Describe');
});

test('point 12 and 14: the size unknown says why, estimates not read are not a duration, a total is shown without sized stores', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  let change = (b: any) => {
    b.kept_state = { complete: false, all_approx: false, total: null, why: 'broker_silent', stores: b.kept_state?.stores ?? [], by_instance: null };
    b.estimates = null;
  };
  await appRoute(page, (b) => change(b));
  const url = streamUrl('streams33', 'orders-enricher', 'members', { by: 'state' });
  await page.goto(url);
  const kept = page.getByTestId('stream-kept');
  await expect(kept).toContainText('un broker n’a pas répondu', { timeout: 120000 });
  await expect(page.getByTestId('stream-ind-restore')).toContainText('durée inconnue');
  change = (b) => {
    b.kept_state = { complete: true, all_approx: false, total: 5e9, stores: [], by_instance: null };
  };
  await page.goto(url);
  await expect(kept).toContainText('Gio', { timeout: 120000 });
  change = (b) => {
    b.stores = [];
    b.estimates = [];
  };
  await page.goto(url);
  await expect(kept).toContainText('aucun état gardé, rien à reprendre', { timeout: 120000 });
  await expect(page.getByTestId('stream-ind-restore')).toHaveCount(0);
});
