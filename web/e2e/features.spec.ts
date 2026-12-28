import { test, expect } from '@playwright/test';
import { login } from './helpers';

test('the panel of the features lists a Kafka 4.4 with its levels and what they enable', async ({ page }) => {
  await login(page);
  await page.goto('/c/kafka4/versions?lock=1');
  const panel = page.getByTestId('versions-levels');
  await expect(panel).toBeVisible();
  await expect(panel.getByRole('heading', { name: /Version et features/ })).toBeVisible();
  await expect(panel).toContainText('share groups actifs');
  await expect(panel).toContainText('consumer groups de type consumer (KIP-848)');
  await expect(panel).toContainText('groupes streams actifs');
  await expect(panel).toContainText('ELR actif');
  await expect(panel).not.toContainText('non lus');
  // The levels, feature by feature, are under the table.
  await page.goto('/c/kafka4/versions?as=table');
  const levels = page.getByTestId('versions-features-table');
  await expect(levels.getByTestId('feature-metadata.version').locator('b')).toHaveText('33 (4.4-IV2)');
  await expect(levels.getByTestId('feature-share.version').locator('b')).toContainText('2');
  await expect(levels.getByTestId('feature-transaction.version').locator('b')).toHaveText('2');
});

test('a cluster whose features were not read says so, and invents none', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/versions?lock=1');
  await expect(page.getByTestId('versions-levels')).toContainText('Aucun broker n’a répondu à la demande de features.');
  await page.goto('/c/banc/versions?as=table');
  await expect(page.getByTestId('versions-features-table')).toContainText('Niveaux des fonctions non lus');
  await expect(page.locator('[data-testid^="feature-"]')).toHaveCount(0);
});
