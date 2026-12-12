import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// E4, second review of the screen, W1 to W8. The real answers of the preset streams33 are completed by `page.route` with the shape of the server.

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

test('W1: a curve ending at H:25 keeps the rise of the server; a window is never rejudged on its own', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    const end = Math.floor(b.at / 3600_000) * 3600_000 + 25 * MIN;
    for (const l of b.lags) {
      l.known = true;
      l.now_known = true;
      l.rising = true;
      l.first = 1000;
      l.now = 9000;
      l.points = [0, 1, 2, 3].map((i) => ({ at: end - (3 - i) * 3600_000, lag: [1000, 2000, 4000, 9000][i] }));
    }
  });
  await page.goto(streamUrl('streams33', APP, 'summary', { win: '6h' }));
  const curve = page.getByTestId('stream-curve').first();
  await expect(curve).toHaveAttribute('data-rising', 'true', { timeout: 120000 });
  await expect(curve).toContainText(/1\D000 → 9\D000 en 3 h$/);
  await page.goto(streamUrl('streams33', APP, 'members', { win: '6h' }));
  await expect(page.getByTestId('stream-band-rising').first()).toBeVisible();
});

test('W2: now_known false says "now" unknown and never a rise', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    for (const l of b.lags) {
      l.known = true;
      l.now_known = false;
      l.rising = true;
      l.first = 1000;
      l.now = 9000;
      l.points = [0, 1, 2].map((i) => ({ at: b.at - (2 - i) * 3600_000, lag: [1000, 4000, 9000][i] }));
    }
  });
  await page.goto(streamUrl('streams33', APP, 'summary'));
  const curve = page.getByTestId('stream-curve').first();
  await expect(curve).toContainText('maintenant inconnu', { timeout: 120000 });
  await expect(curve).toHaveAttribute('data-rising', 'false');
  await expect(curve).not.toContainText('9');
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-band-count')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-band-rising')).toHaveCount(0);
});

test('W3: "Rien à signaler" needs a stable group, no anomaly, no lag tone, a judged rise', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await list(page, (b) => {
    const mk = (n: string, c: any) => ({ ...b.items[0], name: n, instances: known, checks: [], anomalies: [], lag_rising: false, lag: 0, lag_known: true, members: 1, ...c });
    b.items = [
      mk('ok', {}),
      mk('dropped', { instances: { ...known, before: { ...stable, state: 'dropped', count: 2, drop_from: 1 } } }),
      mk('anom', { anomalies: [{ topic: 'x', group: 'g', lag: 1 }] }),
      mk('late', { lag: 5000 }),
    ];
  });
  await page.goto('/c/streams33/streams');
  const say = (n: string) => page.locator(`[data-testid="stream-row"][data-app="${n}"]`).getByTestId('stream-say');
  await expect(say('ok')).toHaveText('Rien à signaler.', { timeout: 120000 });
  await expect(say('dropped')).toHaveText(/^1 instance, 2 avant/);
  await expect(say('dropped')).not.toContainText('Rien à signaler');
  for (const n of ['anom', 'late']) await expect(say(n)).toHaveCount(0);
});

test('W5: the receiver of a restoration is ID@Host, named like the machines banner', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    const inst = { ...known.items[0], id: 'orders-1', host: '10.0.0.7', no_suffix: false };
    b.instances = { ...known, items: [inst] };
    b.kept_state = { complete: true, all_approx: false, total: 1e9, copies_min: 1, copies_max: 1, stores: b.kept_state?.stores ?? [], by_instance: [{ id: inst.id, host: inst.host, floor: 5e8, ceil: 5e8 }] };
    b.estimates = [{ id: inst.id, host: inst.host, known: true, rate: 1e6, min_ms: 10 * MIN, max_ms: 10 * MIN, range: false, others: [], excluded: {} }];
    b.restores = [{ receiver: `${inst.id}@${inst.host}`, from: b.at - 3600_000, bytes: 1, partitions: 1, verdict: 'short' }];
  });
  await page.goto(streamUrl('streams33', APP, 'members'));
  await expect(page.getByTestId('stream-skipped-one')).toContainText('instance 1', { timeout: 120000 });
  await expect(page.getByTestId('stream-skipped-one')).not.toContainText('@');
  await expect(page.getByTestId('stream-estimate-share')).toBeVisible();
});

test('W6: judgments of a pass older than 20 min are dated, with no "Rien à signaler" and no "Arrêtée"', async ({ page }) => {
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
  await expect(page.getByTestId('stream-say')).toHaveCount(0);
  await page.goto(streamUrl('streams33', APP, 'summary'));
  await expect(page.getByTestId('stream-pass-old')).toContainText('Ces jugements datent de', { timeout: 120000 });
  await expect(page.getByTestId('stream-stopped')).toHaveCount(0);
});

test('W7: a stop is told only where the members are known', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    b.members = 0;
    delete b.instances;
  });
  await page.goto(streamUrl('streams33', APP, 'summary'));
  await expect(page.getByTestId('stream-name')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-stopped')).toHaveCount(0);
});

test('W4: quiet topics are those whose exact last write is within 30 min of the change; none without a change', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await app(page, (b) => {
    const at = b.at - 2 * 86400_000;
    b.changes = [{ at, lo: at - 10 * MIN, appeared: ['a'], disappeared: [] }];
    const mk = (topic: string, c: any) => ({ topic, repartition: false, status: 'silent', appeared: at - 86400_000, ...c });
    b.lives = [
      mk('t-near', { last_write: at - 20 * MIN }),
      mk('t-near2', { last_write: at - 5 * MIN }),
      mk('t-far', { last_write: at - 5 * 3600_000 }),
      mk('t-open', { open_since: at - 5 * MIN }),
      mk('t-unk', { status: 'unknown' }),
      mk('t-live', { status: 'live', last_write: b.at }),
    ];
  });
  await page.goto(streamUrl('streams33', APP, 'activity'));
  await expect(page.getByTestId('stream-life-say')).toContainText(/, 2 sans écriture depuis\.$/, { timeout: 120000 });
});
