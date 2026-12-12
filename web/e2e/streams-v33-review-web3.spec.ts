import { test, expect } from '@playwright/test';
import { login } from './helpers';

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
  await expect(page.getByTestId('stream-life').or(page.getByTestId('stream-restore')).first()).toBeAttached({ timeout: 120000 });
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

test('an axis shorter than 15 days is titled with its real length', async ({ page }) => {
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
  await expect(page.getByTestId('stream-life-title')).toHaveText('La vie des topics internes, 3 j 4 h', { timeout: 60000 });
});

test('the restorations seen and not retained are told with their reason, the last retained one with its date', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const a = await app(page, (x) => (x.kept_state?.stores ?? []).length > 0);
  await page.route(new RegExp(`${API}/${encodeURIComponent(a.name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.restores = [
      { receiver: 'instance-a', from: body.at - 3 * 3600000, bytes: 10, partitions: 1, verdict: 'kept' },
      { receiver: 'instance-b', from: body.at - 2 * 3600000, bytes: 10, partitions: 1, verdict: 'short' },
      { receiver: 'instance-c', from: body.at - 3600000, bytes: 10, partitions: 1, verdict: 'redeploy' },
    ];
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(`/c/streams33/streams/${encodeURIComponent(a.name)}?view=members`);
  const skipped = page.getByTestId('stream-skipped-one');
  await expect(skipped).toHaveCount(2, { timeout: 60000 });
  await expect(skipped.first()).toContainText('instance-c : la moitié des instances ont changé en 10 minutes');
  await expect(skipped.last()).toContainText('instance-b : moins de 2 minutes');
  await expect(page.getByTestId('stream-lastkept')).toContainText('Dernière reprise retenue');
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
  await page.goto('/c/streams33/streams');
  const name = page.getByTestId('streams-orphan').locator('b').first();
  await expect(name).toBeVisible({ timeout: 120000 });
  // The whole name is inside the box: its right edge does not pass the box's, and it takes several lines.
  const fits = await page.getByTestId('streams-orphan').evaluate((box) => {
    const b = box.querySelector('b')!.getBoundingClientRect();
    const r = box.getBoundingClientRect();
    return { inside: b.right <= r.right + 1 && b.bottom <= r.bottom + 1, lines: b.height };
  });
  expect(fits.inside).toBe(true);
  expect(fits.lines).toBeGreaterThan(30);
});
