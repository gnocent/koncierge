import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openSilenceForm } from './exploitation-helpers';
import { view } from './frame-helpers';

// `alice` has no role of her own on the clusters of the server: operator of
// `banc`, reader of `demo` and `atelier` (the one open to actions), and nothing on
// `large` and `wide`, which she must not see anywhere. (e2e/serve.sh)

test.beforeEach(async ({ page }) => {
  await login(page, 'alice');
});

test('only the clusters where she has a role are shown, with her role on each', async ({ page }) => {
  const rows = page.locator('main [data-testid^="fleet-block-"]');
  await expect(rows).toHaveCount(3);
  for (const id of ['banc', 'demo', 'atelier']) await expect(page.getByTestId(`fleet-block-${id}`)).toBeVisible();
  await expect(page.locator('main')).not.toContainText('Large');
  await expect(page.locator('main')).not.toContainText('Wide');

  const list = await (await page.request.get('/api/v1/clusters')).json();
  expect(list.items.map((c: { id: string; role: string }) => `${c.id}=${c.role}`)).toEqual(['banc=operator', 'demo=reader', 'atelier=reader']);
  // No global role: the session says none.
  expect((await (await page.request.get('/api/v1/session')).json()).role).toBeUndefined();

  // The selector of the header offers the same three.
  await page.goto('/c/banc');
  await page.getByTestId('cluster-toggle').click();
  await expect(page.getByTestId('cluster-panel').getByRole('button')).toHaveCount(3);
});

test('a cluster where she has no role is not there: its address says it is not configured, and so does the API', async ({ page }) => {
  for (const path of ['/c/wide', '/c/large', '/c/wide/org?tab=topics', '/c/large/t/orders']) {
    await page.goto(path);
    await expect(page.locator('main .banner.warn')).toContainText('n’est pas configuré');
  }
  // A cluster that does not exist says the same, to the word.
  const unknown = await page.request.get('/api/v1/clusters/nope/topics');
  expect(unknown.status()).toBe(404);
  for (const path of ['clusters/wide/topics', 'clusters/large/summary', 'clusters/wide/groups', 'alerts?cluster=wide']) {
    const r = await page.request.get(`/api/v1/${path}`);
    expect([r.status(), await r.text()], path).toEqual([404, (await page.request.get('/api/v1/clusters/nope/summary').then((x) => x.text()))]);
  }
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
  const plan = await page.request.post('/api/v1/clusters/wide/actions/plan', { data: { kind: 'topic.delete', topic: 'orders' }, headers });
  expect(plan.status()).toBe(404);
  const silence = await page.request.post('/api/v1/alerts/silences', { data: { cluster: 'wide', minutes: 60 }, headers });
  expect(silence.status()).toBe(404);
  // Nor in the search.
  const hits = await (await page.request.get('/api/v1/search?q=a')).json();
  expect([...new Set(hits.items.map((h: { cluster: string }) => h.cluster))].sort()).not.toContain('wide');
  expect([...new Set(hits.items.map((h: { cluster: string }) => h.cluster))].sort()).not.toContain('large');
});

test('where she only reads, nothing is offered to change; where she operates, what the cluster allows', async ({ page }) => {
  // atelier is open to actions, but she is a reader of it: no button, the API refuses.
  for (const path of ['/c/atelier/t/orders', '/c/atelier/g/analytics', '/c/atelier/g/analytics?view=description', '/c/atelier/org?tab=topics&as=table']) {
    await page.goto(path);
    await expect(page.locator('main table, main [data-testid="topic-live"], main [data-testid="group-fil"], main [data-testid="group-positions"], main [data-testid="group-activity"], main [data-testid="group-description"]').first()).toBeVisible();
    // The annotation is written in Koncierge, its locked button says why: it is no gesture on the cluster.
    await expect(page.locator('main .act:not([data-go]):not(.more):not(.cam):not(.xbtn):not([data-testid="object-annotate-locked"])')).toHaveCount(0);
  }
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
  const refused = await page.request.post('/api/v1/clusters/atelier/actions/plan', { data: { kind: 'topic.delete', topic: 'orders' }, headers });
  expect(refused.status()).toBe(403);
  expect((await refused.json()).code).toBe('forbidden');
  // On banc she operates: the answer is the one of a cluster closed to actions, not of a reader.
  const closed = await page.request.post('/api/v1/clusters/banc/actions/plan', { data: { kind: 'topic.delete', topic: 'orders' }, headers });
  expect(closed.status()).toBe(403);
  expect((await closed.json()).code).toBe('actions_disabled');

  // The alerts: a silence is hers to set on banc, not on demo.
  await page.goto('/c/banc/alerts');
  await openSilenceForm(page);
  await expect(page.getByTestId('silence-add')).toBeVisible();
  await page.goto('/c/demo/alerts');
  await expect(page.getByTestId('alerts-no-channel')).toBeVisible();
  // The bar is drawn, without the silences.
  await expect(page.getByTestId('alerts-seen-all')).toBeVisible();
  await expect(page.getByTestId('silence-open')).toHaveCount(0);
  await expect(page.getByTestId('alerts-mute-hour')).toHaveCount(0);
  await expect(page.getByTestId('silence-add')).toHaveCount(0);
  await page.goto('/c/demo/alerts?view=rules');
  await expect(page.getByTestId('rules-lane').first()).toBeVisible();
  await expect(page.getByTestId('silence-add')).toHaveCount(0);
  const silence = await page.request.post('/api/v1/alerts/silences', { data: { cluster: 'demo', minutes: 60 }, headers });
  expect(silence.status()).toBe(403);
});

test('the journal is for the clusters she operates', async ({ page }) => {
  await page.locator('header details.user summary').click();
  await expect(page.getByTestId('menu-journal')).toHaveCount(1);
  await expect(page.getByTestId('menu-journal')).toHaveText('Journal de Banc');
  await page.getByTestId('menu-journal').click();
  await expect(page).toHaveURL(/\/c\/banc\/journal$/);
  await view(page, 'audit-view-table');
  // Her journal: the entries of banc, or none yet.
  await expect(page.locator('[data-testid="audit-table"], [data-testid="journal-empty"]')).toBeVisible();
  await expect(page.getByTestId('journal-denied')).toHaveCount(0);

  expect((await page.request.get('/api/v1/audit')).status()).toBe(200);
  expect((await page.request.get('/api/v1/audit?cluster=banc')).status()).toBe(200);
  expect((await page.request.get('/api/v1/audit?cluster=demo')).status()).toBe(403);
  expect((await page.request.get('/api/v1/audit?cluster=wide')).status()).toBe(404);
  await page.goto('/c/demo/journal');
  await expect(page.getByTestId('journal-denied')).toBeVisible();

  // On a cluster she reads, the menu shows her role there.
  await page.goto('/c/demo');
  await expect(page.locator('header details.user .badge')).toHaveText('lecteur');
  await page.goto('/c/banc');
  await expect(page.locator('header details.user .badge')).toHaveText('opérateur');
});
