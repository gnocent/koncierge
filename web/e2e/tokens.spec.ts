import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The personal tokens that an outside assistant presents to /mcp.
test('a token is created, shown once, listed and revoked', async ({ page }) => {
  await login(page, 'lecteur');
  await page.getByLabel('Compte').click();
  await page.getByTestId('menu-tokens').click();
  const dialog = page.getByTestId('tokens-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId('tokens-address')).toHaveText(/\/mcp$/);
  await expect(dialog).toContainText('n’exécute jamais rien');

  const name = `e2e ${Date.now()}`;
  await page.getByTestId('tokens-name').fill(name);
  await dialog.getByRole('button', { name: 'Créer un jeton' }).click();
  await expect(page.getByTestId('tokens-fresh')).toContainText(/kc_[\w-]{20,}/);
  const row = page.getByTestId('tokens-list').getByRole('listitem').filter({ hasText: name });
  await expect(row).toContainText('jamais utilisé');

  // Closed and opened again, the token is no longer shown.
  await dialog.getByRole('button', { name: 'Fermer' }).click();
  await page.getByLabel('Compte').click();
  await page.getByTestId('menu-tokens').click();
  await expect(page.getByTestId('tokens-fresh')).toHaveCount(0);
  await row.getByRole('button', { name: 'Révoquer' }).click();
  await expect(row).toHaveCount(0);
});
