import { test, expect, type Page } from '@playwright/test';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { oidcURL, startOidcServers, type OidcServers } from './oidc-server';

// The whole sign-in through OIDC, nothing intercepted: a server in oidc mode and the fake provider of the recette (oidc-server.ts),
// both started here. The provider remembers the account chosen last, so each test asks for the list (?other=1) and picks its account:
// account-0 alice.martin (kafka-ops, operator), account-1 bob.durand (no authorized group), account-2 carol.petit (kafka-readers).
// With OIDC_SHOTS set, the last test also writes the screenshots of the documentation into captures/v053-oidc/.
test.describe.configure({ mode: 'serial' });
test.use({ baseURL: oidcURL });

let servers: OidcServers;
test.beforeAll(async () => {
  test.setTimeout(240_000);
  servers = await startOidcServers();
});
test.afterAll(() => servers?.stop());

/** Goes to the provider's list of accounts through the login route and picks one. */
async function signInAs(page: Page, account: number) {
  await page.goto('/api/v1/login/oidc?other=1');
  await page.getByTestId(`account-${account}`).click();
}

const home = (page: Page) => page.getByRole('heading', { name: /clusters|cluster fleet/i, level: 1 });

test('a complete sign-in: the button, the provider, the home, and the account menu says who, which group and until when', async ({ page }) => {
  await page.goto('/login');
  const button = page.getByTestId('login-oidc-button');
  await expect(button).toHaveAttribute('href', '/api/v1/login/oidc');
  await button.click();
  await expect(home(page)).toBeVisible();
  const session = await (await page.request.get('/api/v1/session')).json();
  expect(session).toMatchObject({ mode: 'oidc', authenticated: true, user: 'alice.martin', role: 'operator' });
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-who')).toContainText('alice.martin');
  await expect(page.getByTestId('menu-origin-issuer')).toContainText('127.0.0.1');
  await expect(page.getByTestId('menu-origin-group')).toContainText('kafka-ops');
  await expect(page.getByTestId('menu-origin-until')).toContainText('Session jusqu’au');
});

test('an account without an authorized group is sent back with its message, and the other-account button opens the list', async ({ page }) => {
  await signInAs(page, 1);
  await expect(page).toHaveURL(/\/login\?error=denied/);
  await expect(page.getByTestId('login-oidc-error')).toContainText('n’a pas accès à Koncierge');
  expect((await (await page.request.get('/api/v1/session')).json()).authenticated).toBe(false);
  await page.getByRole('link', { name: 'Se connecter avec un autre compte' }).click();
  await expect(page.getByTestId('account-0')).toBeVisible();
  await expect(page.getByTestId('account-2')).toBeVisible();
});

test('another account: carol.petit opens a session with her own role', async ({ page }) => {
  await signInAs(page, 2);
  await expect(home(page)).toBeVisible();
  const session = await (await page.request.get('/api/v1/session')).json();
  expect(session).toMatchObject({ authenticated: true, user: 'carol.petit', role: 'reader' });
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-origin-group')).toContainText('kafka-readers');
});

test('signing out goes back to the login page, with the session closed', async ({ page }) => {
  await signInAs(page, 0);
  await expect(home(page)).toBeVisible();
  await page.locator('details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await expect(page.getByTestId('login-oidc-button')).toBeVisible();
  expect((await (await page.request.get('/api/v1/session')).json()).authenticated).toBe(false);
});

test('the screenshots of the documentation', async ({ page }) => {
  test.skip(!process.env.OIDC_SHOTS, 'OIDC_SHOTS is not set');
  const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', 'captures', 'v053-oidc');
  const shot = (name: string) => page.screenshot({ path: path.join(dir, name) });
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.goto('/login');
  await expect(page.getByTestId('login-oidc-button')).toBeVisible();
  await shot('page.png');
  await page.getByText('Compte de secours').click();
  await expect(page.getByLabel('Utilisateur')).toBeVisible();
  await shot('secours.png');
  await signInAs(page, 1);
  await expect(page.getByTestId('login-oidc-error')).toBeVisible();
  await shot('refus.png');
  await page.getByRole('link', { name: 'Se connecter avec un autre compte' }).click();
  await expect(page.getByTestId('account-2')).toBeVisible();
  await shot('choix-compte.png');
  await page.getByTestId('account-0').click();
  await expect(home(page)).toBeVisible();
  await page.locator('details.user summary').click();
  await expect(page.getByTestId('menu-origin-until')).toBeVisible();
  await shot('menu.png');
});
