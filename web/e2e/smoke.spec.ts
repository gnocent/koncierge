import { test, expect, type Page } from '@playwright/test';
import { baseURL } from './ports';
import { prefs, timeline } from './frame-helpers';
import { enter } from './fleet-helpers';
import { noTour } from './helpers';

const base = baseURL;
const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';

// Every request of every page must stay on the koncierge origin: the UI
// works without any external network access (air-gapped production).
const foreign: string[] = [];
test.beforeEach(async ({ page }) => {
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.origin !== base && u.protocol !== 'data:' && u.protocol !== 'blob:') foreign.push(r.url());
  });
});
test.afterAll(() => {
  expect(foreign, 'requests outside the koncierge origin').toEqual([]);
});

async function login(page: Page) {
  await noTour(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await page.getByLabel('Utilisateur').fill('admin');
  await page.getByLabel('Mot de passe').fill(password);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
}

test('the login screen comes first and the API refuses anonymous calls', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  expect((await page.request.get('/api/v1/clusters')).status()).toBe(401);
  await page.getByLabel('Utilisateur').fill('admin');
  await page.getByLabel('Mot de passe').fill('wrong-password');
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page.getByRole('alert')).toHaveText('Identifiants invalides.');
});

test('the header picks a cluster in blocks, and shuts on a choice, Escape or a click outside', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc');
  const toggle = page.getByTestId('cluster-toggle');
  const panel = page.getByTestId('cluster-panel');
  await expect(toggle).toContainText('Banc');
  await expect(panel).toHaveCount(0);

  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByTestId('cluster-pick-banc')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('cluster-pick-demo')).toHaveAttribute('aria-pressed', 'false');
  await page.keyboard.press('Escape');
  await expect(panel).toHaveCount(0);
  await expect(page).toHaveURL(/\/c\/banc$/);

  await toggle.click();
  await expect(panel).toBeVisible();
  // A click outside the picker (the h1 now holds its button, so it is not outside) closes it.
  await page.locator('.timeband').click({ position: { x: 4, y: 4 } });
  await expect(panel).toHaveCount(0);

  await toggle.click();
  await page.getByTestId('cluster-pick-demo').click();
  await expect(panel).toHaveCount(0);
  await expect(page).toHaveURL(/\/c\/demo$/);
  await expect(toggle).not.toContainText('Banc');
});

test('a date in the URL is a permalink', async ({ page }) => {
  await login(page);
  const at = Date.now() - 3_600_000;
  await page.goto(`/c/banc?at=${at}`);
  await timeline(page); // folded in the foot on the v34
  await expect(page.locator('.timeband strong')).not.toHaveText('Maintenant');
  await page.reload();
  expect(page.url()).toContain(`at=${at}`);
  await timeline(page);
  await page.getByRole('button', { name: 'Maintenant' }).click();
  await expect(page).not.toHaveURL(/at=/);
  await expect(page.locator('.timeband strong')).toHaveText('Maintenant');
});

test('theme and language switch instantly and are remembered', async ({ page }) => {
  await login(page);
  const themes = new Set<string | undefined>();
  // Three steps, the whole cycle (automatic, light, dark): the account may come with the theme another test left it.
  for (let i = 0; i < 3; i++) {
    await prefs(page).theme();
    themes.add(await page.evaluate(() => document.documentElement.dataset.theme));
  }
  expect(themes).toEqual(new Set(['light', 'dark']));

  // The language is in the menu of the account, shut again: what line 1 shows says it, here the name of the menu itself.
  const account = page.locator('header.ln1 details.user > summary');
  await prefs(page).lang('en');
  await expect(account).toHaveAttribute('aria-label', 'Account');
  expect(await page.evaluate(() => document.documentElement.lang)).toBe('en');
  await page.reload();
  await expect(account).toHaveAttribute('aria-label', 'Account'); // remembered
  await prefs(page).lang('fr');
  await expect(account).toHaveAttribute('aria-label', 'Compte');
});

test('the user menu shows the account and signs out', async ({ page }) => {
  await login(page);
  const menu = page.locator('header details.user');
  await expect(menu).toContainText('admin');
  await expect(menu).toContainText('opérateur');
  await menu.locator('summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
});

test('an unknown route shows a sober message', async ({ page }) => {
  await login(page);
  await page.goto('/nope');
  await expect(page.getByText('Page introuvable.')).toBeVisible();
});

// The v34 frame: the h1 is the title of the screen, the name of the cluster is read in the button of the header.
test.describe('the home and its cluster', () => {

  test('the home lists the clusters as cards, one is entered by its button: the h1 is the title of the screen', async ({ page }) => {
    await login(page);
    await expect(page.locator('[data-testid="fleet-block-banc"]')).toBeVisible();
    await enter(page, 'banc');
    await expect(page).toHaveURL(/\/c\/banc$/);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Racks et brokers');
    await expect(page.getByTestId('cluster-toggle')).toContainText('Banc');
  });
});
