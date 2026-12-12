import { test, expect } from '@playwright/test';
import { login } from './helpers';

test('the panel of the features lists a Kafka 4.4 with its levels and what they enable', async ({ page }) => {
  await login(page);
  await page.goto('/c/kafka4/versions');
  const panel = page.getByTestId('features');
  await expect(panel).toBeVisible();
  await expect(panel.getByRole('heading', { name: /Version et features/ })).toBeVisible();
  await expect(page.getByTestId('features-version')).toHaveText('Kafka 4.4 (devinée)');
  const meta = page.getByTestId('feature-metadata.version');
  await expect(meta.locator('.badge')).toHaveText('33');
  await expect(meta).toContainText('4.4-IV2');
  await expect(page.getByTestId('feature-share.version')).toContainText('2');
  await expect(page.getByTestId('feature-share.version')).toContainText('share groups actifs');
  await expect(page.getByTestId('feature-group.version')).toContainText('consumer groups de type consumer (KIP-848)');
  await expect(page.getByTestId('feature-streams.version')).toContainText('groupes streams actifs');
  await expect(page.getByTestId('feature-eligible.leader.replicas.version')).toContainText('ELR actif');
  await expect(page.getByTestId('feature-transaction.version').locator('.badge')).toHaveText('2');
  await expect(page.getByTestId('features-unread')).toHaveCount(0);
});

test('a cluster whose features were not read says so, and invents none', async ({ page }) => {
  await login(page);
  await page.goto('/c/banc/versions');
  await expect(page.getByTestId('features-unread')).toHaveText('non lues');
  await expect(page.getByTestId('features-version')).toHaveCount(0);
  await expect(page.locator('[data-testid^="feature-"]')).toHaveCount(0);
});
