import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Review of the lot E4, web point 15 (the restoration: under way, the durations, the names of the machines). The real answer of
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

test('a restoration under way says since when and on which machine, each instance its duration', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const a = await app(page, (x) => (x.instances?.items ?? []).length > 0 && (x.stores ?? []).length > 0);
  const inst = a.instances.items[0];
  await page.route(new RegExp(`${API}/${encodeURIComponent(a.name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const b = await res.json();
    b.kept_state = { ...b.kept_state, complete: true, all_approx: false, total: 1e9, by_instance: [{ id: inst.id, host: inst.host, floor: 5e8, ceil: 6e8 }] };
    b.estimates = [{ id: inst.id, host: inst.host, known: true, rate: 1e6, min_ms: 18 * 60000, max_ms: 31 * 60000, range: true, others: [], excluded: {} }];
    b.now_ms = b.at + 18 * 60000;
    b.restores = [
      { receiver: `${inst.id}@${inst.host}`, from: b.now_ms - 18 * 60000, bytes: 1, partitions: 1, verdict: 'open' },
      { receiver: `${inst.id}@${inst.host}`, from: b.now_ms - 3600000, bytes: 1, partitions: 1, verdict: 'short' },
    ];
    await route.fulfill({ response: res, json: b });
  });
  await page.goto(streamUrl('streams33', a.name, 'members', { by: 'state', lu: `instance:${inst.id}` }));
  const kept = page.getByTestId('stream-kept');
  await expect(kept).toContainText(`reprise en cours sur ${inst.host} depuis 18 min`, { timeout: 120000 });
  await expect(kept).toContainText('18 à 31 min');
  await expect(page.getByTestId('stream-node-panel')).toContainText('moins de 2 minutes');
});
