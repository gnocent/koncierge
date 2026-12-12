import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Review of the lot E4, web points 15, 17 and 3: the sentence and the barrels of the card, "252 Gio, n copies", the verdict silent, the
// fold button of the drawing. The real answers of the preset streams33 are completed by `page.route` where the preset has no such case.

const API = '/api/v1/clusters/streams33/streams';
const known = { known: true, items: [{ id: 'a', host: 'h' }], before: { state: 'stable', now: 1, count: 1, drop_from: 0, drop_to: 0, hole_ms: 0, red: false } };

test('the card says the lag rises by the judgement of the pass, "nothing to report" only when everything is judged, barrels at one scale', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await page.route(new RegExp(`${API}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const b = await res.json();
    const mk = (i: number, rising: boolean | null) => ({ ...b.items[0], name: `case-${i}`, instances: known, checks: [], lag_rising: rising, lag: 0, lag_known: true, anomalies: [], stores: 3, kept_total: 10, store_sizes: [{ bytes: 100 }, { bytes: 25 }, { bytes: null }] });
    b.items = [mk(0, true), mk(1, false), mk(2, null)];
    await route.fulfill({ response: res, json: b });
  });
  await page.goto('/c/streams33/streams');
  const card = (n: number) => page.locator(`[data-testid="stream-row"][data-app="case-${n}"]`);
  await expect(card(0).getByTestId('stream-say')).toHaveText('Le retard monte.', { timeout: 120000 });
  await expect(card(0)).toHaveAttribute('data-tone', 'warn');
  await expect(card(1).getByTestId('stream-say')).toHaveText('Rien à signaler.');
  await expect(card(2).getByTestId('stream-say')).toHaveCount(0);
  const fills = card(1).getByTestId('stream-mini-barrel');
  await expect(fills.nth(0)).toHaveAttribute('data-fill', '1.00');
  await expect(fills.nth(1)).toHaveAttribute('data-fill', '0.25');
  await expect(fills.nth(2)).toHaveAttribute('data-fill', '');
});

test('the state says its copies, a restoration without message says why it is not retained, the opened drawing folds back', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const list = await (await page.request.get(API)).json();
  const name: string = list.items[0].name;
  await page.route(new RegExp(`${API}/${encodeURIComponent(name)}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const b = await res.json();
    const inst = b.instances.items[0];
    const GIB = 1024 ** 3;
    b.kept_state = { ...b.kept_state, complete: true, all_approx: false, total: 84 * GIB, copies_min: 3, copies_max: 3, by_instance: [{ id: inst.id, host: inst.host, floor: GIB, ceil: GIB }] };
    b.estimates = [{ id: inst.id, host: inst.host, known: false, reason: 'no_restore', range: false, others: [], excluded: { silent: 1 } }];
    b.restores = [{ receiver: inst.id, from: b.at - 3600000, bytes: 1, partitions: 1, verdict: 'silent' }];
    b.sources = Array.from({ length: 9 }, (_, i) => ({ ...b.sources[0], topic: `topic-${i}` }));
    await route.fulfill({ response: res, json: b });
  });
  await page.goto(`/c/streams33/streams/${encodeURIComponent(name)}?view=members`);
  await expect(page.getByTestId('stream-state-disks')).toContainText('252', { timeout: 120000 });
  await expect(page.getByTestId('stream-state-disks')).toContainText('3 copies');
  await expect(page.getByTestId('stream-skipped-one')).toContainText('aucun message à lire pendant la reprise');
  // The drawing is in the summary pane, the state in the members pane: one reading each, the same mocked answer.
  await page.goto(`/c/streams33/streams/${encodeURIComponent(name)}`);
  await expect(page.getByTestId('stream-fold')).toHaveCount(0);
  await page.getByTestId('stream-sources-more').click();
  await page.getByTestId('stream-fold').click();
  await expect(page.getByTestId('stream-fold')).toHaveCount(0);
  await expect(page.getByTestId('stream-sources-more')).toBeVisible();
});
