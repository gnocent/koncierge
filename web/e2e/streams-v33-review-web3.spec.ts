import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Review of the lot E4, web points 15, 20 and 23, and the short axis of the life: the real answer of the preset streams33 is taken and
// completed by `page.route` where the preset has no such case (a stale reading, an orphan with a long name, a restoration not retained).
// The age of a reading is the date of the server's own answer (`now_ms`), never the clock of the browser.

const API = '/api/v1/clusters/streams33/streams';

async function app(page: import('@playwright/test').Page, want: (a: any) => boolean) {
  const list = await (await page.request.get(API)).json();
  for (const it of list.items) {
    const a = await (await page.request.get(`${API}/${encodeURIComponent(it.name)}`)).json();
    if (want(a)) return a;
  }
  throw new Error('no application of the preset has what the case needs');
}

test('the reading of an application older than the date of the server says its age; the same one fresh says nothing', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const a = await app(page, () => true);
  await page.goto(`/c/streams33/streams/${encodeURIComponent(a.name)}?view=members`);
  await expect(page.getByTestId('stream-presence')).toBeAttached({ timeout: 120000 });
  await expect(page.getByTestId('streams-state-stale')).toHaveCount(0);
  await page.route(new RegExp(`${API}/${encodeURIComponent(a.name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.live = true;
    body.at = body.now_ms - 13 * 60_000;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(`/c/streams33/streams/${encodeURIComponent(a.name)}?view=members`);
  await expect(page.getByTestId('streams-state-stale')).toContainText(/le cluster ne répond plus depuis 1[34] min/, { timeout: 60000 });
});

test('an axis shorter than the period folds what was not collected', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const a = await app(page, (x) => (x.lives ?? []).length > 0);
  await page.route(new RegExp(`${API}/${encodeURIComponent(a.name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.history_start = body.at - 3 * 86400000 - 4 * 3600000;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(`/c/streams33/streams/${encodeURIComponent(a.name)}?view=activity`);
  await expect(page.getByTestId('stream-life')).toContainText('collecté', { timeout: 60000 });
});

test('the restorations of an instance are told with their reason and their date, the retained one too', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const a = await app(page, (x) => (x.instances?.items ?? []).length > 0);
  const inst = a.instances.items[0];
  await page.route(new RegExp(`${API}/${encodeURIComponent(a.name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const receiver = `${inst.id}@${inst.host}`;
    body.restores = [
      { receiver, from: body.at - 3 * 3600000, bytes: 10, partitions: 1, verdict: 'kept' },
      { receiver, from: body.at - 2 * 3600000, bytes: 10, partitions: 1, verdict: 'short' },
      { receiver, from: body.at - 3600000, bytes: 10, partitions: 1, verdict: 'redeploy' },
    ];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(streamUrl('streams33', a.name, 'members', { lu: `instance:${inst.id}` }));
  const panel = page.getByTestId('stream-node-panel');
  await expect(panel).toContainText('la moitié des instances ont changé en 10 minutes', { timeout: 60000 });
  await expect(panel).toContainText('moins de 2 minutes');
  await expect(panel).toContainText('retenue');
});

test('an orphan with a very long name is wrapped whole in its box, not cut', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const long = `promo-${'KSTREAM-AGGREGATE-STATE-STORE-0000000004-'.repeat(3)}changelog`;
  await page.route(new RegExp(`${API}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.orphans = { judged: true, reason: null, history_days: 12, items: [{ topic: long, app: '', repartition: false, last_write: 0, abandoned: false, partitions: 12, bytes: 31 * 2 ** 30 }] };
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/streams33/streams?lu=orphans');
  const name = page.getByTestId('streams-orphan-topic').first();
  await expect(name).toBeVisible({ timeout: 120000 });
  // The whole name is inside the box: its right edge does not pass the box's, and it takes several lines.
  const fits = await page.getByTestId('streams-orphan').evaluate((box) => {
    const b = box.querySelector('a')!.getBoundingClientRect();
    const r = box.getBoundingClientRect();
    return { inside: b.right <= r.right + 1 && b.bottom <= r.bottom + 1, lines: b.height };
  });
  expect(fits.inside).toBe(true);
  expect(fits.lines).toBeGreaterThan(30);
});
