import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Review of the lot E4, web point 17: the card of figure 1a. The list of streams33 is completed by `page.route` for the cases the preset
// does not have (a stopped application, a stable one that lost a machine).

const API = '/api/v1/clusters/streams33/streams';

test('a stopped application says so, with 0 / n, a red edge, and comes before the stable ones', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  await page.route(new RegExp(`${API}(\\?.*)?$`), async (route) => {
    const res = await route.fetch();
    const b = await res.json();
    const base = b.items[0];
    b.items = b.items.map((it: any, i: number) => ({ ...it, state: 'Stable', lag: 1000 + i, lag_known: true, instances: it.instances && { ...it.instances, before: { ...it.instances.before, red: false } }, checks: [] }));
    b.items.push({
      ...base,
      name: 'zzz-arretee',
      state: 'Stable',
      lag: 0,
      checks: [],
      sources: ['a', 'b', 'c'],
      instances: { known: true, items: [], before: { state: 'absent', now: 0, count: 2, drop_from: 0, drop_to: 0, red: true } },
    });
    b.items.push({ ...base, name: 'zzz-copie', state: 'Stable', lag: 0, instances: { known: true, items: [{ id: 'x', host: 'h' }], before: { state: 'steady', now: 1, count: 1, drop_from: 0, drop_to: 0, red: false } }, checks: [{ check: 'one_copy', topic: 'x-changelog', gesture: false }] });
    await route.fulfill({ response: res, json: b });
  });
  await page.goto('/c/streams33/streams');
  const card = page.locator('[data-testid="stream-row"][data-app="zzz-arretee"]');
  await expect(card).toBeVisible({ timeout: 120000 });
  await expect(card.getByTestId('stream-count')).toHaveText('0 / 2');
  await expect(card.getByTestId('stream-say')).toContainText('Arrêtée');
  await expect(card).toHaveAttribute('data-tone', 'bad');
  await expect(card.getByTestId('stream-sources')).toContainText('3 topics lus');
  await expect(page.getByTestId('stream-row').first()).toHaveAttribute('data-app', 'zzz-arretee');
  const copie = page.locator('[data-testid="stream-row"][data-app="zzz-copie"]');
  await expect(copie).toHaveAttribute('data-tone', 'warn');
  await expect(copie.getByTestId('stream-say')).toContainText('qu’une copie');
});
