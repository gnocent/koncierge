import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The lot C3b of v32, the failures of the readings of the tab « Configuration » and of the profile (model: topics-v32.spec.ts).
// Preset `topics32` (e2e/serve.sh).

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('lots, lecture en échec (K-33)', () => {
  test.describe.configure({ timeout: 120_000 });

  test('the GET of the last result fails: the batches are said not read, with the reason, never « pas encore examinés »', async ({ page }) => {
    await page.route('**/topics/*/batches', (route) =>
      route.request().method() === 'GET' ? route.fulfill({ status: 500, json: { error: 'store down' } }) : route.fallback(),
    );
    await page.goto('/c/topics32/t/ventes.limite?tab=config&view=batches');
    await expect(page.getByTestId('batches-unread')).toContainText('Lots non lus');
    await expect(page.getByTestId('batches-unread')).toContainText('store down');
    await expect(page.getByTestId('batches-never')).toHaveCount(0);
    await expect(page.getByTestId('batches-says')).toHaveCount(0);
  });

  test('the answer of a topic left is ignored: the failure of the first does not show on the second', async ({ page }) => {
    await page.route('**/topics/ventes.limite/batches', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await new Promise((r) => setTimeout(r, 1_500));
      await route.fulfill({ status: 500, json: { error: 'late failure' } }).catch(() => {});
    });
    await page.goto('/c/topics32/t/ventes.limite?tab=config&view=batches');
    await page.goto('/c/topics32/t/archive-2023?tab=config&view=batches');
    await expect(page.getByTestId('batches-never')).toBeVisible();
    await page.waitForTimeout(2_000);
    await expect(page.getByTestId('batches-unread')).toHaveCount(0);
    await expect(page.getByTestId('batches-never')).toBeVisible();
  });
});

test.describe('profil, cluster injoignable qui se relit (TOP-14)', () => {
  test.describe.configure({ timeout: 120_000 });

  test('the cluster answers again: the line « injoignable » goes, with no reload', async ({ page }) => {
    await page.clock.install();
    let unreachable = true;
    await page.route(/\/api\/v1\/fleet\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      if (unreachable) for (const c of body.items ?? []) if (c.id === 'topics32') Object.assign(c, { state: 'unreachable', last_contact: Date.UTC(2026, 10, 28, 10, 31) });
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/topics32/t/paiements.transactions?tab=curves&win=7d');
    await expect(page.getByTestId('profile-unreachable')).toContainText('Cluster injoignable depuis');
    unreachable = false;
    await page.clock.fastForward(61_000);
    await expect(page.getByTestId('profile-unreachable')).toHaveCount(0);
    await expect(page.getByTestId('profile-median')).toBeVisible();
  });

  test('the line « injoignable » is not said at a past date', async ({ page }) => {
    await page.route(/\/api\/v1\/fleet\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const c of body.items ?? []) if (c.id === 'topics32') Object.assign(c, { state: 'unreachable', last_contact: Date.UTC(2026, 10, 28, 10, 31) });
      await route.fulfill({ response: res, json: body });
    });
    const at = (await (await page.request.get('/api/v1/clusters/topics32/summary')).json()).at;
    await page.goto(`/c/topics32/t/paiements.transactions?tab=curves&win=7d&at=${at}`);
    await expect(page.getByTestId('topic-profile')).toBeVisible();
    await page.waitForTimeout(1_000);
    await expect(page.getByTestId('profile-unreachable')).toHaveCount(0);
  });
});
