import { test, expect, type Page } from '@playwright/test';

// The login screen on its awkward states: refused credentials, throttling (429) and an unavailable directory (503). The answers of
// POST /api/v1/login are intercepted, so nothing here waits for a delay or depends on the clock, and no real attempt is counted.

async function submitWith(page: Page, status: number) {
  let calls = 0;
  await page.route('**/api/v1/login', (route) => {
    calls++;
    return route.fulfill({ status, json: { error: 'x' } });
  });
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await page.getByLabel('Utilisateur').fill('nobody');
  await page.getByLabel('Mot de passe').fill('wrong');
  await page.getByRole('button', { name: 'Se connecter' }).click();
  return () => calls;
}

test('refused credentials show the invalid message and keep the form', async ({ page }) => {
  const calls = await submitWith(page, 401);
  await expect(page.getByRole('alert')).toHaveText('Identifiants invalides.');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Se connecter' })).toBeEnabled();
  expect(calls()).toBe(1);
});

test('a 429 shows the throttling message', async ({ page }) => {
  await submitWith(page, 429);
  await expect(page.getByRole('alert')).toHaveText('Trop de tentatives, réessayez dans quelques minutes.');
  await expect(page.getByRole('button', { name: 'Se connecter' })).toBeEnabled();
});

test('a 503 shows the unavailable directory message', async ({ page }) => {
  await submitWith(page, 503);
  await expect(page.getByRole('alert')).toHaveText('Annuaire indisponible, réessayez plus tard ou utilisez un compte local.');
  await expect(page.getByRole('button', { name: 'Se connecter' })).toBeEnabled();
});
