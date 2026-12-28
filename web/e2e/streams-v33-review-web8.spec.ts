import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// E4, second review of the screen, what the server judged and the screen says. The real answers of the preset streams33 are completed by `page.route` with the shape of the server.

const API = '/api/v1/clusters/streams33/streams';
const APP = 'orders-enricher';
const MIN = 60_000;
const stable = { state: 'stable', now: 1, count: 1, drop_from: 0, drop_to: 0, hole_ms: 0, red: false };
const known = { known: true, items: [{ id: 'a', host: 'h', no_suffix: true, at_least: false, partitions: 1, threads: [], assigned: [], received: null }], before: stable, carried: null };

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

test('W1: the rise the server judged is said in the bubble of the unread', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await list(page, (b) => {
    b.items = [{ ...b.items[0], name: APP, lag: 9000, lag_known: true, lag_rising: true }];
  });
  await page.goto('/c/streams33/streams?as=table');
  await expect(page.getByTestId('streams-table').locator('[title="le retard monte"]')).toHaveCount(1, { timeout: 120000 });
});

test('W5: a restoration under way names the machine, not ID@Host, and the instance has its part', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    const inst = { ...known.items[0], id: 'orders-1', host: '10.0.0.7', no_suffix: false };
    b.instances = { ...known, items: [inst] };
    b.kept_state = { complete: true, all_approx: false, total: 1e9, copies_min: 1, copies_max: 1, stores: b.kept_state?.stores ?? [], by_instance: [{ id: inst.id, host: inst.host, floor: 5e8, ceil: 5e8 }] };
    b.estimates = [{ id: inst.id, host: inst.host, known: true, rate: 1e6, min_ms: 10 * MIN, max_ms: 10 * MIN, range: false, others: [], excluded: {} }];
    b.restores = [{ receiver: `${inst.id}@${inst.host}`, from: b.at - 3600_000, bytes: 1, partitions: 1, verdict: 'open' }];
  });
  await page.goto(streamUrl('streams33', APP, 'members', { by: 'state' }));
  const kept = page.getByTestId('stream-kept');
  await expect(kept).toContainText('reprise en cours sur 10.0.0.7', { timeout: 120000 });
  await expect(kept).not.toContainText('@');
  await expect(kept).toContainText('10 min');
});

test('W6: judgments of a pass older than 20 min are dated, with no "Rien à signaler"', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await list(page, (b) => {
    b.live = true;
    b.now_ms = b.at;
    b.pass_at = b.at - 30 * MIN;
    const mk = (n: string, c: any) => ({ ...b.items[0], name: n, instances: known, checks: [], anomalies: [], lag_rising: false, lag: 0, lag_known: true, members: 1, ...c });
    b.items = [mk('calm', {}), mk('gone', { members: 0, instances: { ...known, items: [], before: { ...stable, state: 'absent', count: 2 } } })];
  });
  await app(page, (b) => {
    b.live = true;
    b.now_ms = b.at;
    b.pass_at = b.at - 30 * MIN;
    b.members = 0;
    b.instances = { ...known, items: [], before: { ...stable, state: 'absent', count: 2 } };
  });
  await page.goto('/c/streams33/streams');
  await expect(page.getByTestId('streams-pass-old')).toContainText('Ces jugements datent de', { timeout: 120000 });
  await expect(page.getByTestId('streams-table').or(page.getByTestId('streams-cards')).first()).not.toContainText('Rien à signaler');
  await page.goto(streamUrl('streams33', APP, 'summary'));
  await expect(page.getByTestId('stream-pass-old')).toContainText('Ces jugements datent de', { timeout: 120000 });
});

test('W7: instances not told are a dash, never none', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.members = 0;
    delete b.instances;
  });
  await page.goto(streamUrl('streams33', APP, 'summary'));
  const figure = page.getByTestId('stream-ind-instances');
  await expect(figure).toContainText('—', { timeout: 120000 });
  await expect(figure).not.toContainText('aucune instance');
});
