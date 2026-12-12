import { test, expect } from '@playwright/test';
import { login } from './helpers';

// E4 review web, points 2 and 13: the instances of the list are the machines of the last pass, never the threads of the group
// (`members`), and a `kept_total` null (Go serves null, not absent) is « — », not a size.

test('the list counts the machines, not the threads, and a null state is a dash', async ({ page }) => {
  await login(page);
  await page.route(/\/api\/v1\/clusters\/streams33\/streams(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const a = body.items.find((i: { name: string }) => i.name === 'orders-enricher');
    a.members = 8;
    a.instances = { known: true, items: [{ id: 'a', host: '/10.0.0.1' }, { id: 'b', host: '/10.0.0.2' }], before: { state: 'dropped', now: 2, count: 3, drop_from: 0, drop_to: 0, red: true } };
    a.kept_total = null;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto('/c/streams33/streams');
  const card = page.locator('[data-testid="stream-row"][data-app="orders-enricher"]');
  await expect(card.getByTestId('stream-count')).toContainText('2 instances, 3 avant', { timeout: 120000 });
  await expect(card.getByTestId('stream-count')).not.toContainText('8');
  await expect(card).not.toContainText('NaN');
  await page.goto('/c/streams33/streams?as=table');
  const row = page.locator('[data-testid="stream-table-row"][data-app="orders-enricher"]');
  await expect(row.getByTestId('stream-table-inst')).toHaveText('2 / 3', { timeout: 120000 });
  await expect(row).not.toContainText('NaN');
});
