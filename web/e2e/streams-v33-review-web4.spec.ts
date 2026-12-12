import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Review of the lot E4, web point 15 (the restoration: under way, the axis of the durations, the names of the machines). The real answer of
// the preset streams33 is taken and completed by `page.route` where the preset has no such case (a restoration under way, a known estimate).

const API = '/api/v1/clusters/streams33/streams';

async function app(page: import('@playwright/test').Page, want: (a: any) => boolean) {
  const list = await (await page.request.get(API)).json();
  for (const it of list.items) {
    const a = await (await page.request.get(`${API}/${encodeURIComponent(it.name)}`)).json();
    if (want(a)) return a;
  }
  throw new Error('no application of the preset has what the case needs');
}

test('a restoration under way is told apart, an axis gives the durations, an instance has the name of the machines banner', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const a = await app(page, (x) => (x.instances?.items ?? []).length > 0 && (x.kept_state?.stores ?? []).length > 0);
  await page.route(new RegExp(`${API}/${encodeURIComponent(a.name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const b = await res.json();
    const inst = b.instances.items[0];
    inst.no_suffix = false;
    inst.at_least = false;
    b.kept_state = { ...b.kept_state, complete: true, all_approx: false, total: 1e9, by_instance: [{ id: inst.id, host: inst.host, floor: 5e8, ceil: 6e8 }] };
    b.estimates = [{ id: inst.id, host: inst.host, known: true, rate: 1e6, min_ms: 18 * 60000, max_ms: 31 * 60000, range: true, others: [], excluded: {} }];
    b.now_ms = b.at + 18 * 60000;
    b.restores = [
      { receiver: `${inst.id}@${inst.host}`, from: b.now_ms - 18 * 60000, bytes: 1, partitions: 1, verdict: 'open' },
      { receiver: `${inst.id}@${inst.host}`, from: b.now_ms - 3600000, bytes: 1, partitions: 1, verdict: 'short' },
    ];
    await route.fulfill({ response: res, json: b });
  });
  await page.goto(`/c/streams33/streams/${encodeURIComponent(a.name)}?view=members`);
  await expect(page.getByTestId('stream-running')).toContainText('depuis 18 min', { timeout: 120000 });
  await expect(page.getByTestId('stream-skipped-one')).toHaveCount(1);
  await expect(page.getByTestId('stream-skipped-one')).not.toContainText('en cours');
  await expect(page.getByTestId('stream-skipped-one')).toContainText('instance 1');
  await expect(page.getByTestId('stream-estimate').first()).toContainText('instance 1');
  await expect(page.getByTestId('stream-estimate-axis')).toContainText('31 min');
  await expect(page.getByTestId('stream-estimate-axis')).toContainText('0');
});
