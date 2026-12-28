import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The environment of a cluster (v29, lot S0): the list of the clusters gives it with its priority (the three clusters that serve.sh
// gives one, and the rank 7 of the others), and the form of the clusters of the settings picks it in blocks, saves it in the section
// and reads it again.
//
// What it saves stays in the database of the server of the specs, which the others share: the clusters are read at the start of the
// server only, so nothing is put in force, and the spec goes back to the version it found at the end (afterAll). It changes the
// environment of the cluster `closed`, which nothing reads.
test.describe.configure({ mode: 'serial' });

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
const overview = async (page: Page) => (await call(page, 'GET', '/settings')).json();
const clusters = async (page: Page) => (await (await call(page, 'GET', '/settings/sections/clusters')).json()).value as { id: string; environment?: string }[];

let baseline = 0;

test.beforeAll(async ({ browser }) => {
  const page = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(page, 'supa');
  baseline = (await overview(page)).saved;
  await page.context().close();
});

test.afterAll(async ({ browser }) => {
  const page = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(page, 'supa');
  const now = await overview(page);
  if (now.saved !== baseline) {
    const body = { base_version: now.saved, comment: 'e2e: back to the version found' };
    const shown = await (await call(page, 'POST', `/settings/versions/${baseline}/rollback`, { ...body, dry_run: true })).json();
    const r = await call(page, 'POST', `/settings/versions/${baseline}/rollback`, { ...body, confirm_weaker: true, confirmed: shown.weaker ?? [] });
    expect(r.status(), await r.text()).toBe(200);
  }
  await page.context().close();
});

test('the list of the clusters gives the environment and the priority, the last rank to a cluster that declares none', async ({ page }) => {
  await login(page, 'admin');
  const { items } = await (await page.request.get('/api/v1/clusters')).json();
  const by = (id: string) => items.find((c: { id: string }) => c.id === id);
  expect(by('banc')).toMatchObject({ environment: 'production', priority: 1 });
  expect(by('atelier')).toMatchObject({ environment: 'preproduction', priority: 3 });
  expect(by('demo')).toMatchObject({ environment: 'development', priority: 6 });
  expect(by('closed')).toMatchObject({ environment: '', priority: 7 });
});

test('an environment is picked in blocks, saved with the section and read again', async ({ page }) => {
  await login(page, 'supa');
  await page.goto('/settings?section=clusters');
  await expect(page.getByTestId('settings-clusters-cards')).toBeVisible();
  const at = (await clusters(page)).findIndex((c) => c.id === 'closed');
  const toggle = (value: string) => page.getByTestId(`settings-toggle:[${at}].environment:${value}`);
  const before = (await overview(page)).saved;

  await page.goto('/settings?section=clusters&edit=closed');
  await page.getByTestId('settings-cluster-group:identity').locator('summary').first().click();
  // Seven blocks, "Non déclaré" taken, and no drop-down list.
  await expect(page.locator(`[data-testid^="settings-toggle:[${at}].environment:"]`)).toHaveCount(7);
  await expect(toggle('')).toHaveText('Non déclaré');
  await expect(toggle('')).toHaveAttribute('aria-pressed', 'true');
  await expect(toggle('development')).toHaveText('Développement');
  await expect(toggle('qualification')).toHaveText('Qualification');

  await toggle('qualification').click();
  await expect(toggle('qualification')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  // The one line that is new (the form also writes the bootstrap of `closed` between quotes, as it does for every cluster it saves).
  await expect(page.getByTestId('settings-diff').locator('.dl.add', { hasText: 'environment: qualification' })).toHaveCount(1);
  await page.getByLabel('Commentaire').fill('e2e: an environment from the form');
  await page.getByRole('button', { name: `Enregistrer la version ${before + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);

  // Read again, from the section and from the form.
  expect((await clusters(page)).find((c) => c.id === 'closed')?.environment).toBe('qualification');
  await page.goto('/settings?section=clusters');
  await page.goto('/settings?section=clusters&edit=closed');
  await page.getByTestId('settings-cluster-group:identity').locator('summary').first().click();
  await expect(toggle('qualification')).toHaveAttribute('aria-pressed', 'true');
  await expect(toggle('')).toHaveAttribute('aria-pressed', 'false');
});

test('an environment that does not exist is refused by the section', async ({ page }) => {
  await login(page, 'supa');
  const list = await clusters(page);
  const wrong = list.map((c) => (c.id === 'closed' ? { ...c, environment: 'staging' } : c));
  const r = await call(page, 'PUT', '/settings/sections/clusters', { base_version: (await overview(page)).saved, value: wrong, dry_run: true });
  expect(r.status()).toBeGreaterThanOrEqual(400);
  expect(await r.text()).toContain('environment');
});
